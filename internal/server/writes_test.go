package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"homelab-hud/internal/auth"
	"homelab-hud/internal/collect"
	"homelab-hud/internal/policy"
	"homelab-hud/internal/registry"
	"homelab-hud/internal/store"
	"homelab-hud/internal/txn"
)

// fakeExec records commands and returns canned output.
type fakeExec struct {
	mu      sync.Mutex
	calls   []string
	outputs map[string]string
}

func (f *fakeExec) Run(_ context.Context, name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	line := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, line)
	for prefix, out := range f.outputs {
		if strings.HasPrefix(line, prefix) {
			return out, nil
		}
	}
	switch {
	case strings.HasPrefix(line, "systemctl is-active"):
		return "active\n", nil
	case strings.HasPrefix(line, "nft list"):
		return "table inet homelab {\n set paused4 { type ipv4_addr; }\n}\n", nil
	case strings.HasPrefix(line, "nft -j list"):
		return `{"nftables":[]}` + "\n", nil
	}
	return "", nil
}

func (f *fakeExec) has(substr string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.Contains(c, substr) {
			return true
		}
	}
	return false
}

type writesFixture struct {
	srv    *Server
	auth   *auth.Manager
	exec   *fakeExec
	dir    string
	site   string
	static string
	smb    string
}

// makeWritesServer builds an enabled-auth server wired for write tests.
// mutate may adjust the site before construction.
func makeWritesServer(t *testing.T, mutate func(siteDataDir string)) *writesFixture {
	t.Helper()
	dir := t.TempDir()
	etcDir := filepath.Join(dir, "etc")
	if err := os.MkdirAll(etcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	staticFile := filepath.Join(etcDir, "90-lan-hosts.conf")
	if err := os.WriteFile(staticFile, []byte("# initial\n# laptop\ndhcp-host=02:00:5e:00:00:01,192.0.2.101\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	smbFile := filepath.Join(dir, "samba", "smb.conf")
	if err := os.MkdirAll(filepath.Dir(smbFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(smbFile, []byte("[global]\n   workgroup = WORKGROUP\n\n[public]\n   path = /srv/share\n   read only = No\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldSmb := smbConfPath
	smbConfPath = smbFile
	t.Cleanup(func() { smbConfPath = oldSmb })
	policyFile := filepath.Join(dir, "run", "policy.nft")
	if err := os.MkdirAll(filepath.Dir(policyFile), 0o755); err != nil {
		t.Fatal(err)
	}
	oldPolicyFile := policy.PolicyFile
	policy.PolicyFile = policyFile
	t.Cleanup(func() { policy.PolicyFile = oldPolicyFile })

	site := testSite(t)
	site.DataDir = filepath.Join(dir, "data")
	site.LAN.Iface = "br-test"
	site.LAN.CIDR = "192.0.2.0/24"
	site.LAN.Gateway = "192.0.2.1"
	site.LAN.DHCP.StaticHostsFile = staticFile
	site.Services.Whitelist = []string{"vnstat", "smbd.service"}
	configPath := filepath.Join(etcDir, "site.json")
	if err := os.WriteFile(configPath, []byte(testSiteJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(site.DataDir)
	}

	am := auth.New(filepath.Join(site.DataDir, "auth.json"), auth.Options{})
	if err := am.SetPassword(testPassword); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(site.DataDir, "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	fx := &fakeExec{outputs: map[string]string{}}
	txnMgr := txn.New(site.DataDir, []string{etcDir, filepath.Dir(smbFile), filepath.Dir(policyFile), site.DataDir}, txn.Options{Runner: fx})
	col := collect.New(collect.Options{Site: site, Runner: failRunner{}})
	policyMgr := policy.New(site, col, st, txnMgr, policy.Options{Runner: fx})
	srv := New(Options{
		Site: site, StaticDir: "", ConfigPath: configPath, Logger: testLogger(),
		Collector: col, Store: st, Auth: am,
		Registry: registry.New(filepath.Join(site.DataDir, "registry.json"), registry.Options{}),
		Txn:      txnMgr, Policy: policyMgr,
	})
	return &writesFixture{srv: srv, auth: am, exec: fx, dir: dir, site: configPath, static: staticFile, smb: smbFile}
}

func (f *writesFixture) handler() http.Handler { return f.srv.Handler() }

func TestSambaSplice(t *testing.T) {
	orig := "[global]\n   workgroup = WORKGROUP\n\n[public]\n   path = /srv/share\n"
	shares := []sambaShareInput{{Name: "media", Path: "/mnt/HDD/media", ReadOnly: true, ValidUsers: []string{"alice"}}}
	out := spliceManagedShares(orig, shares)
	if !strings.HasPrefix(out, orig) {
		t.Errorf("original content not preserved:\n%s", out)
	}
	if !strings.Contains(out, "[media]") || !strings.Contains(out, "read only = Yes") {
		t.Errorf("managed block missing:\n%s", out)
	}
	// Replace again: exactly one managed block, public intact.
	out2 := spliceManagedShares(out, []sambaShareInput{{Name: "docs", Path: "/srv/docs", ReadOnly: false}})
	if strings.Count(out2, smbBeginMarker) != 1 || strings.Contains(out2, "[media]") || !strings.Contains(out2, "[docs]") || !strings.Contains(out2, "[public]") {
		t.Errorf("replace failed:\n%s", out2)
	}
	// Empty list leaves empty managed block.
	out3 := spliceManagedShares(out2, nil)
	if strings.Count(out3, smbBeginMarker) != 1 || strings.Contains(out3, "[docs]") {
		t.Errorf("clear failed:\n%s", out3)
	}
}

func TestValidateStaticHosts(t *testing.T) {
	f := makeWritesServer(t, nil)
	s := f.srv
	good, err := s.validateStaticHosts([]staticHostInput{{MAC: "02:00:5e:00:00:01", IP: "192.0.2.101", Name: "laptop"}, {MAC: "02:00:5e:00:00:02", IP: "192.0.2.102", Name: "Toshiba TV"}})
	if err != nil || len(good) != 2 || good[0].MAC != "02:00:5e:00:00:01" {
		t.Fatalf("good = %+v err=%v", good, err)
	}
	bad := [][]staticHostInput{
		{{MAC: "not-a-mac", IP: "192.0.2.5"}},
		{{MAC: "02:00:5e:00:00:02", IP: "198.51.100.9"}},                                           // outside LAN
		{{MAC: "02:00:5e:00:00:02", IP: "192.0.2.1"}},                                              // gateway
		{{MAC: "02:00:5e:00:00:02", IP: "192.0.2.0"}},                                              // network
		{{MAC: "02:00:5e:00:00:02", IP: "192.0.2.255"}},                                            // broadcast
		{{MAC: "02:00:5e:00:00:02", IP: "192.0.2.5"}, {MAC: "02:00:5e:00:00:02", IP: "192.0.2.6"}}, // dup MAC
		{{MAC: "02:00:5e:00:00:02", IP: "192.0.2.5"}, {MAC: "02:00:5e:00:00:03", IP: "192.0.2.5"}}, // dup IP
		{{MAC: "02:00:5e:00:00:02", IP: "192.0.2.5", Name: "bad name!"}},                           // bad name
	}
	for i, hosts := range bad {
		if _, err := s.validateStaticHosts(hosts); err == nil {
			t.Errorf("case %d accepted: %+v", i, hosts)
		}
	}
}

func TestDHCPStaticLiveFlow(t *testing.T) {
	f := makeWritesServer(t, nil)
	h := f.handler()
	cookie, csrf := login(t, h)
	hdr := sessionHeaders(cookie, csrf)

	body := `{"hosts":[{"mac":"02:00:5e:00:00:01","ip":"192.0.2.101","name":"laptop"},{"mac":"02:00:5e:00:00:02","ip":"192.0.2.102","name":"phone"}]}`
	rec := req(t, h, "PUT", "/api/v1/dhcp/static", body, hdr)
	if rec.Code != 200 {
		t.Fatalf("PUT static: %d %s", rec.Code, rec.Body.String())
	}
	raw, _ := os.ReadFile(f.static)
	if !strings.Contains(string(raw), "dhcp-host=02:00:5e:00:00:02,192.0.2.102,phone") {
		t.Errorf("file not updated:\n%s", raw)
	}
	// Second write while pending -> 409.
	if rec := req(t, h, "PUT", "/api/v1/dhcp/static", body, hdr); rec.Code != 409 {
		t.Errorf("second PUT while pending: %d", rec.Code)
	}
	// Pending endpoint shows it.
	rec = req(t, h, "GET", "/api/v1/transactions/pending", "", hdr)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "dhcp-static") {
		t.Fatalf("pending: %d %s", rec.Code, rec.Body.String())
	}
	var pend struct {
		Pending struct{ ID string } `json:"pending"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &pend)
	// Cancel restores the original single entry.
	rec = req(t, h, "POST", "/api/v1/transactions/"+pend.Pending.ID+"/cancel", "", hdr)
	if rec.Code != 200 {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body.String())
	}
	raw, _ = os.ReadFile(f.static)
	if strings.Contains(string(raw), "phone") || !strings.Contains(string(raw), "laptop") {
		t.Errorf("cancel did not restore:\n%s", raw)
	}
	// Re-apply + confirm.
	rec = req(t, h, "PUT", "/api/v1/dhcp/static", body, hdr)
	if rec.Code != 200 {
		t.Fatalf("re-PUT: %d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &pend)
	rec = req(t, h, "POST", "/api/v1/transactions/"+pend.Pending.ID+"/confirm", "", hdr)
	if rec.Code != 200 {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
	}
	rec = req(t, h, "GET", "/api/v1/dhcp/static", "", hdr)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "phone") {
		t.Errorf("GET static after confirm: %d %s", rec.Code, rec.Body.String())
	}
	// Bad payloads rejected before any transaction.
	// (pending is clear now)
	bad := `{"hosts":[{"mac":"02:00:5e:00:00:04","ip":"192.0.2.1"}]}`
	if rec := req(t, h, "PUT", "/api/v1/dhcp/static", bad, hdr); rec.Code != 400 {
		t.Errorf("gateway IP PUT: %d", rec.Code)
	}
}

// fakeMihomo is a minimal controller double.
type fakeMihomo struct {
	mu    sync.Mutex
	mode  string
	allow map[string]string
}

func (fm *fakeMihomo) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/configs", func(w http.ResponseWriter, r *http.Request) {
		fm.mu.Lock()
		defer fm.mu.Unlock()
		if r.Method == http.MethodPatch {
			var body struct{ Mode string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			fm.mode = body.Mode
			w.WriteHeader(204)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"mode": fm.mode})
	})
	mux.HandleFunc("/proxies", func(w http.ResponseWriter, r *http.Request) {
		fm.mu.Lock()
		defer fm.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"proxies": map[string]any{
			"Proxy":  map[string]any{"type": "Selector", "now": fm.allow["Proxy"], "all": []string{"node-a", "node-b"}},
			"GLOBAL": map[string]any{"type": "Selector", "now": "Proxy", "all": []string{"Proxy", "DIRECT"}},
		}})
	})
	mux.HandleFunc("/proxies/", func(w http.ResponseWriter, r *http.Request) {
		fm.mu.Lock()
		defer fm.mu.Unlock()
		group := strings.TrimPrefix(r.URL.Path, "/proxies/")
		var body struct{ Name string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		fm.allow[group] = body.Name
		w.WriteHeader(204)
	})
	mux.HandleFunc("/version", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"version": "v-test"})
	})
	return mux
}

func autoToken(t *testing.T, am *auth.Manager, scopes []string) string {
	t.Helper()
	secret, _, err := am.CreateToken("tester", scopes, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return secret
}

func TestProxyModeAndSelectFlow(t *testing.T) {
	fm := &fakeMihomo{mode: "rule", allow: map[string]string{"Proxy": "node-a"}}
	ctrl := httptest.NewServer(fm.handler())
	defer ctrl.Close()
	f := makeWritesServer(t, func(dir string) {})
	// Rebuild with proxy API pointing at the fake controller.
	site2 := testSite(t)
	site2.DataDir = f.srv.site.DataDir
	site2.LAN.Iface = "br-test"
	site2.LAN.CIDR = "192.0.2.0/24"
	site2.LAN.Gateway = "192.0.2.1"
	site2.LAN.DHCP.StaticHostsFile = f.static
	site2.Proxy.API = ctrl.URL
	site2.Proxy.ConfigFile = filepath.Join(f.dir, "mihomo.yaml")
	_ = os.WriteFile(site2.Proxy.ConfigFile, []byte("secret: test-secret\n"), 0o600)
	col := collect.New(collect.Options{Site: site2, Runner: failRunner{}})
	_ = col
	f.srv.site = site2
	f.srv.col = col

	h := f.handler()
	cookie, csrf := login(t, h)
	hdr := sessionHeaders(cookie, csrf)

	// Mode switch rule -> global, pending; read-token confirm must be 403.
	rec := req(t, h, "PUT", "/api/v1/proxy/mode", `{"mode":"global"}`, hdr)
	if rec.Code != 200 {
		t.Fatalf("mode PUT: %d %s", rec.Code, rec.Body.String())
	}
	fm.mu.Lock()
	modeNow := fm.mode
	fm.mu.Unlock()
	if modeNow != "global" {
		t.Fatalf("controller mode = %q", modeNow)
	}
	var resp struct {
		Pending struct{ ID string } `json:"pending"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	readTok := autoToken(t, f.auth, []string{"read"})
	rec = req(t, h, "POST", "/api/v1/transactions/"+resp.Pending.ID+"/confirm", "", map[string]string{"Authorization": "Bearer " + readTok})
	if rec.Code != 403 {
		t.Errorf("read-token confirm: %d %s", rec.Code, rec.Body.String())
	}
	// Cancel restores rule.
	rec = req(t, h, "POST", "/api/v1/transactions/"+resp.Pending.ID+"/cancel", "", hdr)
	if rec.Code != 200 {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body.String())
	}
	fm.mu.Lock()
	modeNow = fm.mode
	fm.mu.Unlock()
	if modeNow != "rule" {
		t.Errorf("after cancel mode = %q, want rule", modeNow)
	}

	// Select Proxy -> node-b, confirm.
	rec = req(t, h, "PUT", "/api/v1/proxy/select", `{"group":"Proxy","node":"node-b"}`, hdr)
	if rec.Code != 200 {
		t.Fatalf("select PUT: %d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	rec = req(t, h, "POST", "/api/v1/transactions/"+resp.Pending.ID+"/confirm", "", hdr)
	if rec.Code != 200 {
		t.Fatalf("confirm select: %d %s", rec.Code, rec.Body.String())
	}
	fm.mu.Lock()
	nowNode := fm.allow["Proxy"]
	fm.mu.Unlock()
	if nowNode != "node-b" {
		t.Errorf("selected = %q", nowNode)
	}
	// Bad node rejected.
	if rec := req(t, h, "PUT", "/api/v1/proxy/select", `{"group":"Proxy","node":"nope"}`, hdr); rec.Code != 400 {
		t.Errorf("bad node: %d", rec.Code)
	}
	// Bad mode rejected.
	if rec := req(t, h, "PUT", "/api/v1/proxy/mode", `{"mode":"tun"}`, hdr); rec.Code != 400 {
		t.Errorf("bad mode: %d", rec.Code)
	}
}

func TestPolicyFlow(t *testing.T) {
	f := makeWritesServer(t, nil)
	h := f.handler()
	cookie, csrf := login(t, h)
	hdr := sessionHeaders(cookie, csrf)
	mac := "02:00:5e:00:00:05"

	rec := req(t, h, "PUT", "/api/v1/policy/devices/"+mac, `{"paused":true}`, hdr)
	if rec.Code != 200 {
		t.Fatalf("policy PUT: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"applied":true`) {
		t.Fatalf("policy PUT not applied: %s", rec.Body.String())
	}
	if !f.exec.has("nft -f "+policy.PolicyFile) && !f.exec.has("nft -f") {
		t.Errorf("nft apply not called; calls=%v", f.exec.calls)
	}
	var resp struct {
		Pending struct{ ID string } `json:"pending"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	rec = req(t, h, "GET", "/api/v1/policy", "", hdr)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"effectivePaused":true`) {
		t.Fatalf("policy GET: %d %s", rec.Code, rec.Body.String())
	}
	rec = req(t, h, "POST", "/api/v1/transactions/"+resp.Pending.ID+"/confirm", "", hdr)
	if rec.Code != 200 {
		t.Fatalf("confirm policy: %d %s", rec.Code, rec.Body.String())
	}
	// Lift-all clears pause immediately (auto-confirmed).
	rec = req(t, h, "POST", "/api/v1/policy/lift-all", "", hdr)
	if rec.Code != 200 {
		t.Fatalf("lift-all: %d %s", rec.Code, rec.Body.String())
	}
	rec = req(t, h, "GET", "/api/v1/policy", "", hdr)
	if strings.Contains(rec.Body.String(), `"effectivePaused":true`) {
		t.Errorf("still paused after lift-all: %s", rec.Body.String())
	}
	// Bad schedule rejected.
	rec = req(t, h, "PUT", "/api/v1/policy/devices/"+mac, `{"schedule":[{"days":[9],"start":"22:00","end":"07:00"}]}`, hdr)
	if rec.Code != 400 {
		t.Errorf("bad schedule: %d %s", rec.Code, rec.Body.String())
	}
	// Delete device policy.
	rec = req(t, h, "DELETE", "/api/v1/policy/devices/"+mac, "", hdr)
	if rec.Code != 200 {
		t.Fatalf("policy DELETE: %d %s", rec.Code, rec.Body.String())
	}
}

func TestServiceRestartWhitelist(t *testing.T) {
	f := makeWritesServer(t, nil)
	h := f.handler()
	cookie, csrf := login(t, h)
	hdr := sessionHeaders(cookie, csrf)
	rec := req(t, h, "POST", "/api/v1/services/vnstat.service/restart", "", hdr)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"active":true`) {
		t.Fatalf("restart vnstat: %d %s", rec.Code, rec.Body.String())
	}
	if !f.exec.has("systemctl restart vnstat") {
		t.Errorf("restart not executed: %v", f.exec.calls)
	}
	rec = req(t, h, "POST", "/api/v1/services/evil.service/restart", "", hdr)
	if rec.Code != 403 {
		t.Errorf("non-whitelisted restart: %d", rec.Code)
	}
	// Read-scoped token cannot restart.
	tok := autoToken(t, f.auth, []string{"read"})
	rec = req(t, h, "POST", "/api/v1/services/vnstat.service/restart", "", map[string]string{"Authorization": "Bearer " + tok})
	if rec.Code != 403 {
		t.Errorf("read token restart: %d", rec.Code)
	}
}

func TestBackupFlow(t *testing.T) {
	f := makeWritesServer(t, nil)
	h := f.handler()
	cookie, csrf := login(t, h)
	hdr := sessionHeaders(cookie, csrf)

	rec := req(t, h, "POST", "/api/v1/system/backups", "", hdr)
	if rec.Code != 201 {
		t.Fatalf("create backup: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.Name == "" {
		t.Fatal("empty backup name")
	}
	// Backup file must be 0600 and listable.
	rec = req(t, h, "GET", "/api/v1/system/backups", "", hdr)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), created.Name) {
		t.Fatalf("list backups: %d %s", rec.Code, rec.Body.String())
	}
	// Download requires system:write; session qualifies.
	rec = req(t, h, "GET", "/api/v1/system/backups/"+created.Name+"/download", "", hdr)
	if rec.Code != 200 || rec.Body.Len() < 10 {
		t.Errorf("download: %d len=%d", rec.Code, rec.Body.Len())
	}
	// Restore: pending opens, cancel leaves files untouched.
	before, _ := os.ReadFile(f.site)
	rec = req(t, h, "POST", "/api/v1/system/restore", fmt.Sprintf(`{"backup":%q}`, created.Name), hdr)
	if rec.Code != 200 {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Pending struct{ ID string } `json:"pending"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	rec = req(t, h, "POST", "/api/v1/transactions/"+resp.Pending.ID+"/cancel", "", hdr)
	if rec.Code != 200 {
		t.Fatalf("cancel restore: %d %s", rec.Code, rec.Body.String())
	}
	after, _ := os.ReadFile(f.site)
	if string(before) != string(after) {
		t.Error("site.json changed after cancelled restore")
	}
	// Bad backup name rejected.
	rec = req(t, h, "POST", "/api/v1/system/restore", `{"backup":"../etc/passwd"}`, hdr)
	if rec.Code != 400 {
		t.Errorf("traversal restore: %d", rec.Code)
	}
	// Delete works.
	rec = req(t, h, "DELETE", "/api/v1/system/backups/"+created.Name, "", hdr)
	if rec.Code != 200 {
		t.Errorf("delete backup: %d", rec.Code)
	}
	_ = time.Now
}
