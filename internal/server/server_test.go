package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab-hud/internal/config"
)

const testSiteJSON = `{
  "hostName": "gateway-test",
  "timezone": "Asia/Hong_Kong",
  "allowedHosts": ["gateway.test", "192.0.2.1"],
  "lan": {"iface": "br-lan", "cidr": "192.0.2.0/24", "gateway": "192.0.2.1", "dhcp": {}},
  "wan": {"iface": "eth0"},
  "ports": [{"iface": "eth0", "label": "WAN", "role": "wan"}],
  "storage": [{"mount": "/", "label": "root"}]
}`

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func testSite(t *testing.T) *config.Site {
	t.Helper()
	s, err := config.Parse([]byte(testSiteJSON))
	if err != nil {
		t.Fatalf("parse site: %v", err)
	}
	return s
}

func testServer(t *testing.T, staticDir string, now func() time.Time) *Server {
	t.Helper()
	return New(Options{
		Site:      testSite(t),
		StaticDir: staticDir,
		Logger:    testLogger(),
		Now:       now,
	})
}

func doReq(h http.Handler, method, target, host string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	req.Host = host
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealth(t *testing.T) {
	fixed := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	srv := testServer(t, "", func() time.Time { return fixed })
	rec := doReq(srv.Handler(), http.MethodGet, "/api/v1/health", "127.0.0.1:4180")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var body healthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Status != "ok" {
		t.Errorf("status = %q", body.Status)
	}
	if body.Version == "" {
		t.Error("version is empty")
	}
	if body.UptimeSeconds != 0 {
		t.Errorf("uptime = %d, want 0 with fixed clock", body.UptimeSeconds)
	}
	if !strings.HasSuffix(body.Time, "+08:00") {
		t.Errorf("time = %q, want +08:00 offset", body.Time)
	}
}

func TestOverview(t *testing.T) {
	srv := testServer(t, "", nil)
	rec := doReq(srv.Handler(), http.MethodGet, "/api/v1/overview", "gateway.test:4180")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var body overviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Config.LAN.CIDR != "192.0.2.0/24" {
		t.Errorf("lan cidr = %q", body.Config.LAN.CIDR)
	}
	if body.Config.WAN.Iface != "eth0" {
		t.Errorf("wan iface = %q", body.Config.WAN.Iface)
	}
	if body.Version == "" {
		t.Error("version is empty")
	}
	if len(body.Modules) == 0 {
		t.Error("modules is empty")
	}
	if body.Host.Hostname == "" {
		t.Error("hostname is empty")
	}
	if body.Config.Timezone != "Asia/Hong_Kong" {
		t.Errorf("timezone = %q", body.Config.Timezone)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	srv := testServer(t, "", nil)
	rec := doReq(srv.Handler(), http.MethodPost, "/api/v1/health", "127.0.0.1:4180")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestUnknownAPI(t *testing.T) {
	srv := testServer(t, "", nil)
	for _, path := range []string{"/api/v1/nope", "/api", "/api/"} {
		rec := doReq(srv.Handler(), http.MethodGet, path, "127.0.0.1:4180")
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d", path, rec.Code)
			continue
		}
		if !strings.Contains(rec.Body.String(), `"code":"not_found"`) {
			t.Errorf("%s: body = %s", path, rec.Body.String())
		}
	}
}

func TestHostGuardRejectsForeignHost(t *testing.T) {
	srv := testServer(t, "", nil)
	rec := doReq(srv.Handler(), http.MethodGet, "/api/v1/health", "evil.example")
	if rec.Code != http.StatusMisdirectedRequest {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestStaticServing(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>shell</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "app.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := testServer(t, dir, nil)
	h := srv.Handler()

	rec := doReq(h, http.MethodGet, "/", "127.0.0.1:4180")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "shell") {
		t.Fatalf("/: code=%d body=%q", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("/ cache-control = %q", cc)
	}

	rec = doReq(h, http.MethodGet, "/clients", "127.0.0.1:4180")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "shell") {
		t.Fatalf("/clients fallback: code=%d body=%q", rec.Code, rec.Body.String())
	}

	rec = doReq(h, http.MethodGet, "/assets/app.js", "127.0.0.1:4180")
	if rec.Code != http.StatusOK || rec.Body.String() != "console.log(1)" {
		t.Fatalf("/assets/app.js: code=%d body=%q", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("asset cache-control = %q", cc)
	}

	rec = doReq(h, http.MethodGet, "/missing.js", "127.0.0.1:4180")
	if rec.Code != http.StatusNotFound {
		t.Errorf("/missing.js: code=%d", rec.Code)
	}

	rec = doReq(h, http.MethodGet, "/assets/../../etc/passwd", "127.0.0.1:4180")
	if strings.Contains(rec.Body.String(), "root:") {
		t.Fatalf("path traversal leaked file: %q", rec.Body.String())
	}
}

func TestStaticNotBuilt(t *testing.T) {
	srv := testServer(t, "", nil)
	rec := doReq(srv.Handler(), http.MethodGet, "/", "127.0.0.1:4180")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "not been built") {
		t.Errorf("body = %q", rec.Body.String())
	}
}
