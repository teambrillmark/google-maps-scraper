// Package leads finds businesses with the Claude Code CLI, matches them with the
// services the user offers, and keeps the results in one CSV file.
package leads

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	servicesFile = "services.txt"
	resultsFile  = "results.csv"
	utf8BOM      = "\ufeff"
	filePerm     = 0o600
	dirPerm      = 0o750
)

var csvHeader = []string{
	"job title", "business name", "address", "phone", "website",
	"latitude", "longitude", "matched services", "reason", "email",
}

// Files saved before emails were collected lack the last column.
var oldHeaderSize = len(csvHeader) - 1

var usPhone = regexp.MustCompile(`^\+1(\d{3}-\d{3}-\d{4})$`)

// Lead is one saved business. Blank fields were not listed by Google Maps.
type Lead struct {
	JobTitle  string `json:"job_title"`
	Name      string `json:"name"`
	Address   string `json:"address"`
	Phone     string `json:"phone"`
	Website   string `json:"website"`
	Latitude  string `json:"latitude"`
	Longitude string `json:"longitude"`
	Services  string `json:"services"`
	Reason    string `json:"reason"`
	Email     string `json:"email"`
}

func (l *Lead) record() []string {
	return []string{
		safeCell(l.JobTitle), safeCell(l.Name), safeCell(l.Address), formatPhone(l.Phone), safeCell(l.Website),
		l.Latitude, l.Longitude, safeCell(l.Services), safeCell(l.Reason), safeCell(l.Email),
	}
}

func (l *Lead) key() string {
	return normalize(l.Name) + "|" + normalize(l.Address)
}

func (l *Lead) pending() bool {
	return l.Services == "" && l.Reason == ""
}

// formatPhone adds a space after +1. Without it spreadsheets can read the
// number as arithmetic.
func formatPhone(phone string) string {
	return usPhone.ReplaceAllString(phone, "+1 $1")
}

// safeCell stops spreadsheets from running listing text as a formula.
func safeCell(value string) string {
	if value != "" && strings.ContainsRune("=+-@\t\r", rune(value[0])) {
		return "'" + value
	}

	return value
}

func normalize(value string) string {
	value = strings.TrimPrefix(strings.TrimSpace(value), "'")

	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

func readLeads(path string) ([]Lead, error) {
	data, err := os.ReadFile(path) //nolint:gosec // The path comes from the server configuration.
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("read %s: %w", resultsFile, err)
	}

	data = bytes.TrimPrefix(data, []byte(utf8BOM))
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}

	reader := csv.NewReader(bytes.NewReader(data))

	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s has unexpected contents, so it was left unchanged: %w", resultsFile, err)
	}

	size := len(records[0])
	if size != len(csvHeader) && size != oldHeaderSize {
		return nil, fmt.Errorf("%s has unexpected columns, so it was left unchanged", resultsFile)
	}

	for i, name := range csvHeader[:size] {
		if normalize(records[0][i]) != name {
			return nil, fmt.Errorf("%s has unexpected columns, so it was left unchanged", resultsFile)
		}
	}

	rows := make([]Lead, 0, len(records)-1)
	for _, r := range records[1:] {
		lead := Lead{
			JobTitle: r[0], Name: r[1], Address: r[2], Phone: r[3], Website: r[4],
			Latitude: r[5], Longitude: r[6], Services: r[7], Reason: r[8],
		}
		if size == len(csvHeader) {
			lead.Email = r[size-1]
		}

		rows = append(rows, lead)
	}

	return rows, nil
}

func writeLeads(path string, rows []Lead) error {
	var buf bytes.Buffer

	buf.WriteString(utf8BOM)

	writer := csv.NewWriter(&buf)
	writer.UseCRLF = true

	records := [][]string{csvHeader}
	for i := range rows {
		records = append(records, rows[i].record())
	}

	if err := writer.WriteAll(records); err != nil {
		return fmt.Errorf("encode leads: %w", err)
	}

	if err := replaceFile(path, buf.Bytes()); err != nil {
		return fmt.Errorf("could not save %s; if it is open in Excel, close it and try again: %w", resultsFile, err)
	}

	return nil
}

// replaceFile swaps in a complete file, so a failed write cannot damage the old one.
func replaceFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}

	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()

		return err
	}

	if err := tmp.Close(); err != nil {
		return err
	}

	return os.Rename(tmp.Name(), path)
}

// mergeLeads appends leads that are not saved yet, and fills in missing emails
// of those that are.
func mergeLeads(rows, found []Lead) (merged []Lead, added, duplicates, emails int) {
	seen := make(map[string]int, len(rows)+len(found))
	for i := range rows {
		seen[rows[i].key()] = i
	}

	for i := range found {
		key := found[i].key()
		if saved, ok := seen[key]; ok {
			duplicates++

			if rows[saved].Email == "" && found[i].Email != "" {
				rows[saved].Email = found[i].Email
				emails++
			}

			continue
		}

		seen[key] = len(rows)

		rows = append(rows, found[i])
		added++
	}

	return rows, added, duplicates, emails
}

type service struct {
	Name string
	Text string
}

// parseServices reads one service per line, as "Name" or "Name - who it suits".
func parseServices(text string) []service {
	var services []service

	scanner := bufio.NewScanner(strings.NewReader(strings.TrimPrefix(text, utf8BOM)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "#") {
			continue
		}

		line = strings.TrimSpace(strings.TrimLeft(line, "-*•"))
		if line == "" {
			continue
		}

		name := line

		for _, separator := range []string{" - ", " – ", " — ", ": "} {
			if before, _, ok := strings.Cut(name, separator); ok {
				name = strings.TrimSpace(before)
			}
		}

		services = append(services, service{Name: name, Text: line})
	}

	return services
}

func coordinate(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}
