package leads

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gosom/google-maps-scraper/internal/safehttp"
)

const (
	siteWorkers      = 6
	siteTimeout      = 12 * time.Second
	slowPage         = 3 * time.Second
	maxSiteBytes     = 3 << 20
	maxSiteRedirects = 10
	notFound         = "none found in the homepage code"
)

// siteCheck is what a business's homepage shows. Fields are left out when the
// check could not tell.
type siteCheck struct {
	Problem   string   `json:"problem,omitempty"`
	Platform  string   `json:"platform,omitempty"`
	Store     string   `json:"online_store,omitempty"`
	Analytics string   `json:"analytics_and_ad_tags,omitempty"`
	Testing   string   `json:"ab_testing_tools,omitempty"`
	Email     string   `json:"email_marketing_tools,omitempty"`
	Issues    []string `json:"issues,omitempty"`
}

type checkFunc func(ctx context.Context, website string) siteCheck

// marker names a tool by text that its code leaves in a page.
type marker struct {
	name  string
	texts []string
}

var (
	platforms = []marker{
		{"Shopify", []string{"shopify.theme", "/cdn/shop/", "shopify-digital-wallet"}},
		{"WordPress", []string{"/wp-content/", "/wp-includes/", `content="wordpress`}},
		{"Wix", []string{"static.parastorage.com", `content="wix.com`}},
		{"Squarespace", []string{"static1.squarespace.com", "squarespace.context"}},
		{"Webflow", []string{"data-wf-site"}},
		{"Square Online", []string{"cdn3.editmysite.com", "square.site"}},
		{"GoDaddy Website Builder", []string{"img1.wsimg.com/isteam", "godaddy website builder"}},
		{"Duda", []string{"irp.cdn-website.com", "lirp.cdn-website.com"}},
	}
	stores = []marker{
		{"Shopify", []string{"shopify.theme", "/cdn/shop/", "shopify-digital-wallet"}},
		{"WooCommerce", []string{"/plugins/woocommerce/"}},
		{"BigCommerce", []string{"cdn11.bigcommerce.com"}},
	}
	analytics = []marker{
		{"Google Tag Manager", []string{"googletagmanager.com/gtm.js", "googletagmanager.com/ns.html", "gtm.start"}},
		{"Google Analytics", []string{"googletagmanager.com/gtag/js?id=g-", "google-analytics.com/"}},
		{"a Google tag", []string{"gtag(", "__wsb_google_measurement"}},
		{"Google Ads", []string{"googletagmanager.com/gtag/js?id=aw-", "googleadservices.com/"}},
		{"Meta Pixel", []string{"connect.facebook.net/en_us/fbevents.js", "facebook.com/tr?"}},
		{"Microsoft Clarity", []string{"clarity.ms/tag"}},
		{"Hotjar", []string{"static.hotjar.com"}},
	}
	testTools = []marker{
		{"Optimizely", []string{"cdn.optimizely.com"}},
		{"VWO", []string{"visualwebsiteoptimizer.com"}},
		{"Convert", []string{"convertexperiments.com"}},
		{"AB Tasty", []string{"try.abtasty.com"}},
	}
	emailTools = []marker{
		{"Klaviyo", []string{"static.klaviyo.com", "klaviyo.js"}},
		{"Mailchimp", []string{"chimpstatic.com", "list-manage.com"}},
		{"Constant Contact", []string{"ctctcdn.com"}},
		{"HubSpot", []string{"js.hs-scripts.com"}},
	}
)

func detect(page string, markers []marker) string {
	var names []string

	for _, m := range markers {
		for _, text := range m.texts {
			if strings.Contains(page, text) {
				names = append(names, m.name)

				break
			}
		}
	}

	return strings.Join(names, ", ")
}

// checkWebsite reads a homepage once, or twice if it was slow. It only reports
// what the page shows and does not try to get past sites that refuse it.
func checkWebsite(ctx context.Context, website string) siteCheck {
	client, err := safehttp.NewClient(nil, siteTimeout)
	if err != nil {
		return siteCheck{Problem: "the website could not be checked"}
	}

	client.CheckRedirect = func(_ *http.Request, via []*http.Request) error {
		if len(via) >= maxSiteRedirects {
			return errors.New("too many redirects")
		}

		return nil
	}

	return inspect(ctx, client, website)
}

func inspect(ctx context.Context, client *http.Client, website string) siteCheck {
	page, status, took, err := fetchSite(ctx, client, website)

	switch {
	case err != nil:
		return siteCheck{Problem: "the website did not open for our check, so nothing is known about it"}
	case status == http.StatusNotFound || status == http.StatusGone:
		return siteCheck{Problem: "the listed website address shows a page-not-found error"}
	case status != http.StatusOK:
		return siteCheck{Problem: "the website refused our automatic check, so nothing is known about it"}
	}

	if took >= slowPage {
		// One slow answer can be chance. Report it only if it happens again.
		if _, _, again, err := fetchSite(ctx, client, website); err == nil {
			took = min(took, again)
		}
	}

	return describe(page, took)
}

func describe(page string, took time.Duration) siteCheck {
	complete := len(page) < maxSiteBytes
	page = strings.ToLower(page)

	check := siteCheck{
		Platform: detect(page, platforms), Store: detect(page, stores), Analytics: detect(page, analytics),
		Testing: detect(page, testTools), Email: detect(page, emailTools),
	}

	if complete {
		if check.Analytics == "" && check.Platform == "Shopify" {
			check.Analytics = "unknown, because Shopify can load tags without showing them in the homepage code"
		}

		for _, field := range []*string{&check.Analytics, &check.Testing, &check.Email} {
			if *field == "" {
				*field = notFound
			}
		}

		if !strings.Contains(page, `name="viewport"`) && !strings.Contains(page, "name=viewport") &&
			!strings.Contains(page, "name='viewport'") {
			check.Issues = append(check.Issues, "no mobile viewport tag")
		}
	}

	if took >= slowPage {
		check.Issues = append(check.Issues, fmt.Sprintf("homepage HTML took %.1f seconds in two checks", took.Seconds()))
	}

	return check
}

func fetchSite(ctx context.Context, client *http.Client, website string) (page string, status int, took time.Duration, err error) {
	ctx, cancel := context.WithTimeout(ctx, siteTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, website, http.NoBody)
	if err != nil {
		return "", 0, 0, err
	}

	start := time.Now()

	resp, err := client.Do(req)
	if err != nil {
		return "", 0, 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSiteBytes))

	return string(body), resp.StatusCode, time.Since(start), err
}

// checkWebsites returns one check per lead, or nil for leads without a website.
func (m *Manager) checkWebsites(ctx context.Context, batch []Lead) []*siteCheck {
	var wg sync.WaitGroup

	checks := make([]*siteCheck, len(batch))
	slots := make(chan struct{}, siteWorkers)

	for i := range batch {
		if batch[i].Website == "" {
			continue
		}

		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			check := m.check(ctx, batch[i].Website)
			checks[i] = &check
		})
	}

	wg.Wait()

	return checks
}
