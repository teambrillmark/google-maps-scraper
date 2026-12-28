package main

import (
	"context"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	maxEmails  = 3
	samePrefix = 6
	dnsTimeout = 5 * time.Second
)

// Website templates ship with made-up addresses such as example@domain.com.
var (
	fakeNames   = []string{"example", "you", "user", "name", "yourname", "youremail", "johndoe", "john.doe", "janedoe", "test"}
	fakeDomains = []string{
		"domain.com", "example.com", "example.org", "email.com", "company.com", "yourdomain.com", "yoursite.com",
		"mysite.com", "website.com", "address.com", "yourcompany.com",
	}
	// Small businesses often use these instead of their own domain.
	freeProviders = []string{
		"gmail.com", "yahoo.com", "outlook.com", "hotmail.com", "aol.com", "icloud.com", "live.com", "msn.com", "me.com",
		"comcast.net", "att.net", "sbcglobal.net", "verizon.net", "bellsouth.net", "cox.net", "protonmail.com", "ymail.com",
	}
	unwantedNames = []string{"noreply", "no-reply", "donotreply", "privacy", "abuse", "webmaster", "careers", "jobs"}
)

// cleanEmails drops made-up and unhelpful addresses, and those of other companies
// such as the web designer. Addresses on the business's own domain come first.
func cleanEmails(emails []string, website string) []string {
	var own, other []string

	domain := siteDomain(website)

	for _, email := range emails {
		// Page code or a phone number can be stuck to the front of an address.
		email = strings.ToLower(strings.TrimSpace(email))
		email = email[strings.LastIndex(email, "/")+1:]
		email = strings.TrimPrefix(email, "u003e")

		name, host, ok := strings.Cut(email, "@")
		if !ok || name == "" || slices.Contains(own, email) || slices.Contains(other, email) || slices.Contains(fakeNames, name) || slices.Contains(fakeDomains, host) || slices.Contains(unwantedNames, name) {
			continue
		}

		switch {
		case host == domain || strings.HasSuffix(domain, "."+host):
			own = append(own, email)
		case slices.Contains(freeProviders, host) || similarDomains(host, domain):
			other = append(other, email)
		}
	}

	return append(own, other...)
}

// deliverable keeps the first few addresses whose domain can receive email.
func deliverable(ctx context.Context, emails []string) []string {
	ctx, cancel := context.WithTimeout(ctx, dnsTimeout)
	defer cancel()

	var kept []string

	for _, email := range emails {
		_, host, _ := strings.Cut(email, "@")
		_, err := net.DefaultResolver.LookupMX(ctx, host)

		// Only a clear "does not exist" answer counts. Other failures may be ours.
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			continue
		}

		kept = append(kept, email)
		if len(kept) == maxEmails {
			break
		}
	}

	return kept
}

// similarDomains accepts a business that uses two domains, such as
// kormanatx.com for email and kormanjewelhouse.com for the website.
func similarDomains(a, b string) bool {
	return len(a) >= samePrefix && len(b) >= samePrefix && a[:samePrefix] == b[:samePrefix]
}

func siteDomain(website string) string {
	u, err := url.Parse(website)
	if err != nil {
		return ""
	}

	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}
