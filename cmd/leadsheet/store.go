package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const fingerprintBytes = 12

// Lead is one row of a CSV file or the sheet.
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
}

func (l *Lead) row() []string {
	return []string{
		l.Name, l.Email, l.Phone, l.Website, l.Best, l.Others, l.Reason, l.Priority, l.Category,
		l.City, l.State, l.Address, strconv.FormatFloat(l.Rating, 'f', -1, 64), strconv.Itoa(l.Reviews),
		l.Platform, l.Keyword, l.Map, l.Found, l.ID,
	}
}

// store is everything remembered between runs. Leads are only held here until
// they are in a CSV file or handed to the sheet. After that, just fingerprints remain, which
// recognize a repeated business but do not show who it is.
type store struct {
	path     string
	csvDir   string
	inbox    string
	Keywords []string `json:"used_keywords"`
	Sent     int      `json:"sent_leads"`
	Known    []string `json:"known"`
	Leads    []Lead   `json:"leads,omitempty"`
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

// total counts all leads found so far, in the sheet or on their way to it.
func (s *store) total() int {
	return s.Sent + len(s.Leads)
}

// forget drops the waiting leads and keeps only their fingerprints.
func (s *store) forget() {
	for i := range s.Leads {
		s.Known = append(s.Known, s.Leads[i].keys()...)
	}

	s.Sent += len(s.Leads)
	s.Leads = nil
}

// known holds the fingerprints of all leads found so far.
func (s *store) known() map[string]bool {
	known := make(map[string]bool, len(s.Known))
	for _, key := range s.Known {
		known[key] = true
	}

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

// fingerprint is a one-way code for something that identifies a business.
func fingerprint(value string) string {
	sum := sha256.Sum256([]byte(value))

	return hex.EncodeToString(sum[:fingerprintBytes])
}

// keys lists the fingerprints of everything that identifies a business. Two
// leads that share any of them count as the same one.
func (l *Lead) keys() []string {
	keys := append(strings.Split(l.Email, ", "), l.ID, siteDomain(l.Website),
		strings.ToLower(strings.Join(strings.Fields(l.Name), " ")+"|"+l.State))

	if l.Phone != "" {
		keys = append(keys, l.Phone)
	}

	for i := range keys {
		keys[i] = fingerprint(keys[i])
	}

	return keys
}
