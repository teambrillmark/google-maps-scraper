package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const inboxFiles = "leads-*.json"

// send moves the waiting leads to the inbox, a folder that Google Drive syncs.
// The sheet's script collects them from there and removes the file.
func (s *store) send(inbox string) (int, error) {
	count := len(s.Leads)
	if count == 0 {
		return 0, nil
	}

	// Do not create the Drive folder itself: if it is missing, Drive is not running.
	if _, err := os.Stat(filepath.Dir(inbox)); err != nil {
		return 0, fmt.Errorf("no access to Google Drive for desktop: %w", err)
	}

	if err := os.MkdirAll(inbox, dirPerm); err != nil {
		return 0, fmt.Errorf("create inbox: %w", err)
	}

	rows := make([][]string, count)
	for i := range s.Leads {
		rows[i] = s.Leads[i].row()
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

	s.forget()

	return count, s.save()
}

// waiting counts inbox files that the sheet has not collected yet.
func waiting(inbox string) int {
	files, _ := filepath.Glob(filepath.Join(inbox, inboxFiles))

	return len(files)
}
