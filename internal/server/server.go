package server

import (
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"homelab-hud/internal/auth"
	"homelab-hud/internal/collect"
	"homelab-hud/internal/config"
	"homelab-hud/internal/httpx"
	"homelab-hud/internal/policy"
	"homelab-hud/internal/registry"
	"homelab-hud/internal/speedtest"
	"homelab-hud/internal/store"
	"homelab-hud/internal/txn"
)

type Options struct {
	Site       *config.Site
	StaticDir  string
	ConfigPath string
	Logger     *slog.Logger
	Now        func() time.Time
	Collector  *collect.Manager
	Store      *store.Store
	Auth       *auth.Manager
	Registry   *registry.Store
	Txn        *txn.Manager
	Policy     *policy.Manager
	Speed      *speedtest.Manager
}

type Server struct {
	site       *config.Site
	staticDir  string
	configPath string
	logger     *slog.Logger
	started    time.Time
	now        func() time.Time
	col        *collect.Manager
	st         *store.Store
	auth       *auth.Manager
	reg        *registry.Store
	txnMgr     *txn.Manager
	policyMgr  *policy.Manager
	speed      *speedtest.Manager
	toolMu     sync.Mutex
	speedMu    sync.Mutex
	mux        *http.ServeMux
	apiMethods map[string]string
}

func New(opts Options) *Server {
	s := &Server{
		site:       opts.Site,
		staticDir:  opts.StaticDir,
		configPath: opts.ConfigPath,
		logger:     opts.Logger,
		now:        opts.Now,
		col:        opts.Collector,
		st:         opts.Store,
		auth:       opts.Auth,
		reg:        opts.Registry,
		txnMgr:     opts.Txn,
		policyMgr:  opts.Policy,
		speed:      opts.Speed,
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
	mux.HandleFunc("GET /api/v1/dhcp/static", s.handleDHCPStaticGet)
	mux.HandleFunc("PUT /api/v1/dhcp/static", s.handleDHCPStaticPut)
	mux.HandleFunc("PUT /api/v1/proxy/mode", s.handleProxyMode)
	mux.HandleFunc("PUT /api/v1/proxy/select", s.handleProxySelect)
	mux.HandleFunc("GET /api/v1/policy", s.handlePolicyGet)
	mux.HandleFunc("PUT /api/v1/policy/devices/{mac}", s.handlePolicyPut)
	mux.HandleFunc("DELETE /api/v1/policy/devices/{mac}", s.handlePolicyDelete)
	mux.HandleFunc("POST /api/v1/policy/lift-all", s.handlePolicyLiftAll)
	mux.HandleFunc("GET /api/v1/samba/shares", s.handleSambaSharesGet)
	mux.HandleFunc("PUT /api/v1/samba/shares", s.handleSambaSharesPut)
	mux.HandleFunc("POST /api/v1/services/{unit}/restart", s.handleServiceRestart)
	mux.HandleFunc("POST /api/v1/system/wan-reconnect", s.handleWANReconnect)
	mux.HandleFunc("GET /api/v1/system/backups", s.handleListBackups)
	mux.HandleFunc("POST /api/v1/system/backups", s.handleCreateBackup)
	mux.HandleFunc("GET /api/v1/system/backups/{name}/download", s.handleDownloadBackup)
	mux.HandleFunc("DELETE /api/v1/system/backups/{name}", s.handleDeleteBackup)
	mux.HandleFunc("POST /api/v1/system/restore", s.handleRestoreBackup)
	mux.HandleFunc("GET /api/v1/rescue", s.handleRescueStatus)
	mux.HandleFunc("GET /api/v1/transactions/pending", s.handlePending)
	mux.HandleFunc("POST /api/v1/transactions/{id}/confirm", s.handleTxnConfirm)
	mux.HandleFunc("POST /api/v1/transactions/{id}/cancel", s.handleTxnCancel)
	mux.HandleFunc("POST /api/v1/speedtest/wan", s.handleSpeedtest("wan"))
	mux.HandleFunc("POST /api/v1/speedtest/lan", s.handleSpeedtest("lan"))
	mux.HandleFunc("POST /api/v1/speedtest/proxy", s.handleSpeedtest("proxy"))
	mux.HandleFunc("GET /api/v1/speedtest/results", s.handleSpeedResults)
	mux.HandleFunc("POST /api/v1/tools/ping", s.handlePingTool)
	mux.HandleFunc("POST /api/v1/tools/traceroute", s.handleTracerouteTool)
	mux.HandleFunc("POST /api/v1/tools/dns", s.handleDNSTool)
	mux.HandleFunc("POST /api/v1/tools/port", s.handlePortTool)
	mux.HandleFunc("POST /api/v1/tools/capture", s.handleCaptureTool)
	mux.HandleFunc("GET /api/v1/tools/conntrack", s.handleConntrackTool)
	mux.HandleFunc("POST /mcp", s.handleMCP)
	mux.HandleFunc("GET /mcp", s.handleMCP)
	mux.HandleFunc("GET /llms.txt", s.handleLLMsTxt)
	mux.HandleFunc("GET /api/v1/stream", s.handleStream)
	mux.HandleFunc("/api", s.handleAPINotFound)
	mux.HandleFunc("/api/", s.handleAPINotFound)
	mux.HandleFunc("/", s.handleStatic)
	s.mux = mux
	s.apiMethods = map[string]string{
		"/api/v1/health":               "GET, HEAD",
		"/api/v1/overview":             "GET, HEAD",
		"/api/v1/network":              "GET, HEAD",
		"/api/v1/clients":              "GET, HEAD",
		"/api/v1/proxy":                "GET, HEAD",
		"/api/v1/storage":              "GET, HEAD",
		"/api/v1/services":             "GET, HEAD",
		"/api/v1/hardware":             "GET, HEAD",
		"/api/v1/wan":                  "GET, HEAD",
		"/api/v1/vnstat":               "GET, HEAD",
		"/api/v1/telemetry":            "GET, HEAD",
		"/api/v1/timeline":             "GET, HEAD",
		"/api/v1/history/interfaces":   "GET, HEAD",
		"/api/v1/history/host":         "GET, HEAD",
		"/api/v1/stream":               "GET, HEAD",
		"/api/v1/auth/me":              "GET, HEAD",
		"/api/v1/auth/login":           "POST",
		"/api/v1/auth/logout":          "POST",
		"/api/v1/tokens":               "GET, POST",
		"/api/v1/audit":                "GET, HEAD",
		"/api/v1/registry":             "GET, POST",
		"/api/v1/dhcp/static":          "GET, PUT",
		"/api/v1/proxy/mode":           "PUT",
		"/api/v1/proxy/select":         "PUT",
		"/api/v1/policy":               "GET, HEAD",
		"/api/v1/policy/lift-all":      "POST",
		"/api/v1/samba/shares":         "GET, PUT",
		"/api/v1/system/wan-reconnect": "POST",
		"/api/v1/system/backups":       "GET, POST",
		"/api/v1/system/restore":       "POST",
		"/api/v1/rescue":               "GET, HEAD",
		"/api/v1/transactions/pending": "GET, HEAD",
		"/api/v1/speedtest/results":    "GET, HEAD",
		"/api/v1/tools/conntrack":      "GET, HEAD",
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
