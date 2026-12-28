package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gosom/google-maps-scraper/internal/leads"
)

func TestLeadsRoutes(t *testing.T) {
	manager, err := leads.New(t.TempDir(), "unused")
	if err != nil {
		t.Fatal(err)
	}

	srv, err := New(NewService(nil, t.TempDir()), ":0", WithLeads(manager))
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, method, path, host, site, body string
		code                                 int
		contains                             string
	}{
		{"home link", "GET", "/", "localhost", "", "", http.StatusOK, `href="/leads"`},
		{"page", "GET", "/leads", "localhost:8080", "", "", http.StatusOK, "Our services"},
		{"no leads", "GET", "/leads/download", "127.0.0.1", "", "", http.StatusNotFound, "no saved leads"},
		{"run without services", "POST", "/leads/run", "localhost", "same-origin", "{}", http.StatusUnprocessableEntity, "services first"},
		{"other website", "POST", "/leads/services", "localhost", "cross-site", `{"services":"Evil"}`, http.StatusForbidden, ""},
		{"rebound domain", "GET", "/leads/data", "evil.example", "", "", http.StatusForbidden, ""},
		{"bad body", "POST", "/leads/services", "localhost", "same-origin", "{", http.StatusBadRequest, "could not be read"},
		{"save services", "POST", "/leads/services", "localhost", "same-origin", `{"services":"SEO"}`, http.StatusOK, ""},
		{"data", "GET", "/leads/data", "[::1]:8080", "", "", http.StatusOK, `"services":"SEO\n","leads":[]`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.Host = tt.host

			if tt.site != "" {
				req.Header.Set("Sec-Fetch-Site", tt.site)
			}

			rec := httptest.NewRecorder()
			srv.srv.Handler.ServeHTTP(rec, req)

			if rec.Code != tt.code || !strings.Contains(rec.Body.String(), tt.contains) {
				t.Fatalf("got %d %s", rec.Code, rec.Body)
			}
		})
	}
}
