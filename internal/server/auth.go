package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"homelab-hud/internal/auth"
	"homelab-hud/internal/httpx"
)

type principalCtxKey struct{}

// principalFrom returns the authenticated principal attached by withAuth.
func principalFrom(r *http.Request) *auth.Principal {
	p, _ := r.Context().Value(principalCtxKey{}).(*auth.Principal)
	return p
}

func withPrincipal(r *http.Request, p *auth.Principal) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), principalCtxKey{}, p))
}

// clientIP resolves the caller IP for audit/limiting. Behind the loopback
// Caddy proxy RemoteAddr is always 127.0.0.1, so the first X-Forwarded-For
// hop is trusted only when the direct peer is loopback.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if net.ParseIP(first) != nil {
				return first
			}
		}
	}
	return host
}

func actorName(p *auth.Principal) string {
	if p == nil {
		return "anonymous"
	}
	switch p.Kind {
	case "session":
		return "session"
	case "token":
		return "token:" + p.Name
	case "disabled":
		return "auth-disabled"
	default:
		return p.Kind
	}
}

func (s *Server) audit(r *http.Request, actor, action, target, result string, details any) {
	if s.st == nil {
		return
	}
	if err := s.st.AddAudit(s.now(), actor, action, target, clientIP(r), result, details); err != nil {
		s.logger.Debug("audit write failed", "action", action, "err", err)
	}
}

// isPublicPath reports whether a path may be served without authentication.
func isPublicPath(path string) bool {
	switch path {
	case "/api/v1/health", "/api/v1/auth/login", "/api/v1/auth/me", "/llms.txt":
		return true
	}
	return false
}

// requiredScope maps a route to the token scope it needs ("" = handler checks
// or any authenticated principal).
func requiredScope(r *http.Request) string {
	path := r.URL.Path
	switch {
	case path == "/api/v1/audit":
		return "audit:read"
	case strings.HasPrefix(path, "/api/v1/registry"):
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return "registry:write"
		}
		return "read"
	case strings.HasPrefix(path, "/api/v1/dhcp/"):
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return "dhcp:write"
		}
		return "read"
	case path == "/api/v1/proxy/mode" || path == "/api/v1/proxy/select":
		return "proxy:write"
	case strings.HasPrefix(path, "/api/v1/policy"):
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return "policy:write"
		}
		return "read"
	case strings.HasPrefix(path, "/api/v1/samba"):
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return "samba:write"
		}
		return "read"
	case strings.HasPrefix(path, "/api/v1/transactions/"):
		return "" // handler checks the pending transaction's own scope
	case strings.HasPrefix(path, "/api/v1/system/"):
		if strings.HasSuffix(path, "/download") {
			return "system:write"
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return "system:write"
		}
		return "read"
	case strings.HasPrefix(path, "/api/v1/services/") && strings.HasSuffix(path, "/restart"):
		return "system:write"
	case strings.HasPrefix(path, "/api/v1/tokens"),
		path == "/api/v1/auth/logout",
		path == "/mcp":
		return ""
	case strings.HasPrefix(path, "/api/v1/"):
		return "read"
	default:
		return ""
	}
}

func isMutating(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// authenticate resolves the request's principal, if any: bearer token first,
// then the session cookie.
func (s *Server) authenticate(r *http.Request) *auth.Principal {
	if s.auth == nil {
		return &auth.Principal{Kind: "disabled", Scopes: []string{"admin"}}
	}
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return s.auth.TokenPrincipal(strings.TrimSpace(strings.TrimPrefix(h, "Bearer ")))
	}
	if c, err := r.Cookie(auth.SessionCookie); err == nil {
		return s.auth.SessionPrincipal(c.Value)
	}
	return nil
}

// withAuth enforces the auth lock. Disabled auth (or no manager, as in unit
// tests) passes everything with a "disabled" principal. Locked auth closes
// every non-public path. Enabled auth requires a valid session or token,
// scope-checks the route, and requires the CSRF header on cookie-authenticated
// mutations.
func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		protected := strings.HasPrefix(path, "/api/v1/") || path == "/mcp"
		if !protected || isPublicPath(path) {
			// Still attach a principal when one is presented (e.g. /auth/me).
			if p := s.authenticate(r); p != nil {
				next.ServeHTTP(w, withPrincipal(r, p))
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if s.auth == nil || s.auth.Disabled() {
			next.ServeHTTP(w, withPrincipal(r, &auth.Principal{Kind: "disabled", Scopes: []string{"admin"}}))
			return
		}
		if s.auth.Locked() {
			httpx.WriteError(w, http.StatusUnauthorized, "auth_locked",
				"authentication is locked: set a password with the homelab-agent CLI (see docs)")
			return
		}
		p := s.authenticate(r)
		if p == nil {
			h := w.Header()
			h.Set("WWW-Authenticate", `Bearer realm="homelab-hud"`)
			httpx.WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		// CSRF: cookie-authenticated mutations must echo the session token.
		// Bearer tokens are not ambient credentials and are exempt.
		if p.Kind == "session" && isMutating(r.Method) && path != "/api/v1/auth/logout" {
			got := r.Header.Get(auth.CSRFHeader)
			if subtle.ConstantTimeCompare([]byte(got), []byte(p.CSRF)) != 1 {
				httpx.WriteError(w, http.StatusForbidden, "csrf", "missing or invalid CSRF token")
				return
			}
		}
		if scope := requiredScope(r); scope != "" && !p.HasScope(scope) {
			httpx.WriteError(w, http.StatusForbidden, "forbidden", "principal lacks scope "+scope)
			return
		}
		next.ServeHTTP(w, withPrincipal(r, p))
	})
}

// decodeBody reads one JSON object with unknown fields rejected.
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_json", "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

type authMeResponse struct {
	Enabled       bool     `json:"enabled"`
	Locked        bool     `json:"locked"`
	Authenticated bool     `json:"authenticated"`
	Kind          string   `json:"kind,omitempty"`
	Name          string   `json:"name,omitempty"`
	Scopes        []string `json:"scopes,omitempty"`
	CSRF          string   `json:"csrf,omitempty"`
}

func (s *Server) meResponse(r *http.Request) authMeResponse {
	p := principalFrom(r)
	if s.auth == nil || (s.auth != nil && s.auth.Disabled()) {
		return authMeResponse{Enabled: false, Authenticated: true, Kind: "disabled", Scopes: []string{"*"}}
	}
	out := authMeResponse{Enabled: true, Locked: s.auth.Locked()}
	if p != nil {
		out.Authenticated = true
		out.Kind = p.Kind
		out.Name = p.Name
		out.Scopes = p.Scopes
		if p.Kind == "session" {
			out.CSRF = p.CSRF
		}
	}
	return out
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.meResponse(r))
}

type loginRequest struct {
	Password string `json:"password"`
}

func (s *Server) sessionCookieSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return true
	}
	// Direct loopback dev access over plain http: Secure cookies would be
	// dropped by some clients. Behind Caddy (https) the flag above applies.
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return false
		}
	}
	return true
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.sessionCookieSecure(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil || s.auth.Disabled() {
		httpx.WriteError(w, http.StatusConflict, "auth_disabled", "authentication is disabled")
		return
	}
	if s.auth.Locked() {
		httpx.WriteError(w, http.StatusServiceUnavailable, "auth_locked",
			"authentication is locked: set a password with the homelab-agent CLI (see docs)")
		return
	}
	ip := clientIP(r)
	if !s.auth.LoginAllowed(ip) {
		httpx.WriteError(w, http.StatusTooManyRequests, "rate_limited", "too many failed login attempts; try again in a minute")
		return
	}
	var req loginRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.Password == "" || !s.auth.CheckPassword(req.Password) {
		s.auth.RecordLoginFailure(ip)
		s.audit(r, "anonymous", "auth.login", "", "failed", nil)
		httpx.WriteError(w, http.StatusUnauthorized, "bad_password", "invalid password")
		return
	}
	s.auth.RecordLoginSuccess(ip)
	id, csrf, err := s.auth.CreateSession()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "session_error", "could not create session")
		return
	}
	s.setSessionCookie(w, r, id, int((7 * 24 * time.Hour).Seconds()))
	s.audit(r, "session", "auth.login", "", "ok", nil)
	p := &auth.Principal{Kind: "session", Name: "web session", CSRF: csrf, Scopes: []string{"read"}}
	_ = p
	httpx.WriteJSON(w, http.StatusOK, authMeResponse{
		Enabled: true, Authenticated: true, Kind: "session", Name: "web session",
		Scopes: []string{"read", "audit:read", "registry:write", "proxy:write", "policy:write", "dhcp:write", "samba:write", "system:write", "tokens:write"},
		CSRF:   csrf,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if s.auth != nil {
		if c, err := r.Cookie(auth.SessionCookie); err == nil {
			s.auth.DestroySession(c.Value)
		}
	}
	s.setSessionCookie(w, r, "", -1)
	s.audit(r, actorName(principalFrom(r)), "auth.logout", "", "ok", nil)
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- tokens -----------------------------------------------------------------

// canManageTokens: browser sessions always; bearer tokens only with admin.
func canManageTokens(p *auth.Principal) bool {
	if p == nil {
		return false
	}
	if p.Kind == "session" {
		return true
	}
	return p.Kind == "token" && p.HasScope("admin")
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil || s.auth.Disabled() {
		httpx.WriteError(w, http.StatusConflict, "auth_disabled", "authentication is disabled")
		return
	}
	if !canManageTokens(principalFrom(r)) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "token management requires a web session")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tokens": s.auth.ListTokens()})
}

type createTokenRequest struct {
	Name     string   `json:"name"`
	Scopes   []string `json:"scopes"`
	PinMAC   string   `json:"pinMac,omitempty"`
	PinHost  string   `json:"pinHost,omitempty"`
	Password string   `json:"password"`
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil || s.auth.Disabled() {
		httpx.WriteError(w, http.StatusConflict, "auth_disabled", "authentication is disabled")
		return
	}
	p := principalFrom(r)
	if !canManageTokens(p) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "token management requires a web session")
		return
	}
	var req createTokenRequest
	if !decodeBody(w, r, &req) {
		return
	}
	// Re-authentication is mandatory for token creation (plan §10).
	if req.Password == "" || !s.auth.CheckPassword(req.Password) {
		s.audit(r, actorName(p), "tokens.create", req.Name, "reauth_failed", nil)
		httpx.WriteError(w, http.StatusUnauthorized, "reauth_failed", "password re-confirmation failed")
		return
	}
	if req.PinMAC != "" {
		if _, err := net.ParseMAC(req.PinMAC); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad_pin_mac", "pinMac is not a MAC address")
			return
		}
	}
	secret, tok, err := s.auth.CreateToken(req.Name, req.Scopes, req.PinMAC, req.PinHost)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "bad_token", err.Error())
		return
	}
	tok.Hash = ""
	s.audit(r, actorName(p), "tokens.create", tok.ID, "ok", map[string]any{"name": tok.Name, "scopes": tok.Scopes, "prefix": tok.Prefix})
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"token": secret, "record": tok})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil || s.auth.Disabled() {
		httpx.WriteError(w, http.StatusConflict, "auth_disabled", "authentication is disabled")
		return
	}
	p := principalFrom(r)
	if !canManageTokens(p) {
		httpx.WriteError(w, http.StatusForbidden, "forbidden", "token management requires a web session")
		return
	}
	id := r.PathValue("id")
	tok, err := s.auth.RevokeToken(id)
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "token not found")
		return
	}
	s.audit(r, actorName(p), "tokens.revoke", tok.ID, "ok", map[string]any{"name": tok.Name, "prefix": tok.Prefix})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "record": tok})
}

// --- audit ------------------------------------------------------------------

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	if s.st == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "history_unavailable", "history store not configured")
		return
	}
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			httpx.WriteError(w, http.StatusBadRequest, "bad_limit", "limit must be 1..500")
			return
		}
		limit = n
	}
	entries, err := s.st.Audit(limit)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "history_error", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"entries": entries})
}
