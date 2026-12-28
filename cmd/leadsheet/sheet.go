package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

//go:embed sheet.gs
var sheetScript string

const inboxFiles = "leads-*.json"

// writeScript saves the Apps Script to paste into the sheet.
func (s *store) writeScript() error {
	path := filepath.Join(filepath.Dir(s.path), "sheet-script.txt")
	if err := os.WriteFile(path, []byte(sheetScript), filePerm); err != nil {
		return fmt.Errorf("write sheet script: %w", err)
	}

	return nil
}

// send puts unsent leads in the inbox, a folder that Google Drive syncs. The
// sheet's script collects them from there and removes the file.
func (s *store) send(inbox string) (int, error) {
	unsent := s.unsent()
	if len(unsent) == 0 {
		return 0, nil
	}

	// Do not create the Drive folder itself: if it is missing, Drive is not running.
	if _, err := os.Stat(filepath.Dir(inbox)); err != nil {
		return 0, fmt.Errorf("no access to Google Drive for desktop: %w", err)
	}

	if err := os.MkdirAll(inbox, dirPerm); err != nil {
		return 0, fmt.Errorf("create inbox: %w", err)
	}

	rows := make([][]string, len(unsent))
	for i, index := range unsent {
		rows[i] = s.Leads[index].row()
	}

	data, err := json.Marshal(rows)
	if err != nil {
		return 0, fmt.Errorf("encode rows: %w", err)
	}

	path := filepath.Join(inbox, "leads-"+time.Now().Format("20060102-150405.000")+".json")
	if err := os.WriteFile(path+".tmp", data, filePerm); err != nil {
		return 0, fmt.Errorf("write to inbox: %w", err)
	}

	if err := os.Rename(path+".tmp", path); err != nil {
		return 0, fmt.Errorf("write to inbox: %w", err)
	}

	for _, index := range unsent {
		s.Leads[index].Sent = true
	}

	return len(unsent), s.save()
}

// waiting counts inbox files that the sheet has not collected yet.
func waiting(inbox string) int {
	files, _ := filepath.Glob(filepath.Join(inbox, inboxFiles))

	return len(files)
}
