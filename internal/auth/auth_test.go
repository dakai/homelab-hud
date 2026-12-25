package auth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testManager(t *testing.T) (*Manager, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "auth.json")
	return New(path, Options{}), path
}

func TestMissingFileIsLocked(t *testing.T) {
	m, _ := testManager(t)
	if !m.Locked() || !m.Enabled() || m.Disabled() {
		t.Fatalf("locked=%v enabled=%v disabled=%v", m.Locked(), m.Enabled(), m.Disabled())
	}
	if m.CheckPassword("whatever-pass") {
		t.Fatal("locked manager must not accept any password")
	}
}

func TestCorruptFileIsLocked(t *testing.T) {
	_, path := testManager(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := New(path, Options{})
	if !m.Locked() || m.CorruptErr() == nil {
		t.Fatalf("locked=%v err=%v", m.Locked(), m.CorruptErr())
	}
	// CLI can recover a corrupt file by setting a password.
	if err := m.SetPassword("correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if m.Locked() || !m.CheckPassword("correct horse battery") || m.CheckPassword("wrong password") {
		t.Fatal("recovered manager misbehaves")
	}
}

func TestPasswordRoundTripAndMode(t *testing.T) {
	m, path := testManager(t)
	if err := m.SetPassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	if err := m.SetPassword("correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("auth.json mode = %o, want 600", info.Mode().Perm())
	}
	m2 := New(path, Options{})
	if !m2.CheckPassword("correct horse battery staple") {
		t.Fatal("password does not verify after reload")
	}
	if m2.CheckPassword("correct horse battery staplE") {
		t.Fatal("wrong password verified")
	}
	if VerifyPassword("garbage", "x") {
		t.Fatal("garbage hash verified")
	}
}

func TestExplicitDisable(t *testing.T) {
	m, path := testManager(t)
	if err := m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	m2 := New(path, Options{})
	if !m2.Disabled() || m2.Locked() || m2.Enabled() {
		t.Fatalf("disabled=%v locked=%v enabled=%v", m2.Disabled(), m2.Locked(), m2.Enabled())
	}
}

func TestSessionsExpiry(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m, _ := testManager(t)
	m.now = func() time.Time { return now }
	id, csrf, err := m.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	p := m.SessionPrincipal(id)
	if p == nil || p.CSRF != csrf || p.Kind != "session" {
		t.Fatalf("principal = %+v", p)
	}
	if !p.HasScope("read") || !p.HasScope("tokens:write") {
		t.Fatal("session should carry full browser scopes")
	}
	// Idle expiry after 13h without use.
	now = now.Add(13 * time.Hour)
	if m.SessionPrincipal(id) != nil {
		t.Fatal("idle-expired session still valid")
	}
	// Absolute expiry: keep touching, but 8 days from creation is dead.
	id2, _, err := m.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	for range 16 {
		now = now.Add(12 * time.Hour)
		_ = m.SessionPrincipal(id2)
	}
	now = now.Add(24 * time.Hour)
	if m.SessionPrincipal(id2) != nil {
		t.Fatal("absolute-expired session still valid")
	}
	m.DestroySession(id2)
}

func TestLoginLimiter(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m, _ := testManager(t)
	m.now = func() time.Time { return now }
	for range 5 {
		m.RecordLoginFailure("203.0.113.9")
	}
	if m.LoginAllowed("203.0.113.9") {
		t.Fatal("limiter should block after 5 failures")
	}
	if !m.LoginAllowed("203.0.113.10") {
		t.Fatal("limiter leaked across IPs")
	}
	now = now.Add(61 * time.Second)
	if !m.LoginAllowed("203.0.113.9") {
		t.Fatal("failures should age out after a minute")
	}
	m.RecordLoginFailure("203.0.113.9")
	m.RecordLoginSuccess("203.0.113.9")
	if !m.LoginAllowed("203.0.113.9") {
		t.Fatal("success should clear failures")
	}
}

func TestTokens(t *testing.T) {
	m, path := testManager(t)
	if err := m.SetPassword("correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
	secret, tok, err := m.CreateToken("laptop", []string{"read", "mcp"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, "hlh_") || len(secret) < 30 {
		t.Fatalf("secret = %q", secret)
	}
	if tok.Hash == "" || strings.Contains(tok.Hash, secret[4:10]) {
		t.Fatal("hash must not contain the secret")
	}
	p := m.TokenPrincipal(secret)
	if p == nil || p.Name != "laptop" || !p.HasScope("read") || !p.HasScope("mcp") || p.HasScope("registry:write") {
		t.Fatalf("principal = %+v", p)
	}
	if m.TokenPrincipal(secret+"x") != nil {
		t.Fatal("mutated token authenticated")
	}
	if m.TokenPrincipal("not-a-token") != nil {
		t.Fatal("garbage token authenticated")
	}
	// Reload: hash persists, secret still works, list hides hashes.
	m2 := New(path, Options{})
	if m2.TokenPrincipal(secret) == nil {
		t.Fatal("token lost after reload")
	}
	list := m2.ListTokens()
	if len(list) != 1 || list[0].Hash != "" || list[0].Prefix == "" {
		t.Fatalf("list = %+v", list)
	}
	if _, err := m2.RevokeToken(tok.ID); err != nil {
		t.Fatal(err)
	}
	if m2.TokenPrincipal(secret) != nil {
		t.Fatal("revoked token still works")
	}
	if _, _, err := m2.CreateToken("bad", []string{"root"}, "", ""); err == nil {
		t.Fatal("unknown scope accepted")
	}
	if _, _, err := m2.CreateToken("", []string{"read"}, "", ""); err == nil {
		t.Fatal("empty name accepted")
	}
	if _, _, err := m2.CreateToken("noscope", nil, "", ""); err == nil {
		t.Fatal("empty scopes accepted")
	}
}

func TestExternalChangePickedUp(t *testing.T) {
	m1, path := testManager(t)
	if err := m1.SetPassword("first password one"); err != nil {
		t.Fatal(err)
	}
	// A second manager (the CLI) changes the file under the first's feet.
	m2 := New(path, Options{})
	secret, _, err := m2.CreateToken("cli-token", []string{"read"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if m1.TokenPrincipal(secret) == nil {
		t.Fatal("running manager did not pick up CLI-created token")
	}
	if err := m2.SetPassword("second password two"); err != nil {
		t.Fatal(err)
	}
	if !m1.CheckPassword("second password two") || m1.CheckPassword("first password one") {
		t.Fatal("running manager did not pick up CLI password change")
	}
	// And the reverse: m1's own save must not clobber m2's token.
	if _, _, err := m1.CreateToken("web-token", []string{"read"}, "", ""); err != nil {
		t.Fatal(err)
	}
	m3 := New(path, Options{})
	names := []string{}
	for _, tok := range m3.ListTokens() {
		names = append(names, tok.Name)
	}
	if len(names) != 2 {
		t.Fatalf("tokens after both writes = %v", names)
	}
}

func TestAdminScopeImpliesAll(t *testing.T) {
	p := &Principal{Kind: "token", Scopes: []string{"admin"}}
	for _, s := range KnownScopes {
		if !p.HasScope(s) {
			t.Errorf("admin missing %s", s)
		}
	}
	d := &Principal{Kind: "disabled"}
	if !d.HasScope("anything") {
		t.Fatal("disabled principal should pass scope checks")
	}
}
