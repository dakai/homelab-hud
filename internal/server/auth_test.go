package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"homelab-hud/internal/auth"
	"homelab-hud/internal/collect"
	"homelab-hud/internal/registry"
	"homelab-hud/internal/store"
)

const testPassword = "correct horse battery staple"

func authedServer(t *testing.T, mode string) (*Server, *auth.Manager) {
	t.Helper()
	dir := t.TempDir()
	site := testSite(t)
	site.DataDir = dir
	am := auth.New(filepath.Join(dir, "auth.json"), auth.Options{})
	switch mode {
	case "enabled":
		if err := am.SetPassword(testPassword); err != nil {
			t.Fatal(err)
		}
	case "disabled":
		if err := am.SetEnabled(false); err != nil {
			t.Fatal(err)
		}
	case "locked":
		// no file: locked
	default:
		t.Fatalf("mode %q", mode)
	}
	st, err := store.Open(filepath.Join(dir, "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	reg := registry.New(filepath.Join(dir, "registry.json"), registry.Options{})
	col := collect.New(collect.Options{Site: site, Runner: failRunner{}})
	srv := New(Options{
		Site:      site,
		StaticDir: "",
		Logger:    testLogger(),
		Collector: col,
		Store:     st,
		Auth:      am,
		Registry:  reg,
	})
	return srv, am
}

func req(t *testing.T, h http.Handler, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *strings.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	} else {
		rdr = strings.NewReader("")
	}
	r := httptest.NewRequest(method, target, rdr)
	r.Host = "127.0.0.1:4180"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func login(t *testing.T, h http.Handler) (cookie, csrf string) {
	t.Helper()
	rec := req(t, h, http.MethodPost, "/api/v1/auth/login", `{"password":"`+testPassword+`"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie {
			cookie = c.Value
		}
	}
	var me authMeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	if cookie == "" || me.CSRF == "" {
		t.Fatalf("login missing cookie/csrf: cookie=%q csrf=%q", cookie, me.CSRF)
	}
	return cookie, me.CSRF
}

func sessionHeaders(cookie, csrf string) map[string]string {
	return map[string]string{"Cookie": auth.SessionCookie + "=" + cookie, auth.CSRFHeader: csrf}
}

func TestLockedMode(t *testing.T) {
	srv, _ := authedServer(t, "locked")
	h := srv.Handler()
	if rec := req(t, h, "GET", "/api/v1/health", "", nil); rec.Code != 200 {
		t.Errorf("health while locked: %d", rec.Code)
	}
	rec := req(t, h, "GET", "/api/v1/overview", "", nil)
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), "auth_locked") {
		t.Errorf("overview while locked: %d %s", rec.Code, rec.Body.String())
	}
	rec = req(t, h, "GET", "/api/v1/auth/me", "", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"locked":true`) {
		t.Errorf("me while locked: %d %s", rec.Code, rec.Body.String())
	}
	rec = req(t, h, "POST", "/api/v1/auth/login", `{"password":"whatever123"}`, nil)
	if rec.Code != 503 {
		t.Errorf("login while locked: %d %s", rec.Code, rec.Body.String())
	}
}

func TestEnabledModeSessionAndTokens(t *testing.T) {
	srv, am := authedServer(t, "enabled")
	h := srv.Handler()

	if rec := req(t, h, "GET", "/api/v1/overview", "", nil); rec.Code != 401 {
		t.Fatalf("unauth overview: %d", rec.Code)
	}
	// Wrong password, then good login.
	if rec := req(t, h, "POST", "/api/v1/auth/login", `{"password":"nope-nope-nope"}`, nil); rec.Code != 401 {
		t.Fatalf("bad login: %d", rec.Code)
	}
	cookie, csrf := login(t, h)

	if rec := req(t, h, "GET", "/api/v1/overview", "", sessionHeaders(cookie, csrf)); rec.Code != 200 {
		t.Fatalf("session overview: %d %s", rec.Code, rec.Body.String())
	}
	// Registry write via session needs CSRF.
	body := `{"name":"NAS Box","host":"192.0.2.20","port":5000,"scheme":"https","enabled":true}`
	if rec := req(t, h, "POST", "/api/v1/registry", body, map[string]string{"Cookie": auth.SessionCookie + "=" + cookie}); rec.Code != 403 {
		t.Errorf("registry without CSRF: %d %s", rec.Code, rec.Body.String())
	}
	if rec := req(t, h, "POST", "/api/v1/registry", body, sessionHeaders(cookie, csrf)); rec.Code != 200 {
		t.Fatalf("registry with CSRF: %d %s", rec.Code, rec.Body.String())
	}
	if rec := req(t, h, "GET", "/api/v1/registry", "", sessionHeaders(cookie, csrf)); rec.Code != 200 || !strings.Contains(rec.Body.String(), "nas-box") {
		t.Fatalf("registry list: %d %s", rec.Code, rec.Body.String())
	}

	// Token creation requires re-auth.
	bad := `{"name":"laptop","scopes":["read"],"password":"wrong-password"}`
	if rec := req(t, h, "POST", "/api/v1/tokens", bad, sessionHeaders(cookie, csrf)); rec.Code != 401 {
		t.Fatalf("token create bad reauth: %d %s", rec.Code, rec.Body.String())
	}
	good := `{"name":"laptop","scopes":["read","mcp"],"password":"` + testPassword + `"}`
	rec := req(t, h, "POST", "/api/v1/tokens", good, sessionHeaders(cookie, csrf))
	if rec.Code != 201 {
		t.Fatalf("token create: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Token  string `json:"token"`
		Record struct {
			ID string `json:"id"`
		} `json:"record"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(created.Token, "hlh_") {
		t.Fatalf("token = %q", created.Token)
	}
	bearer := map[string]string{"Authorization": "Bearer " + created.Token}
	if rec := req(t, h, "GET", "/api/v1/overview", "", bearer); rec.Code != 200 {
		t.Errorf("bearer overview: %d", rec.Code)
	}
	// Read token cannot write registry nor read audit.
	if rec := req(t, h, "POST", "/api/v1/registry", body, bearer); rec.Code != 403 {
		t.Errorf("read token registry write: %d", rec.Code)
	}
	if rec := req(t, h, "GET", "/api/v1/audit", "", bearer); rec.Code != 403 {
		t.Errorf("read token audit: %d", rec.Code)
	}
	// Session can read audit and see the login/registry/token events.
	rec = req(t, h, "GET", "/api/v1/audit?limit=50", "", sessionHeaders(cookie, csrf))
	if rec.Code != 200 {
		t.Fatalf("audit: %d %s", rec.Code, rec.Body.String())
	}
	for _, want := range []string{"auth.login", "registry.upsert", "tokens.create"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("audit missing %s: %s", want, rec.Body.String())
		}
	}
	// Revoke via session (CSRF), then the token dies.
	rec = req(t, h, "DELETE", "/api/v1/tokens/"+created.Record.ID, "", sessionHeaders(cookie, csrf))
	if rec.Code != 200 {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body.String())
	}
	if rec := req(t, h, "GET", "/api/v1/overview", "", bearer); rec.Code != 401 {
		t.Errorf("revoked token overview: %d", rec.Code)
	}
	_ = am
}

func TestLoginRateLimit(t *testing.T) {
	srv, _ := authedServer(t, "enabled")
	h := srv.Handler()
	for i := range 5 {
		if rec := req(t, h, "POST", "/api/v1/auth/login", `{"password":"bad-password-`+string(rune('a'+i))+`"}`, nil); rec.Code != 401 {
			t.Fatalf("attempt %d: %d", i, rec.Code)
		}
	}
	rec := req(t, h, "POST", "/api/v1/auth/login", `{"password":"`+testPassword+`"}`, nil)
	if rec.Code != 429 {
		t.Errorf("6th attempt (even correct): %d %s", rec.Code, rec.Body.String())
	}
}

func TestDisabledModeMCPClosed(t *testing.T) {
	srv, _ := authedServer(t, "disabled")
	h := srv.Handler()
	if rec := req(t, h, "GET", "/api/v1/overview", "", nil); rec.Code != 200 {
		t.Fatalf("disabled overview: %d", rec.Code)
	}
	rec := req(t, h, "POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "mcp_disabled") {
		t.Errorf("disabled mcp: %d %s", rec.Code, rec.Body.String())
	}
	if rec := req(t, h, "GET", "/api/v1/tokens", "", nil); rec.Code != 409 {
		t.Errorf("disabled tokens: %d %s", rec.Code, rec.Body.String())
	}
}

func TestMCPTools(t *testing.T) {
	srv, am := authedServer(t, "enabled")
	h := srv.Handler()
	secret, _, err := am.CreateToken("agent", []string{"read"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	bearer := map[string]string{"Authorization": "Bearer " + secret, "Content-Type": "application/json"}

	if rec := req(t, h, "POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil); rec.Code != 401 {
		t.Fatalf("unauth mcp: %d", rec.Code)
	}
	rec := req(t, h, "POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`, bearer)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"protocolVersion":"2025-03-26"`) {
		t.Fatalf("initialize: %d %s", rec.Code, rec.Body.String())
	}
	rec = req(t, h, "POST", "/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, bearer)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "get_clients") || !strings.Contains(rec.Body.String(), "get_registry") {
		t.Fatalf("tools/list: %d %s", rec.Code, rec.Body.String())
	}
	rec = req(t, h, "POST", "/mcp", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_health","arguments":{}}}`, bearer)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status"`) {
		t.Fatalf("tools/call get_health: %d %s", rec.Code, rec.Body.String())
	}
	rec = req(t, h, "POST", "/mcp", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"nope","arguments":{}}}`, bearer)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "-32602") {
		t.Fatalf("unknown tool: %d %s", rec.Code, rec.Body.String())
	}
	// Notification: accepted, no body result.
	rec = req(t, h, "POST", "/mcp", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, bearer)
	if rec.Code != 202 {
		t.Errorf("notification: %d", rec.Code)
	}
	// llms.txt is public and generic.
	rec = req(t, h, "GET", "/llms.txt", "", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "/mcp") {
		t.Errorf("llms.txt: %d", rec.Code)
	}
}

func TestRegistryWriteScopeToken(t *testing.T) {
	srv, am := authedServer(t, "enabled")
	h := srv.Handler()
	secret, _, err := am.CreateToken("registry-bot", []string{"registry:write"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	bearer := map[string]string{"Authorization": "Bearer " + secret}
	body := `{"name":"Printer","host":"printer.example","enabled":true}`
	if rec := req(t, h, "POST", "/api/v1/registry", body, bearer); rec.Code != 200 {
		t.Fatalf("registry token write: %d %s", rec.Code, rec.Body.String())
	}
	// But it cannot read the overview (no read scope).
	if rec := req(t, h, "GET", "/api/v1/overview", "", bearer); rec.Code != 403 {
		t.Errorf("write-only token overview: %d", rec.Code)
	}
}
