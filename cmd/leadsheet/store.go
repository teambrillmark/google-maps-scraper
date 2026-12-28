package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Lead is one row of the sheet. The columns must match HEADER in sheet.gs.
type Lead struct {
	Name     string  `json:"name"`
	Email    string  `json:"email"`
	Phone    string  `json:"phone"`
	Website  string  `json:"website"`
	Best     string  `json:"best_service"`
	Others   string  `json:"other_services"`
	Reason   string  `json:"reason"`
	Priority string  `json:"priority"`
	Category string  `json:"category"`
	City     string  `json:"city"`
	State    string  `json:"state"`
	Address  string  `json:"address"`
	Rating   float64 `json:"rating"`
	Reviews  int     `json:"reviews"`
	Platform string  `json:"platform"`
	Keyword  string  `json:"keyword"`
	Map      string  `json:"map"`
	Found    string  `json:"found"`
	ID       string  `json:"id"`
	Sent     bool    `json:"sent"`
}

var header = []string{
	"Business", "Email", "Phone", "Website", "Best Service", "Other Services", "Why", "Priority", "Category",
	"City", "State", "Address", "Rating", "Reviews", "Platform", "Keyword", "Google Maps", "Found On", "ID",
}

func (l *Lead) row() []string {
	return []string{
		l.Name, l.Email, l.Phone, l.Website, l.Best, l.Others, l.Reason, l.Priority, l.Category,
		l.City, l.State, l.Address, strconv.FormatFloat(l.Rating, 'f', -1, 64), strconv.Itoa(l.Reviews),
		l.Platform, l.Keyword, l.Map, l.Found, l.ID,
	}
}

// store is everything remembered between runs.
type store struct {
	path     string
	inbox    string
	Keywords []string `json:"used_keywords"`
	Leads    []Lead   `json:"leads"`
}

func openStore(dir string) (*store, error) {
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return nil, fmt.Errorf("create data folder: %w", err)
	}

	s := &store{path: filepath.Join(dir, "state.json")}

	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}

	if err != nil {
		return nil, fmt.Errorf("read saved leads: %w", err)
	}

	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", s.path, err)
	}

	return s, nil
}

// save replaces the file in one step, so a crash cannot lose earlier leads.
func (s *store) save() error {
	data, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return fmt.Errorf("encode leads: %w", err)
	}

	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, filePerm); err != nil {
		return fmt.Errorf("save leads: %w", err)
	}

	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("save leads: %w", err)
	}

	return nil
}

// known holds the keys of all saved leads.
func (s *store) known() map[string]bool {
	known := make(map[string]bool, len(s.Leads))
	for i := range s.Leads {
		remember(known, &s.Leads[i])
	}

	return known
}

func remember(known map[string]bool, l *Lead) {
	for _, key := range l.keys() {
		known[key] = true
	}
}

func isKnown(known map[string]bool, l *Lead) bool {
	return slices.ContainsFunc(l.keys(), func(key string) bool { return known[key] })
}

// keys lists everything that identifies a business. Two leads that share any of
// them count as the same one.
func (l *Lead) keys() []string {
	keys := append(strings.Split(l.Email, ", "), l.ID, siteDomain(l.Website),
		strings.ToLower(strings.Join(strings.Fields(l.Name), " ")+"|"+l.State))

	if l.Phone != "" {
		keys = append(keys, l.Phone)
	}

	return keys
}

func (s *store) unsent() []int {
	var indexes []int

	for i := range s.Leads {
		if !s.Leads[i].Sent {
			indexes = append(indexes, i)
		}
	}

	return indexes
}

// exportCSV writes a copy of all leads that opens in Excel.
func (s *store) exportCSV() (string, error) {
	path := filepath.Join(filepath.Dir(s.path), "leads.csv")

	file, err := os.Create(path)
	if err != nil {
		return "", fmt.Errorf("write leads.csv (close it if it is open in Excel): %w", err)
	}
	defer file.Close()

	records := [][]string{header}

	for i := range s.Leads {
		row := s.Leads[i].row()
		for j := range row {
			row[j] = safeCell(row[j])
		}

		records = append(records, row)
	}

	if _, err := file.WriteString("\ufeff"); err != nil {
		return "", fmt.Errorf("write leads.csv: %w", err)
	}

	if err := csv.NewWriter(file).WriteAll(records); err != nil {
		return "", fmt.Errorf("write leads.csv: %w", err)
	}

	return path, nil
}

// safeCell stops spreadsheets from running listing text as a formula.
func safeCell(value string) string {
	if value != "" && strings.ContainsRune("=+-@", rune(value[0])) {
		return "'" + value
	}

	return value
}
