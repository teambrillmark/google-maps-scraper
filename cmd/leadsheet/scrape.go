package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/gosom/google-maps-scraper/gmaps"
	"github.com/gosom/google-maps-scraper/runner"
	"github.com/gosom/google-maps-scraper/runner/filerunner"
)

const (
	workerCommand   = "scrape-worker"
	workerArgs      = 3
	resultPages     = 2
	concurrency     = 4
	radiusMeters    = 20000
	zoomLevel       = 15
	idleLimit       = time.Minute
	searchTimeout   = 4 * time.Minute
	maxListingBytes = 32 << 20
	filePerm        = 0o600
	dirPerm         = 0o750
)

// scrape runs one search in a child process, which keeps the scraper's logs
// out of the terminal and lets a stuck search be stopped. Its files are deleted
// when the search ends.
func scrape(ctx context.Context, k *keyword) ([]gmaps.Entry, error) {
	dir, err := os.MkdirTemp("", "leadsheet-")
	if err != nil {
		return nil, fmt.Errorf("create temporary folder: %w", err)
	}
	defer os.RemoveAll(dir)

	input, output := filepath.Join(dir, "query.txt"), filepath.Join(dir, "listings.json")

	if err := os.WriteFile(input, []byte(k.String()+"\n"), filePerm); err != nil {
		return nil, fmt.Errorf("write search: %w", err)
	}

	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("find program: %w", err)
	}

	logFile, err := os.Create(filepath.Join(dir, "scrape.log"))
	if err != nil {
		return nil, fmt.Errorf("create log: %w", err)
	}
	defer logFile.Close()

	ctx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, self, workerCommand, input, output, k.Geo)
	cmd.Stdout, cmd.Stderr = logFile, logFile

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, lastLine(logFile.Name()))
	}

	data, err := os.ReadFile(output)
	if err != nil {
		return nil, fmt.Errorf("read listings: %w", err)
	}

	return parseListings(data)
}

// lastLine is the end of a log, which says why a search failed.
func lastLine(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "no log"
	}

	data = bytes.TrimSpace(data)

	return string(data[bytes.LastIndexByte(data, '\n')+1:])
}

// parseListings reads lines that hold either one listing or a list of them.
func parseListings(data []byte) ([]gmaps.Entry, error) {
	var entries []gmaps.Entry

	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(nil, maxListingBytes)

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		if line[0] != '[' {
			line = append(append([]byte{'['}, line...), ']')
		}

		var batch []gmaps.Entry
		if err := json.Unmarshal(line, &batch); err != nil {
			return nil, fmt.Errorf("decode listings: %w", err)
		}

		entries = append(entries, batch...)
	}

	return entries, scanner.Err()
}

func runWorker(ctx context.Context, args []string) error {
	if len(args) != workerArgs {
		return errors.New("the scrape worker is started by the program itself")
	}

	r, err := filerunner.New(&runner.Config{
		RunMode: runner.RunModeFile, FastMode: true, JSON: true, Email: true, LangCode: "en",
		InputFile: args[0], ResultsFile: args[1], GeoCoordinates: args[2],
		Radius: radiusMeters, Zoom: zoomLevel, MaxDepth: resultPages, Concurrency: concurrency,
		ExitOnInactivityDuration: idleLimit,
	})
	if err != nil {
		return err
	}

	return errors.Join(r.Run(ctx), r.Close(ctx))
}
