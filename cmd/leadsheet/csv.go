package main

import (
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
	leadsPerFile = 100
	idColumn     = "ID"
	utf8BOM      = "\ufeff" // makes Excel read the file as UTF-8
)

var (
	csvName = regexp.MustCompile(`^leads-(\d+)\.csv$`)
	usPhone = regexp.MustCompile(`^\+1\D*(\d{3})\D*(\d{3})\D*(\d{4})$`)
)

// header names the columns of Lead.row. It must match HEADER in sheet.gs.
func header() []string {
	return []string{
		"Business", "Email", "Phone", "Website", "Best Service", "Other Services", "Why", "Priority", "Category",
		"City", "State", "Address", "Rating", "Reviews", "Platform", "Keyword", "Google Maps", "Found On", idColumn,
	}
}

// writeCSV moves the waiting leads to leads-1.csv, leads-2.csv and so on in dir.
// Rows are only ever appended, so changes the user made to a file are kept.
func (s *store) writeCSV(dir string) (int, error) {
	if len(s.Leads) == 0 {
		return 0, nil
	}

	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return 0, fmt.Errorf("create leads folder: %w", err)
	}

	number, err := lastCSV(dir)
	if err != nil {
		return 0, err
	}

	number = max(number, 1)

	used, ids, err := readCSV(csvPath(dir, number))
	if err != nil {
		return 0, err
	}

	// A run that stopped before saving its state may have written some already.
	var rows [][]string

	for i := range s.Leads {
		if !ids[s.Leads[i].ID] {
			rows = append(rows, csvRow(&s.Leads[i]))
		}
	}

	for len(rows) > 0 {
		if used >= leadsPerFile {
			number++
			used = 0
		}

		count := min(leadsPerFile-used, len(rows))
		if err := appendCSV(csvPath(dir, number), rows[:count]); err != nil {
			return 0, err
		}

		rows = rows[count:]
		used += count
	}

	count := len(s.Leads)
	s.forget()

	return count, s.save()
}

func csvPath(dir string, number int) string {
	return filepath.Join(dir, "leads-"+strconv.Itoa(number)+".csv")
}

// lastCSV is the highest file number in dir, or 0 if there is none.
func lastCSV(dir string) (int, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return 0, fmt.Errorf("read leads folder: %w", err)
	}

	last := 0

	for _, file := range files {
		if match := csvName.FindStringSubmatch(file.Name()); match != nil {
			if number, err := strconv.Atoi(match[1]); err == nil {
				last = max(last, number)
			}
		}
	}

	return last, nil
}

// readCSV returns the number of leads in a file and their IDs. A missing file is
// empty.
func readCSV(path string) (int, map[string]bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil, nil
	}

	if err != nil {
		return 0, nil, fmt.Errorf("read leads file: %w", err)
	}

	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte(utf8BOM))))
	r.FieldsPerRecord = -1 // the user may have added columns
	r.LazyQuotes = true

	rows, err := r.ReadAll()
	if err != nil {
		return 0, nil, fmt.Errorf("read %s: %w", path, err)
	}

	if len(rows) == 0 {
		return 0, nil, nil
	}

	ids := make(map[string]bool, len(rows))

	for i, name := range rows[0] {
		if name != idColumn {
			continue
		}

		for _, row := range rows[1:] {
			if i < len(row) {
				ids[row[i]] = true
			}
		}
	}

	return len(rows) - 1, ids, nil
}

// appendCSV adds rows with a single write. It fails without changing anything
// while Excel has the file open.
func appendCSV(path string, rows [][]string) error {
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read leads file: %w", err)
	}

	var text bytes.Buffer

	w := csv.NewWriter(&text)

	switch {
	case len(old) == 0:
		text.WriteString(utf8BOM)

		rows = append([][]string{header()}, rows...)
	case old[len(old)-1] != '\n':
		text.WriteByte('\n')
	}

	if err := w.WriteAll(rows); err != nil {
		return fmt.Errorf("encode leads: %w", err)
	}

	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, filePerm)
	if err != nil {
		return fmt.Errorf("open leads file (close it if it is open in Excel): %w", err)
	}

	_, err = file.Write(text.Bytes())

	if err := errors.Join(err, file.Close()); err != nil {
		return fmt.Errorf("write leads file: %w", err)
	}

	return nil
}

// csvRow is a row that a spreadsheet program shows as plain text. Text from
// Google Maps or a website must not run as a formula.
func csvRow(l *Lead) []string {
	row := l.row()

	for i, value := range row {
		value = usPhone.ReplaceAllString(value, "($1) $2-$3")
		if value != "" && strings.ContainsRune("=+-@\t\r", rune(value[0])) {
			value = "'" + value
		}

		row[i] = value
	}

	return row
}
