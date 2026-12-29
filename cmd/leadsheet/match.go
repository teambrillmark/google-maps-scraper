package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Services we offer, named as in our service list.
const (
	serviceTesting     = "A/B Test Development"
	serviceCRO         = "Conversion Rate Optimization (CRO)"
	serviceShopify     = "Shopify Development"
	serviceWordPress   = "WordPress Development"
	serviceLanding     = "Landing Page Designing"
	serviceIntegration = "Third-party Integrations"
	serviceAnalytics   = "Google Analytics 4 (GA4)"
	serviceDevices     = "Cross-device Testing"
	serviceFunctional  = "Functional Testing"
	servicePerformance = "Website Performance Optimization"
	serviceCRM         = "CRM Integration"
)

const (
	platformShopify   = "Shopify"
	platformWordPress = "WordPress"
	outdatedYears     = 3
	maxOffers         = 4
	highScore         = 80
	mediumScore       = 55
)

// offer is a service with the homepage evidence for it. A higher score means
// stronger evidence.
type offer struct {
	Service string
	Reason  string
	Score   int
}

func matchServices(s *site, booking bool, now time.Time) []offer {
	var offers []offer

	add := func(applies bool, score int, service, reason string) {
		if applies {
			offers = append(offers, offer{service, reason, score})
		}
	}

	add(s.Testing != "", 100, serviceTesting, "uses "+s.Testing+" for website tests")
	add(s.Slow > 0, 90, servicePerformance, fmt.Sprintf("homepage took %.1f seconds to respond, twice", s.Slow.Seconds()))
	add(!s.Mobile, 88, serviceDevices, "homepage has no mobile viewport tag, so it may not fit phones")
	add(!s.HTTPS, 86, serviceFunctional, "website opens without HTTPS")
	add(s.Store && s.Ads != "" && s.Testing == "", 84, serviceCRO, "online store with "+s.Ads+" and no A/B testing tool seen")
	add(s.Platform == platformShopify, 75, serviceShopify, "runs on Shopify")
	add(s.Ads != "" && !s.Store, 72, serviceLanding, "has "+s.Ads+" tags, so it may run ads")
	add(s.Analytics == "" && s.Ads == "" && s.Platform != platformShopify, 70, serviceAnalytics, "no analytics seen in the homepage code")
	add(s.Store && s.Ads == "" && s.Testing == "", 65, serviceCRO, "online store with no A/B testing tool seen")
	add(s.Email != "", 60, serviceCRM, "has "+s.Email+" installed")
	add(booking && !s.Booking, 58, serviceIntegration, "no online booking seen on the homepage")

	outdated := s.Year > 0 && now.Year()-s.Year >= outdatedYears
	add(s.Platform == platformWordPress && outdated, 78, serviceWordPress, fmt.Sprintf("WordPress site with a %d copyright date", s.Year))
	add(s.Platform == platformWordPress && !outdated, 50, serviceWordPress, "runs on WordPress")

	slices.SortStableFunc(offers, func(a, b offer) int { return cmp.Compare(b.Score, a.Score) })

	return offers
}

// summarize turns offers into the sheet's columns, naming each service once.
func summarize(offers []offer) (best, others, reason, priority string) {
	var names, reasons []string

	for _, o := range offers {
		if slices.Contains(names, o.Service) || len(names) == maxOffers {
			continue
		}

		names = append(names, o.Service)
		reasons = append(reasons, o.Reason)
	}

	if len(names) == 0 {
		return "", "", "", ""
	}

	priority = "Low"

	switch {
	case offers[0].Score >= highScore:
		priority = "High"
	case offers[0].Score >= mediumScore:
		priority = "Medium"
	}

	reason = strings.Join(reasons, "; ")

	return names[0], strings.Join(names[1:], ", "), strings.ToUpper(reason[:1]) + reason[1:], priority
}
