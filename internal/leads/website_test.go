package leads

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDescribe(t *testing.T) {
	wordpress := describe(`<meta name="viewport"><link href="/wp-content/themes/x.css">
		<script src="https://www.googletagmanager.com/gtag/js?id=G-ABC"></script><script src="/wp-content/plugins/woocommerce/a.js">`, time.Second)
	if wordpress.Platform != "WordPress" || wordpress.Store != "WooCommerce" || wordpress.Analytics != "Google Analytics" ||
		wordpress.Testing != notFound || len(wordpress.Issues) != 0 {
		t.Errorf("unexpected WordPress check: %+v", wordpress)
	}

	shopify := describe(`<script>Shopify.theme = {}</script>`, 4*time.Second)
	if shopify.Platform != "Shopify" || !strings.HasPrefix(shopify.Analytics, "unknown") || len(shopify.Issues) != 2 {
		t.Errorf("unexpected Shopify check: %+v", shopify)
	}

	// Tags can be loaded through the site's own address, without a Google URL.
	for _, page := range []string{`w[l].push({'gtm.start': 1})`, `gtag("consent", "default")`} {
		if check := describe(page, 0); check.Analytics == notFound {
			t.Errorf("missed the tag in %s", page)
		}
	}

	// A page that was cut off cannot show that something is missing.
	if cut := describe(strings.Repeat("x", maxSiteBytes), 0); cut.Analytics != "" || len(cut.Issues) != 0 {
		t.Errorf("unexpected partial check: %+v", cut)
	}
}

func TestInspectReportsUnreadableSites(t *testing.T) {
	for status, want := range map[int]string{403: "refused", 429: "refused", 404: "page-not-found"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		check := inspect(t.Context(), server.Client(), server.URL)
		server.Close()

		if !strings.Contains(check.Problem, want) || check.Analytics != "" {
			t.Errorf("%d: unexpected check: %+v", status, check)
		}
	}

	if check := inspect(t.Context(), http.DefaultClient, "http://127.0.0.1:1"); !strings.Contains(check.Problem, "did not open") {
		t.Errorf("unexpected check: %+v", check)
	}
}

func TestMatchPromptIncludesChecks(t *testing.T) {
	prompt, err := matchPrompt([]service{{"SEO", "SEO"}}, []Lead{{Name: "A", Website: "https://a.example"}, {Name: "B"}},
		[]*siteCheck{{Platform: "Shopify"}, nil})
	if err != nil || strings.Count(prompt, `"website_check"`) != 1 || !strings.Contains(prompt, `"platform":"Shopify"`) {
		t.Fatalf("got %v: %s", err, prompt)
	}
}
