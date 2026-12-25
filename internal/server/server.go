// Package server wires the HTTP API and static UI for the agent.
package server

import (
	"log/slog"
	"net/http"
	"time"

	"homelab-hud/internal/config"
	"homelab-hud/internal/httpx"
)

type Options struct {
	Site      *config.Site
	StaticDir string
	Logger    *slog.Logger
	Now       func() time.Time
}

type Server struct {
	site       *config.Site
	staticDir  string
	logger     *slog.Logger
	started    time.Time
	now        func() time.Time
	mux        *http.ServeMux
	apiMethods map[string]string
}

func New(opts Options) *Server {
	s := &Server{
		site:      opts.Site,
		staticDir: opts.StaticDir,
		logger:    opts.Logger,
		now:       opts.Now,
	}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	if s.now == nil {
		s.now = time.Now
	}
	s.started = s.now()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/overview", s.handleOverview)
	mux.HandleFunc("/api", s.handleAPINotFound)
	mux.HandleFunc("/api/", s.handleAPINotFound)
	mux.HandleFunc("/", s.handleStatic)
	s.mux = mux
	s.apiMethods = map[string]string{
		"/api/v1/health":   "GET, HEAD",
		"/api/v1/overview": "GET, HEAD",
	}
	return s
}

// Handler returns the fully wrapped handler.
func (s *Server) Handler() http.Handler {
	var h http.Handler = s.mux
	h = httpx.HostGuard(s.site.AllowsHost, h)
	h = httpx.SecurityHeaders(h)
	h = httpx.Recoverer(s.logger, h)
	h = httpx.AccessLog(s.logger, h)
	return h
}

func (s *Server) handleAPINotFound(w http.ResponseWriter, r *http.Request) {
	if allow, ok := s.apiMethods[r.URL.Path]; ok {
		w.Header().Set("Allow", allow)
		httpx.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	httpx.WriteError(w, http.StatusNotFound, "not_found", "unknown API endpoint")
}

type healthResponse struct {
	Status        string `json:"status"`
	Version       string `json:"version"`
	UptimeSeconds int64  `json:"uptimeSeconds"`
	Time          string `json:"time"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	httpx.WriteJSON(w, http.StatusOK, healthResponse{
		Status:        "ok",
		Version:       versionString(),
		UptimeSeconds: int64(now.Sub(s.started).Seconds()),
		Time:          now.In(s.site.Location()).Format(time.RFC3339),
	})
}
