package server

import (
	"log/slog"
	"net/http"
	"path/filepath"
	"time"

	"homelab-hud/internal/auth"
	"homelab-hud/internal/collect"
	"homelab-hud/internal/config"
	"homelab-hud/internal/httpx"
	"homelab-hud/internal/registry"
	"homelab-hud/internal/store"
)

type Options struct {
	Site      *config.Site
	StaticDir string
	Logger    *slog.Logger
	Now       func() time.Time
	Collector *collect.Manager
	Store     *store.Store
	Auth      *auth.Manager
	Registry  *registry.Store
}

type Server struct {
	site       *config.Site
	staticDir  string
	logger     *slog.Logger
	started    time.Time
	now        func() time.Time
	col        *collect.Manager
	st         *store.Store
	auth       *auth.Manager
	reg        *registry.Store
	mux        *http.ServeMux
	apiMethods map[string]string
}

func New(opts Options) *Server {
	s := &Server{
		site:      opts.Site,
		staticDir: opts.StaticDir,
		logger:    opts.Logger,
		now:       opts.Now,
		col:       opts.Collector,
		st:        opts.Store,
		auth:      opts.Auth,
		reg:       opts.Registry,
	}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.col == nil {
		s.col = collect.New(collect.Options{Site: opts.Site})
	}
	if s.reg == nil && opts.Site != nil {
		s.reg = registry.New(filepath.Join(opts.Site.DataDir, "registry.json"), registry.Options{})
	}
	s.started = s.now()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/overview", s.handleOverview)
	mux.HandleFunc("GET /api/v1/network", s.handleNetwork)
	mux.HandleFunc("GET /api/v1/clients", s.handleClients)
	mux.HandleFunc("GET /api/v1/proxy", s.handleProxy)
	mux.HandleFunc("GET /api/v1/storage", s.handleStorage)
	mux.HandleFunc("GET /api/v1/services", s.handleServices)
	mux.HandleFunc("GET /api/v1/hardware", s.handleHardware)
	mux.HandleFunc("GET /api/v1/wan", s.handleWAN)
	mux.HandleFunc("GET /api/v1/vnstat", s.handleVnstat)
	mux.HandleFunc("GET /api/v1/telemetry", s.handleTelemetry)
	mux.HandleFunc("GET /api/v1/timeline", s.handleTimeline)
	mux.HandleFunc("GET /api/v1/history/interfaces", s.handleHistoryInterfaces)
	mux.HandleFunc("GET /api/v1/history/host", s.handleHistoryHost)
	mux.HandleFunc("GET /api/v1/auth/me", s.handleAuthMe)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/v1/tokens", s.handleListTokens)
	mux.HandleFunc("POST /api/v1/tokens", s.handleCreateToken)
	mux.HandleFunc("DELETE /api/v1/tokens/{id}", s.handleRevokeToken)
	mux.HandleFunc("GET /api/v1/audit", s.handleAudit)
	mux.HandleFunc("GET /api/v1/registry", s.handleListRegistry)
	mux.HandleFunc("POST /api/v1/registry", s.handleUpsertRegistry)
	mux.HandleFunc("PUT /api/v1/registry/{id}", s.handleUpsertRegistryPath)
	mux.HandleFunc("DELETE /api/v1/registry/{id}", s.handleDeleteRegistry)
	mux.HandleFunc("POST /mcp", s.handleMCP)
	mux.HandleFunc("GET /mcp", s.handleMCP)
	mux.HandleFunc("GET /llms.txt", s.handleLLMsTxt)
	mux.HandleFunc("GET /api/v1/stream", s.handleStream)
	mux.HandleFunc("/api", s.handleAPINotFound)
	mux.HandleFunc("/api/", s.handleAPINotFound)
	mux.HandleFunc("/", s.handleStatic)
	s.mux = mux
	s.apiMethods = map[string]string{
		"/api/v1/health":             "GET, HEAD",
		"/api/v1/overview":           "GET, HEAD",
		"/api/v1/network":            "GET, HEAD",
		"/api/v1/clients":            "GET, HEAD",
		"/api/v1/proxy":              "GET, HEAD",
		"/api/v1/storage":            "GET, HEAD",
		"/api/v1/services":           "GET, HEAD",
		"/api/v1/hardware":           "GET, HEAD",
		"/api/v1/wan":                "GET, HEAD",
		"/api/v1/vnstat":             "GET, HEAD",
		"/api/v1/telemetry":          "GET, HEAD",
		"/api/v1/timeline":           "GET, HEAD",
		"/api/v1/history/interfaces": "GET, HEAD",
		"/api/v1/history/host":       "GET, HEAD",
		"/api/v1/stream":             "GET, HEAD",
		"/api/v1/auth/me":            "GET, HEAD",
		"/api/v1/auth/login":         "POST",
		"/api/v1/auth/logout":        "POST",
		"/api/v1/tokens":             "GET, POST",
		"/api/v1/audit":              "GET, HEAD",
		"/api/v1/registry":           "GET, POST",
	}
	return s
}

// Handler returns the fully wrapped handler.
func (s *Server) Handler() http.Handler {
	var h http.Handler = s.mux
	h = s.withAuth(h)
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
