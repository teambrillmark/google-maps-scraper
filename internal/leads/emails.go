package leads

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gosom/google-maps-scraper/gmaps"
)

const (
	emailWorkers = 5
	emailTimeout = 25 * time.Second
)

// Website templates often ship with these made-up addresses.
var (
	placeholderNames = []string{
		"you", "johndoe", "john.doe", "janedoe", "jane.doe", "yourname", "your.name", "youremail", "your.email",
	}
	placeholderDomains = []string{
		"example.com", "example.org", "example.net", "domain.com", "company.com", "yourdomain.com", "yourcompany.com",
		"yoursite.com", "yourwebsite.com", "mysite.com",
	}
)

type emailFunc func(ctx context.Context, website string) []string

// websiteEmails reads the homepage and, if needed, the contact pages.
func websiteEmails(ctx context.Context, website string) []string {
	entry := gmaps.Entry{WebSite: website}
	gmaps.EnrichWebsiteEmails(ctx, &entry)

	return entry.Emails
}

func joinEmails(emails []string) string {
	var usable []string

	for _, email := range emails {
		name, domain, ok := strings.Cut(strings.ToLower(email), "@")
		if ok && !slices.Contains(placeholderNames, name) && !slices.Contains(placeholderDomains, domain) {
			usable = append(usable, email)
		}
	}

	return strings.Join(usable, "; ")
}

// findEmails checks the websites of newly found leads that have no email.
func (m *Manager) findEmails(ctx context.Context, found []Lead) error {
	rows, err := m.Leads()
	if err != nil {
		return err
	}

	wanted := make(map[string]bool, len(found))
	for i := range found {
		wanted[found[i].key()] = true
	}

	var missing []Lead

	for i := range rows {
		if rows[i].Email == "" && rows[i].Website != "" && wanted[rows[i].key()] {
			missing = append(missing, rows[i])
		}
	}

	if len(missing) == 0 {
		return nil
	}

	m.update(func(s *Status) { s.Step = fmt.Sprintf("Checking %d websites for emails", len(missing)) })

	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		slots  = make(chan struct{}, emailWorkers)
		emails = map[string]string{}
	)

	for i := range missing {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			lookupCtx, cancel := context.WithTimeout(ctx, emailTimeout)
			defer cancel()

			if email := joinEmails(m.lookup(lookupCtx, missing[i].Website)); email != "" {
				mu.Lock()
				defer mu.Unlock()

				emails[missing[i].key()] = email
			}
		})
	}

	wg.Wait()

	if ctx.Err() != nil {
		return ctx.Err()
	}

	return m.saveEmails(emails)
}

func (m *Manager) saveEmails(found map[string]string) error {
	if len(found) == 0 {
		return nil
	}

	m.fileMu.Lock()
	defer m.fileMu.Unlock()

	rows, err := readLeads(m.ResultsPath())
	if err != nil {
		return err
	}

	count := 0

	for i := range rows {
		if email := found[rows[i].key()]; email != "" && rows[i].Email == "" {
			rows[i].Email = email
			count++
		}
	}

	if err := writeLeads(m.ResultsPath(), rows); err != nil {
		return err
	}

	m.update(func(s *Status) { s.Emails += count })

	return nil
}
