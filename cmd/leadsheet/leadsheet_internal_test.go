package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPickKeywordsVariesAndSkipsUsed(t *testing.T) {
	first := pickKeywords(nil, 40)

	used := make([]string, 0, len(first))
	niches, cities := map[string]bool{}, map[string]bool{}

	for i := range first {
		used = append(used, first[i].String())
		niches[first[i].Niche] = true
		cities[first[i].City+first[i].State] = true
	}

	if len(first) != 40 || len(niches) != 40 || len(cities) != 40 {
		t.Fatalf("got %d searches, %d business types, %d cities", len(first), len(niches), len(cities))
	}

	for _, k := range pickKeywords(used, 200) {
		if slices.Contains(used, k.String()) {
			t.Fatalf("%s was used again", k.String())
		}
	}
}

func TestParseListings(t *testing.T) {
	got, err := parseListings([]byte("[{\"title\":\"A\"},{\"title\":\"B\"}]\n\n{\"title\":\"C\"}\n"))
	if err != nil || len(got) != 3 || got[2].Title != "C" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestCleanEmails(t *testing.T) {
	got := cleanEmails([]string{"example@domain.com", "info@fontmaker.com", "shop@gmail.com", "noreply@ace.com", "Info@ace.com", "u003einfo@ace.com", "900-0896/info@ace.com"}, "https://www.ace.com/x")
	if !slices.Equal(got, []string{"info@ace.com", "shop@gmail.com"}) {
		t.Fatalf("got %v", got)
	}
}

func TestSimilarDomains(t *testing.T) {
	if !similarDomains("kormanatx.com", "kormanjewelhouse.com") || similarDomains("sentinel.com", "1clearviewfn.com") {
		t.Fatal("domains were compared wrongly")
	}
}

func TestMatchServices(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	view := `<meta name="viewport">`

	tests := []struct {
		name, page               string
		booking                  bool
		best, priority, contains string
	}{
		{"tests already", view + `<script src="https://cdn.optimizely.com/js/1.js">/cdn/shop/`, false, serviceTesting, "High", "Optimizely"},
		{"store with ads", view + `/cdn/shop/ fbevents.js`, false, serviceCRO, "High", "Meta Pixel"},
		{"plain shopify", view + `/cdn/shop/ gtag(`, false, serviceShopify, "Medium", "Shopify"},
		{"no phone layout", `gtag(`, false, serviceDevices, "High", "viewport"},
		{"old wordpress", view + `/wp-content/ gtag( &copy; 2015 - 2020 Ace`, false, serviceWordPress, "Medium", "2020"},
		{"no booking", view + `gtag(`, true, serviceIntegration, "Medium", "booking"},
		{"has booking", view + `gtag( Book Now`, true, "", "", ""},
	}

	for _, tt := range tests {
		s := inspect(tt.page)
		s.HTTPS = true

		best, _, reason, priority := summarize(matchServices(s, tt.booking, now))
		if best != tt.best || priority != tt.priority || !strings.Contains(reason, tt.contains) {
			t.Errorf("%s: got %q, %q, %q", tt.name, best, priority, reason)
		}
	}
}

func TestRepeatedBusinessesAreKnown(t *testing.T) {
	saved := Lead{ID: "1", Name: "Ace  Roofing", State: "Texas", Phone: "+1512", Email: "a@ace.com, b@ace.com", Website: "https://www.ace.com/tx"}
	known := map[string]bool{}
	remember(known, &saved)

	other := Lead{ID: "2", Name: "Best", State: "Ohio", Phone: "+1614", Email: "x@best.com", Website: "https://best.com"}
	if isKnown(known, &other) {
		t.Fatal("a new business was treated as a repeat")
	}

	changes := map[string]func(*Lead){
		"id": func(l *Lead) { l.ID = "1" }, "phone": func(l *Lead) { l.Phone = "+1512" },
		"email": func(l *Lead) { l.Email = "x@best.com, b@ace.com" }, "website": func(l *Lead) { l.Website = "http://ace.com" },
		"name": func(l *Lead) { l.Name, l.State = "ace roofing", "Texas" },
	}
	for name, change := range changes {
		repeat := other
		change(&repeat)

		if !isKnown(known, &repeat) {
			t.Errorf("a repeated %s was not noticed", name)
		}
	}
}

func TestPendingLeads(t *testing.T) {
	for saved, want := range map[int]int{0: 100, 37: 63, 100: 100, 199: 1} {
		if got := pendingLeads(saved, 100); got != want {
			t.Errorf("%d saved: got %d, want %d", saved, got, want)
		}
	}
}

func TestConfirm(t *testing.T) {
	for text, want := range map[string]bool{"y\n": true, "YES\r\n": true, "n\n": false, "\n": false, "": false} {
		if got := confirm(t.Context(), bufio.NewReader(strings.NewReader(text)), 100); got != want {
			t.Errorf("%q: got %v", text, got)
		}
	}
}

func TestHeaderMatchesRowAndSheet(t *testing.T) {
	script, err := os.ReadFile("sheet.gs")
	if err != nil {
		t.Fatal(err)
	}

	_, text, _ := strings.Cut(string(script), "const HEADER = [")
	text, _, _ = strings.Cut(text, "]")

	names := strings.Split(text, ",")
	for i := range names {
		names[i] = strings.Trim(names[i], " '\r\n")
	}

	if !slices.Equal(names, header()) || len(header()) != len((&Lead{}).row()) {
		t.Fatalf("columns differ: %v and %v", names, header())
	}
}

func TestWriteCSVFillsFilesOf100(t *testing.T) {
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(t.TempDir(), "leads")
	leads := make([]Lead, 150)

	for i := range leads {
		leads[i] = Lead{ID: strconv.Itoa(i), Name: "Café, \"Ace\"", Phone: "+1 512-555-0100", Category: "=1+1"}
	}

	// The last batch repeats leads, as after a crash before the state was saved.
	for _, batch := range [][]Lead{leads[:60], leads[60:], leads[140:]} {
		s.Leads = slices.Clone(batch)
		if saved, err := s.writeCSV(dir); err != nil || saved != len(batch) || len(s.Leads) != 0 {
			t.Fatalf("got %d saved, %d waiting, %v", saved, len(s.Leads), err)
		}
	}

	for number, want := range map[int]int{1: 100, 2: 50, 3: 0} {
		if count, _, err := readCSV(csvPath(dir, number)); err != nil || count != want {
			t.Errorf("file %d: got %d leads, %v", number, count, err)
		}
	}

	data, _ := os.ReadFile(csvPath(dir, 1))
	if text := string(data); !strings.HasPrefix(text, utf8BOM+"Business,") || strings.Count(text, "Business,") != 1 ||
		!strings.Contains(text, "\"Café, \"\"Ace\"\"\",,(512) 555-0100,") || !strings.Contains(text, ",'=1+1,") {
		t.Errorf("unexpected text: %.300s", text)
	}
}

func TestWriteCSVKeepsLeadsOnFailure(t *testing.T) {
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, filePerm); err != nil {
		t.Fatal(err)
	}

	s.Leads = []Lead{{ID: "1"}}
	if _, err := s.writeCSV(blocked); err == nil || len(s.Leads) != 1 {
		t.Fatalf("got %v with %d waiting", err, len(s.Leads))
	}
}

func TestSendPutsEachLeadInTheInboxOnce(t *testing.T) {
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	s.Leads = make([]Lead, 150)
	s.Leads[0] = Lead{ID: "place-1", Name: "Ace", Email: "a@ace.com", Phone: "+1512"}
	saved := s.Leads[0]

	if _, err := s.send(filepath.Join(t.TempDir(), "missing", "inbox")); err == nil || len(s.Leads) != 150 {
		t.Fatalf("without Drive: got %v with %d waiting", err, len(s.Leads))
	}

	inbox := filepath.Join(t.TempDir(), "inbox")

	for _, want := range []int{150, 0} {
		if sent, err := s.send(inbox); err != nil || sent != want || waiting(inbox) != 1 {
			t.Fatalf("got %d sent, %v, %d files", sent, err, waiting(inbox))
		}
	}

	files, _ := filepath.Glob(filepath.Join(inbox, "*"))
	data, _ := os.ReadFile(files[0])

	var rows [][]string
	if err := json.Unmarshal(data, &rows); err != nil || len(files) != 1 || len(rows) != 150 || len(rows[0]) != len(header()) {
		t.Fatalf("got %d rows in %v, %v", len(rows), files, err)
	}

	again, err := openStore(filepath.Dir(s.path))
	if err != nil || len(again.Leads) != 0 || again.total() != 150 || !isKnown(again.known(), &saved) {
		t.Fatalf("reopened store: %v", err)
	}

	kept, _ := os.ReadFile(s.path)
	for _, detail := range []string{"place-1", "Ace", "a@ace.com", "+1512"} {
		if strings.Contains(string(kept), detail) {
			t.Errorf("%q is still stored after sending", detail)
		}
	}
}
