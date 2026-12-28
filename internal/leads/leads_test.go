package leads

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const scrapeID = "11111111-1111-1111-1111-111111111111"

const listings = `{"title":"Ace, Plumbing","address":"1 Main St","complete_address":{"country":"US"},"phone":"+1512-555-0100","web_site":"https://ace.example","latitude":30.1,"longitude":-97.7,"emails":["johndoe@ace.example","you@example.com","you@ace.example","a@ace.example","b@ace.example"]}
{"title":"Abroad","address":"9 High St","complete_address":{"country":"GB"}}
{"title":"=Bad()","address":"2 Main St","complete_address":{"country":"US"},"phone":"","web_site":"","latitude":0,"longitude":0}
{"title":"Over Limit","address":"3 Main St","complete_address":{"country":"US"}}
`

func newTestManager(t *testing.T, claude claudeFunc) *Manager {
	t.Helper()

	m, err := New(t.TempDir(), "unused")
	if err != nil {
		t.Fatal(err)
	}

	m.claude = claude
	m.lookup = func(context.Context, string) []string { return nil }
	m.check = func(context.Context, string) siteCheck { return siteCheck{} }

	if err := m.SaveServices("# ours\n- Website design - no website: listed\nSEO\n"); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(m.scrapeDir, scrapeID)
	writeTestFile(t, filepath.Join(dir, "state.json"), `{"status":"completed"}`)
	writeTestFile(t, filepath.Join(dir, "results.jsonl"), listings)

	return m
}

func writeTestFile(t *testing.T, path, text string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), filePerm); err != nil {
		t.Fatal(err)
	}
}

func fakeClaude(match string) claudeFunc {
	return func(_ context.Context, req request, answer any) error {
		text := match
		if req.Search {
			text = `{"searches":[{"job_title":"Plumber","city":"Austin","state":"Texas","job_id":"` + scrapeID + `","problem":""}]}`
		}

		return json.Unmarshal([]byte(text), answer)
	}
}

func runToEnd(t *testing.T, m *Manager, opts Options) Status {
	t.Helper()

	if err := m.Start(opts); err != nil {
		t.Fatal(err)
	}

	m.wg.Wait()

	return m.Status()
}

func TestRunSavesMatchesAndSkipsDuplicates(t *testing.T) {
	m := newTestManager(t, fakeClaude(`{"matches":[
		{"business":1,"services":[2,2,99],"reason":"Has a  site"},
		{"business":2,"services":[],"reason":"whatever"},
		{"business":9,"services":[1],"reason":"no such business"}]}`))
	opts := Options{Titles: 1, Limit: 2}

	status := runToEnd(t, m, opts)
	if status.Error != "" || status.Added != 2 || status.Matched != 2 || len(status.Warnings) != 1 || !strings.Contains(status.Warnings[0], "1 results outside the USA") {
		t.Fatalf("unexpected status: %+v", status)
	}

	rows, err := m.Leads()
	if err != nil {
		t.Fatal(err)
	}

	want := []Lead{
		{"Plumber", "Ace, Plumbing", "1 Main St", "+1 512-555-0100", "https://ace.example", "30.1", "-97.7", "SEO", "Has a site", "a@ace.example; b@ace.example"},
		{"Plumber", "'=Bad()", "2 Main St", "", "", "", "", "", noMatch, ""},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("got %+v\nwant %+v", rows, want)
	}

	before, _ := os.ReadFile(m.ResultsPath())

	status = runToEnd(t, m, opts)
	if status.Added != 0 || status.Duplicates != 2 || status.Matched != 0 {
		t.Fatalf("unexpected second status: %+v", status)
	}

	after, _ := os.ReadFile(m.ResultsPath())
	if string(before) != string(after) {
		t.Fatal("second run changed saved leads")
	}
}

func TestOldFileGainsEmails(t *testing.T) {
	m := newTestManager(t, fakeClaude(`{"matches":[]}`))
	writeTestFile(t, m.ResultsPath(), utf8BOM+strings.Join(csvHeader[:oldHeaderSize], ",")+
		"\r\nPlumber,\"Ace, Plumbing\",1 Main St,,,,,SEO,Kept\r\n")

	status := runToEnd(t, m, Options{Titles: 1, Limit: 1})
	if status.Error != "" || status.Added != 0 || status.Duplicates != 1 || status.Emails != 1 {
		t.Fatalf("unexpected status: %+v", status)
	}

	rows, err := m.Leads()
	if err != nil || len(rows) != 1 || rows[0].Email != "a@ace.example; b@ace.example" || rows[0].Reason != "Kept" {
		t.Fatalf("got %+v, %v", rows, err)
	}
}

func TestFindMissingEmails(t *testing.T) {
	m := newTestManager(t, nil)
	rows := []Lead{
		{Name: "Has", Website: "https://has.example", Email: "keep@has.example"},
		{Name: "Missing", Website: "https://missing.example"},
		{Name: "Placeholder", Website: "https://placeholder.example"},
		{Name: "No website"},
	}

	if err := writeLeads(m.ResultsPath(), rows); err != nil {
		t.Fatal(err)
	}

	m.lookup = func(_ context.Context, website string) []string {
		if website == "https://placeholder.example" {
			return []string{"you@example.com"}
		}

		return []string{"new@missing.example"}
	}

	if err := m.findEmails(t.Context(), rows); err != nil || m.Status().Emails != 1 {
		t.Fatalf("unexpected result: %v, %+v", err, m.Status())
	}

	rows[1].Email = "new@missing.example"

	got, err := m.Leads()
	if err != nil || !reflect.DeepEqual(got, rows) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestFailedMatchKeepsLeadsForLater(t *testing.T) {
	good := fakeClaude(`{"matches":[{"business":1,"services":[1],"reason":"Fits"},{"business":2,"services":[1],"reason":"Fits"}]}`)
	m := newTestManager(t, func(ctx context.Context, req request, answer any) error {
		if !req.Search {
			return errors.New("usage limit")
		}

		return good(ctx, req, answer)
	})

	status := runToEnd(t, m, Options{Limit: 2, Titles: 1})
	if status.Added != 2 || !strings.Contains(status.Error, "usage limit") {
		t.Fatalf("unexpected status: %+v", status)
	}

	m.claude = good

	status = runToEnd(t, m, Options{Limit: 2, Titles: 1})
	if status.Added != 0 || status.Matched != 2 || status.Error != "" {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestInventedSearchIDsAreRejected(t *testing.T) {
	for _, id := range []string{"", "../../secret", "22222222-2222-2222-2222-222222222222"} {
		m := newTestManager(t, func(_ context.Context, _ request, answer any) error {
			body, _ := json.Marshal(map[string]any{"searches": []map[string]string{{"job_id": id}}})

			return json.Unmarshal(body, answer)
		})

		status := runToEnd(t, m, Options{})
		if status.Error == "" || status.Added != 0 {
			t.Fatalf("%q: unexpected status: %+v", id, status)
		}
	}
}

func TestUnexpectedResultsFileIsLeftAlone(t *testing.T) {
	m := newTestManager(t, func(context.Context, request, any) error {
		t.Error("searched despite an unusable results file")

		return nil
	})
	writeTestFile(t, m.ResultsPath(), "a,b\n1,2\n")

	if status := runToEnd(t, m, Options{}); status.Error == "" {
		t.Fatal("expected an error")
	}

	data, _ := os.ReadFile(m.ResultsPath())
	if string(data) != "a,b\n1,2\n" {
		t.Fatalf("file changed: %q", data)
	}
}

func TestStartStopAndBusy(t *testing.T) {
	m := newTestManager(t, func(ctx context.Context, _ request, _ any) error {
		<-ctx.Done()

		return ctx.Err()
	})

	if err := m.Start(Options{}); err != nil {
		t.Fatal(err)
	}

	if err := m.Start(Options{}); !errors.Is(err, ErrBusy) {
		t.Fatalf("expected busy, got %v", err)
	}

	m.Stop()

	if status := m.Status(); status.Running || status.Step != "Stopped" || status.Error != "" {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestStartValidation(t *testing.T) {
	m := newTestManager(t, nil)

	for _, opts := range []Options{{Titles: 6}, {Limit: 21}, {Limit: -1}, {Searches: make6()}} {
		if err := m.Start(opts); err == nil {
			t.Errorf("expected %+v to be rejected", opts)
		}
	}

	if err := os.Remove(filepath.Join(m.dir, servicesFile)); err != nil {
		t.Fatal(err)
	}

	if err := m.Start(Options{}); !errors.Is(err, ErrNoServices) {
		t.Fatalf("expected missing services, got %v", err)
	}
}

func make6() []string {
	return strings.Split("a,b,c,d,e,f", ",")
}

func TestParseServices(t *testing.T) {
	got := parseServices(utf8BOM + "# note\n\n- Website design - no website: listed\r\nSEO: local\n* E-mail\n")
	want := []service{{"Website design", "Website design - no website: listed"}, {"SEO", "SEO: local"}, {"E-mail", "E-mail"}}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestDecodeAnswer(t *testing.T) {
	var answer map[string]string
	if err := decodeAnswer([]byte(`{"structured_output":{"a":"b"}}`), "", nil, &answer); err != nil || answer["a"] != "b" {
		t.Fatalf("got %v, %v", answer, err)
	}

	for _, body := range []string{"", "{}", `{"is_error":true,"result":"Please log in"}`} {
		if err := decodeAnswer([]byte(body), "", nil, &answer); err == nil {
			t.Errorf("expected %q to fail", body)
		}
	}
}

func TestPickStatesCoversTheCountry(t *testing.T) {
	var saved []Lead

	for code, name := range usStates {
		if name != "Ohio" && name != "Utah" {
			saved = append(saved, Lead{Address: "1 Main St, Town, " + code + " 12345, United States"})
		}
	}

	got := pickStates(2, saved)
	slices.Sort(got)

	if len(usStates) != 50 || !slices.Equal(got, []string{"Ohio", "Utah"}) {
		t.Fatalf("got %v of %d states", got, len(usStates))
	}
}
