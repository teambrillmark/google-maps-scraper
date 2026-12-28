package web

import (
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/gosom/google-maps-scraper/internal/leads"
)

const maxLeadsBody = 64 << 10

// Option configures optional parts of the server.
type Option func(*Server)

// WithLeads adds the Find Leads page.
func WithLeads(manager *leads.Manager) Option {
	return func(s *Server) { s.leads = manager }
}

type leadsData struct {
	Status   leads.Status `json:"status"`
	Services string       `json:"services"`
	Leads    []leads.Lead `json:"leads"`
	Error    string       `json:"error"`
}

func (s *Server) registerLeads(mux *http.ServeMux) {
	routes := http.NewServeMux()
	routes.HandleFunc("GET /leads", s.leadsPage)
	routes.HandleFunc("GET /leads/data", s.leadsData)
	routes.HandleFunc("GET /leads/status", s.leadsStatus)
	routes.HandleFunc("GET /leads/download", s.leadsDownload)
	routes.HandleFunc("POST /leads/services", s.leadsServices)
	routes.HandleFunc("POST /leads/run", s.leadsRun)
	routes.HandleFunc("POST /leads/stop", s.leadsStop)

	// A run spends the user's Claude usage, so other websites must not be able to start one.
	handler := localHostOnly(http.NewCrossOriginProtection().Handler(routes))
	mux.Handle("/leads", handler)
	mux.Handle("/leads/", handler)
}

// localHostOnly rejects domain names other than localhost, which blocks DNS rebinding.
func localHostOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if name, _, err := net.SplitHostPort(host); err == nil {
			host = name
		}

		if !strings.EqualFold(host, "localhost") && net.ParseIP(strings.Trim(host, "[]")) == nil {
			http.Error(w, "open this page with localhost or an IP address", http.StatusForbidden)

			return
		}

		next.ServeHTTP(w, r)
	})
}

func (s *Server) leadsPage(w http.ResponseWriter, _ *http.Request) {
	if err := s.tmpl["static/templates/leads.html"].Execute(w, nil); err != nil {
		log.Printf("render leads page: %v", err)
	}
}

func (s *Server) leadsData(w http.ResponseWriter, _ *http.Request) {
	data := leadsData{Status: s.leads.Status(), Leads: []leads.Lead{}}

	services, servicesErr := s.leads.Services()
	data.Services = services

	rows, rowsErr := s.leads.Leads()
	if rows != nil {
		data.Leads = rows
	}

	if err := errors.Join(servicesErr, rowsErr); err != nil {
		data.Error = err.Error()
	}

	renderJSON(w, http.StatusOK, data)
}

func (s *Server) leadsStatus(w http.ResponseWriter, _ *http.Request) {
	renderJSON(w, http.StatusOK, s.leads.Status())
}

func (s *Server) leadsDownload(w http.ResponseWriter, r *http.Request) {
	if _, err := os.Stat(s.leads.ResultsPath()); err != nil {
		http.Error(w, "no saved leads yet", http.StatusNotFound)

		return
	}

	w.Header().Set("Content-Disposition", "attachment; filename=results.csv")
	w.Header().Set("Content-Type", "text/csv")
	http.ServeFile(w, r, s.leads.ResultsPath())
}

func (s *Server) leadsServices(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Services string `json:"services"`
	}
	if !readLeadsBody(w, r, &body) {
		return
	}

	if err := s.leads.SaveServices(body.Services); err != nil {
		leadsError(w, http.StatusUnprocessableEntity, err)

		return
	}

	renderJSON(w, http.StatusOK, struct{}{})
}

func (s *Server) leadsRun(w http.ResponseWriter, r *http.Request) {
	var opts leads.Options
	if !readLeadsBody(w, r, &opts) {
		return
	}

	err := s.leads.Start(opts)
	if errors.Is(err, leads.ErrBusy) {
		leadsError(w, http.StatusConflict, err)

		return
	}

	if err != nil {
		leadsError(w, http.StatusUnprocessableEntity, err)

		return
	}

	renderJSON(w, http.StatusAccepted, s.leads.Status())
}

func (s *Server) leadsStop(w http.ResponseWriter, _ *http.Request) {
	s.leads.Stop()
	renderJSON(w, http.StatusOK, s.leads.Status())
}

func readLeadsBody(w http.ResponseWriter, r *http.Request, target any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLeadsBody)).Decode(target)
	if err != nil {
		leadsError(w, http.StatusBadRequest, errors.New("the request could not be read"))

		return false
	}

	return true
}

func leadsError(w http.ResponseWriter, code int, err error) {
	renderJSON(w, code, apiError{Code: code, Message: err.Error()})
}
