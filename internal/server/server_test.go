package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab-hud/internal/collect"
	"homelab-hud/internal/config"
	"homelab-hud/internal/store"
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

type failRunner struct{}

func (failRunner) Run(context.Context, string, ...string) (string, error) {
	return "", errors.New("unavailable in test")
}

func testServer(t *testing.T, staticDir string, now func() time.Time) *Server {
	t.Helper()
	site := testSite(t)
	col := collect.New(collect.Options{Site: site, Runner: failRunner{}})
	return New(Options{
		Site:      site,
		StaticDir: staticDir,
		Logger:    testLogger(),
		Now:       now,
		Collector: col,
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
	if body.Live.WAN == nil || body.Live.Network == nil || body.Live.Clients == nil ||
		body.Live.Proxy == nil || body.Live.Storage == nil || body.Live.Services == nil || body.Live.Hardware == nil {
		t.Errorf("live sections missing: %+v", body.Live)
	}
	if body.Live.Clients != nil && body.Live.Clients.Total != 0 {
		t.Errorf("clients total = %d, want 0 with no fixtures", body.Live.Clients.Total)
	}
}

func TestAPIEndpoints(t *testing.T) {
	srv := testServer(t, "", nil)
	h := srv.Handler()
	paths := []string{
		"/api/v1/network",
		"/api/v1/clients",
		"/api/v1/proxy",
		"/api/v1/storage",
		"/api/v1/services",
		"/api/v1/hardware",
		"/api/v1/wan",
		"/api/v1/vnstat",
		"/api/v1/telemetry",
	}
	for _, p := range paths {
		rec := doReq(h, http.MethodGet, p, "127.0.0.1:4180")
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d body=%s", p, rec.Code, rec.Body.String())
			continue
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Errorf("%s: content-type = %q", p, ct)
		}
		var v any
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Errorf("%s: decode: %v", p, err)
		}
	}
}

func TestStream(t *testing.T) {
	srv := testServer(t, "", nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("stream request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("content-type = %q", ct)
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	seen := map[string]bool{}
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "event: ") {
			seen[strings.TrimPrefix(line, "event: ")] = true
		}
		if seen["hello"] && seen["telemetry"] {
			break
		}
	}
	if !seen["hello"] {
		t.Error("missing hello event")
	}
	if !seen["telemetry"] {
		t.Error("missing telemetry event")
	}
}

func TestHistoryUnavailable(t *testing.T) {
	srv := testServer(t, "", nil)
	h := srv.Handler()
	for _, p := range []string{"/api/v1/timeline", "/api/v1/history/interfaces", "/api/v1/history/host"} {
		rec := doReq(h, http.MethodGet, p, "127.0.0.1:4180")
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status = %d, want 503", p, rec.Code)
		}
	}
}

func TestHistoryEndpointsWithStore(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	now := time.Now()
	f := func(v float64) *float64 { return &v }
	if err := st.AddEvent(now, "wan", "warn", "WAN down", `{"up":false}`); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertIfaceSample(now, "eth0", f(100), f(10), 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertHostSample(store.HostSample{TS: now, CPUPercent: f(5), MemUsedPercent: f(20), Load1: f(0.1), TempMaxC: f(45), PowerW: f(3)}); err != nil {
		t.Fatal(err)
	}

	site := testSite(t)
	col := collect.New(collect.Options{Site: site, Runner: failRunner{}})
	srv := New(Options{Site: site, StaticDir: "", Logger: testLogger(), Collector: col, Store: st})
	h := srv.Handler()

	rec := doReq(h, http.MethodGet, "/api/v1/timeline?limit=10", "127.0.0.1:4180")
	if rec.Code != http.StatusOK {
		t.Fatalf("timeline: %d %s", rec.Code, rec.Body.String())
	}
	var tl struct {
		Events []store.Event `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tl); err != nil {
		t.Fatal(err)
	}
	if len(tl.Events) != 1 || tl.Events[0].Message != "WAN down" {
		t.Errorf("events = %+v", tl.Events)
	}

	rec = doReq(h, http.MethodGet, "/api/v1/history/interfaces?window=1h", "127.0.0.1:4180")
	if rec.Code != http.StatusOK {
		t.Fatalf("history/interfaces: %d %s", rec.Code, rec.Body.String())
	}
	var ih store.InterfaceHistory
	if err := json.Unmarshal(rec.Body.Bytes(), &ih); err != nil {
		t.Fatal(err)
	}
	if len(ih.Series) != 1 || ih.Series[0].Iface != "eth0" || len(ih.Series[0].Points) != 1 {
		t.Errorf("history = %+v", ih)
	}

	rec = doReq(h, http.MethodGet, "/api/v1/history/host?window=1h", "127.0.0.1:4180")
	if rec.Code != http.StatusOK {
		t.Fatalf("history/host: %d %s", rec.Code, rec.Body.String())
	}
	var hh store.HostHistory
	if err := json.Unmarshal(rec.Body.Bytes(), &hh); err != nil {
		t.Fatal(err)
	}
	if len(hh.Points) != 1 || hh.Points[0].CPUPercent == nil || *hh.Points[0].CPUPercent != 5 {
		t.Errorf("host history = %+v", hh)
	}

	for _, p := range []string{"/api/v1/history/interfaces?window=bogus", "/api/v1/history/host?window=bogus", "/api/v1/timeline?limit=0"} {
		rec := doReq(h, http.MethodGet, p, "127.0.0.1:4180")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", p, rec.Code)
		}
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
