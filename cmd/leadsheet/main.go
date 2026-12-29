// Command leadsheet finds US businesses on Google Maps, checks their websites
// for signs that they need one of our services, and saves those with an email in
// CSV files on this computer, 100 per file. It can fill a Google Sheet instead.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"

	"github.com/gosom/google-maps-scraper/gmaps"
)

const (
	defaultLeads   = 100
	defaultCSV     = "webdata/leads"
	lockAddress    = "127.0.0.1:47615"
	siteWorkers    = 8
	maxEmptyInARow = 3
	usCountry      = "US"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)

	var err error
	if len(os.Args) > 1 && os.Args[1] == workerCommand {
		err = runWorker(ctx, os.Args[2:])
	} else {
		err = run(ctx)
	}

	stop()

	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	dir := flag.String("data", "webdata/leadsheet", "folder that remembers used searches and holds leads that are not saved yet")
	size := flag.Int("leads", defaultLeads, "pause and ask whether to continue each time this many leads are complete")
	sendOnly := flag.Bool("send-only", false, "only save waiting leads, without searching")
	csvDir := flag.String("csv", defaultCSV, "folder for the CSV files")
	inbox := flag.String("inbox", "", "fill a Google Sheet instead of CSV files, through this synced Google Drive folder")

	flag.Parse()

	if *size < 1 {
		return errors.New("-leads must be at least 1")
	}

	// Two runs at once would overwrite each other's leads. The system frees the
	// port even after a crash, so this lock cannot get stuck.
	lock, err := net.Listen("tcp", lockAddress)
	if err != nil {
		return errors.New("leads are already being searched in another window; stop that one first")
	}
	defer lock.Close()

	s, err := openStore(*dir)
	if err != nil {
		return err
	}

	s.csvDir, s.inbox = *csvDir, *inbox

	s.upload()

	if *sendOnly {
		return nil
	}

	return s.rounds(ctx, *size, bufio.NewReader(os.Stdin))
}

// rounds searches until a set of size leads is full, then asks before starting
// the next one. A set left unfinished by an earlier run is completed first.
func (s *store) rounds(ctx context.Context, size int, input *bufio.Reader) error {
	for {
		target := pendingLeads(s.total(), size)
		fmt.Printf("%d leads found so far. Finding %d more. Press Ctrl+C to stop early.\n\n", s.total(), target)

		added, err := s.find(ctx, target)

		fmt.Printf("\n%d new leads, %d pending, %d in total\n", added, target-added, s.total())

		if len(s.Leads) > 0 {
			fmt.Printf("%d leads could not be saved yet and are kept for the next run.\n", len(s.Leads))
		}

		if s.inbox == "" {
			fmt.Println("Leads are in", s.csvDir)
		} else if files := waiting(s.inbox); files > 0 {
			fmt.Printf("%d files are waiting for the sheet, which collects them every minute.\n", files)
		}

		if ctx.Err() != nil {
			fmt.Println("Stopped. Nothing found so far is lost.")

			return nil
		}

		if err != nil {
			return err
		}

		fmt.Printf("\nPaused: %d leads complete.\n", s.total())

		if !confirm(ctx, input, size) {
			return nil
		}
	}
}

// pendingLeads is how many leads are missing until the current set is full.
func pendingLeads(saved, size int) int {
	return size - saved%size
}

// confirm asks whether to go on. Anything but yes, including no terminal, stops.
func confirm(ctx context.Context, input *bufio.Reader, size int) bool {
	fmt.Printf("Continue with the next %d? (y/n): ", size)

	answer := make(chan string, 1)

	go func() {
		line, _ := input.ReadString('\n')
		answer <- strings.ToLower(strings.TrimSpace(line))
	}()

	select {
	case <-ctx.Done():
		return false
	case line := <-answer:
		return line == "y" || line == "yes"
	}
}

// upload saves new leads as CSV, or passes them on to the sheet if an inbox is
// set. A failure is only reported, because the leads are kept for next time.
func (s *store) upload() {
	target, deliver := s.csvDir, s.writeCSV
	if s.inbox != "" {
		target, deliver = s.inbox, s.send
	}

	added, err := deliver(target)
	if err != nil {
		fmt.Println("Leads not saved, will try again:", err)

		return
	}

	if added > 0 {
		fmt.Printf("  %d leads saved in %s\n", added, target)
	}
}

// find searches until there are target new leads.
func (s *store) find(ctx context.Context, target int) (added int, err error) {
	known := s.known()
	empty := 0

	for added < target {
		picked := pickKeywords(s.Keywords, 1)
		if len(picked) == 0 {
			return added, errors.New("every search has been used; add business types to niches.txt")
		}

		k := &picked[0]

		fmt.Printf("Searching %s...\n", k.String())

		entries, err := scrape(ctx, k)
		if ctx.Err() != nil {
			return added, ctx.Err()
		}

		if err != nil {
			fmt.Println("  Search failed:", err)
		}

		if len(entries) == 0 {
			// Several empty searches in a row usually mean Google is limiting us.
			empty++
			if empty == maxEmptyInARow {
				return added, errors.New("several searches returned nothing; Google may be limiting this connection, so try again later")
			}

			continue
		}

		empty = 0

		leads := qualify(ctx, entries, k, known)
		if ctx.Err() != nil {
			return added, ctx.Err()
		}

		// Extra leads are dropped here, but the search is then left unused.
		if room := target - added; len(leads) > room {
			leads = leads[:room]
		} else {
			s.Keywords = append(s.Keywords, k.String())
		}

		s.Leads = append(s.Leads, leads...)
		added += len(leads)

		if err := s.save(); err != nil {
			return added, err
		}

		fmt.Printf("  %d businesses, %d new leads | done %d of %d | pending %d\n",
			len(entries), len(leads), added, target, target-added)
		s.upload()
	}

	return added, nil
}

// qualify keeps US businesses that are new, have a working email, and show a
// need for one of our services.
func qualify(ctx context.Context, entries []gmaps.Entry, k *keyword, known map[string]bool) []Lead {
	var wg sync.WaitGroup

	checked := make([]*Lead, len(entries))
	slots := make(chan struct{}, siteWorkers)

	for i := range entries {
		e := &entries[i]
		if e.CompleteAddress.Country != usCountry || e.WebSite == "" || known[fingerprint(e.PlaceID)] || known[fingerprint(siteDomain(e.WebSite))] {
			continue
		}

		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			checked[i] = check(ctx, e, k)
		})
	}

	wg.Wait()

	var leads []Lead

	for _, lead := range checked {
		if lead == nil || isKnown(known, lead) {
			continue
		}

		remember(known, lead)

		leads = append(leads, *lead)
	}

	return leads
}

func check(ctx context.Context, e *gmaps.Entry, k *keyword) *Lead {
	emails := deliverable(ctx, cleanEmails(e.Emails, e.WebSite))
	if len(emails) == 0 {
		return nil
	}

	found := checkSite(ctx, e.WebSite)
	if found == nil {
		return nil
	}

	now := time.Now()

	best, others, reason, priority := summarize(matchServices(found, k.Booking, now))
	if best == "" {
		return nil
	}

	return &Lead{
		Name: e.Title, Email: strings.Join(emails, ", "), Phone: e.Phone, Website: e.WebSite,
		Best: best, Others: others, Reason: reason, Priority: priority, Category: e.Category,
		City: e.CompleteAddress.City, State: e.CompleteAddress.State, Address: e.Address,
		Rating: e.ReviewRating, Reviews: e.ReviewCount, Platform: found.Platform, Keyword: k.String(),
		Map: e.Link, Found: now.Format(time.DateOnly), ID: e.PlaceID,
	}
}
