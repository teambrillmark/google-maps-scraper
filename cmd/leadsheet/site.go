package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gosom/google-maps-scraper/internal/safehttp"
)

const (
	siteTimeout  = 15 * time.Second
	slowResponse = 3 * time.Second
	maxSiteBytes = 3 << 20
	maxRedirects = 10

	googleAds       = "Google Ads"
	googleAnalytics = "Google Analytics"
)

// site is what a homepage's HTML shows. A tool that is not seen may still be
// in use, because some load later through a tag manager.
type site struct {
	Platform  string
	Store     bool
	Testing   string
	Ads       string
	Analytics string
	Email     string
	Booking   bool
	Mobile    bool
	HTTPS     bool
	Slow      time.Duration
	Year      int
}

type marker struct{ name, text string }

var (
	platformMarks = []marker{
		{platformShopify, "/cdn/shop/"}, {platformShopify, "shopify.theme"}, {platformShopify, "cdn.shopify.com/s/files"},
		{platformWordPress, "/wp-content/"}, {platformWordPress, "/wp-includes/"},
		{"Wix", "static.parastorage.com"}, {"Squarespace", "static1.squarespace.com"},
		{"Webflow", "data-wf-site"}, {"BigCommerce", "cdn11.bigcommerce.com"},
		{"GoDaddy", "img1.wsimg.com/isteam"}, {"Duda", "cdn-website.com"},
	}
	storeMarks = []marker{
		{platformShopify, "/cdn/shop/"}, {platformShopify, "shopify.theme"},
		{"WooCommerce", "/plugins/woocommerce/"}, {"BigCommerce", "cdn11.bigcommerce.com"},
	}
	testingMarks = []marker{
		{"Optimizely", "cdn.optimizely.com"}, {"VWO", "visualwebsiteoptimizer.com"},
		{"Convert", "convertexperiments.com"}, {"AB Tasty", "abtasty.com"},
		{"Adobe Target", "tt.omtrdc.net"}, {"GrowthBook", "growthbook.io"},
		{"Statsig", "statsigapi.net"}, {"Statsig", "@statsig/"}, {"LaunchDarkly", "launchdarkly.com"},
		{"Dynamic Yield", "dynamicyield.com"}, {"Kameleoon", "kameleoon."}, {"Intelligems", "intelligems.io"},
	}
	adMarks = []marker{
		{googleAds, "gtag/js?id=aw-"}, {googleAds, "googleadservices.com"}, {googleAds, "'aw-"}, {googleAds, `"aw-`},
		{"Meta Pixel", "fbevents.js"}, {"Meta Pixel", "facebook.com/tr?"},
		{"TikTok Pixel", "analytics.tiktok.com"}, {"Microsoft Ads", "bat.bing.com"},
	}
	analyticsMarks = []marker{
		{"Google Tag Manager", "googletagmanager.com/gtm.js"}, {"Google Tag Manager", "googletagmanager.com/ns.html"},
		{googleAnalytics, "gtag/js?id=g"}, {googleAnalytics, "google-analytics.com"}, {googleAnalytics, "gtag("},
		{"Clarity", "clarity.ms"}, {"Hotjar", "static.hotjar.com"}, {"Matomo", "matomo.js"}, {"Plausible", "plausible.io/js"},
	}
	emailMarks = []marker{
		{"Klaviyo", "klaviyo.com"}, {"Mailchimp", "chimpstatic.com"}, {"Mailchimp", "list-manage.com"},
		{"Constant Contact", "ctctcdn.com"}, {"HubSpot", "js.hs-scripts.com"}, {"Omnisend", "omnisnippet"},
		{"ActiveCampaign", "activehosted.com"},
	}
	// Any sign of online booking counts, because a wrong "no booking" claim looks careless.
	bookingWords = []string{
		"book now", "book online", "book an appointment", "book appointment", "book a ", "book your", "schedule", "booking",
		"appointment", "reserve", "calendly.com", "acuityscheduling.com", "mindbody", "vagaro",
	}

	copyrightYear = regexp.MustCompile(`(?:©|&copy;|&#169;|copyright)[^<>]{0,20}?(20\d\d)(?:\s*(?:-|–|&ndash;)\s*(20\d\d))?`)
	viewport      = regexp.MustCompile(`name\s*=\s*["']?viewport`)
)

func detect(page string, marks []marker) string {
	var names []string

	for _, m := range marks {
		if strings.Contains(page, m.text) && (len(names) == 0 || names[len(names)-1] != m.name) {
			names = append(names, m.name)
		}
	}

	return strings.Join(names, ", ")
}

// checkSite reads a homepage. It returns nil if the page could not be read, in
// which case nothing should be claimed about it.
func checkSite(ctx context.Context, website string) *site {
	client, err := safehttp.NewClient(nil, siteTimeout)
	if err != nil {
		return nil
	}

	client.CheckRedirect = func(_ *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errors.New("too many redirects")
		}

		return nil
	}

	page, https, took, err := fetchPage(ctx, client, website)
	if err != nil {
		return nil
	}

	if took >= slowResponse {
		// One slow answer can be chance, so it has to happen twice.
		if _, _, again, err := fetchPage(ctx, client, website); err == nil {
			took = min(took, again)
		}
	}

	found := inspect(page)
	found.HTTPS = https

	if took >= slowResponse {
		found.Slow = took
	}

	return found
}

func fetchPage(ctx context.Context, client *http.Client, website string) (page string, https bool, took time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, website, http.NoBody)
	if err != nil {
		return "", false, 0, err
	}

	start := time.Now()

	resp, err := client.Do(req)
	if err != nil {
		return "", false, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", false, 0, errors.New(resp.Status)
	}

	took = time.Since(start)
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSiteBytes))

	return string(body), resp.Request.URL.Scheme == "https", took, err
}

func inspect(page string) *site {
	page = strings.ToLower(page)
	platform, _, _ := strings.Cut(detect(page, platformMarks), ", ")

	found := &site{
		Platform: platform, Store: detect(page, storeMarks) != "", Testing: detect(page, testingMarks),
		Ads: detect(page, adMarks), Analytics: detect(page, analyticsMarks), Email: detect(page, emailMarks),
		Mobile: viewport.MatchString(page),
	}

	for _, word := range bookingWords {
		if strings.Contains(page, word) {
			found.Booking = true

			break
		}
	}

	for _, match := range copyrightYear.FindAllStringSubmatch(page, -1) {
		for _, text := range match[1:] {
			if year, err := strconv.Atoi(text); err == nil {
				found.Year = max(found.Year, year)
			}
		}
	}

	return found
}
