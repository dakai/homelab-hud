// Package auth owns the root-only auth.json lock file, password hashing,
// in-memory browser sessions and scoped API tokens.
//
// Safety model: if auth.json is missing or corrupt, or enabled with no
// password set, the manager reports "locked" — the API stays closed until a
// local root CLI command sets a password or explicitly disables auth. There
// is no web path to disable auth or to set the first password.
package auth

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	// IdleTimeout is how long a session may sit unused (plan: 12h idle).
	IdleTimeout = 12 * time.Hour
	// AbsoluteTimeout caps a session's total lifetime (plan: 7d).
	AbsoluteTimeout = 7 * 24 * time.Hour
	// TokenPrefix is prepended to every API token.
	TokenPrefix = "hlh_"
	// SessionCookie is the browser session cookie name.
	SessionCookie = "hud_session"
	// CSRFHeader is required on cookie-authenticated mutating requests.
	CSRFHeader = "X-CSRF-Token"

	passwordMinLen = 8
	argonTime      = 3
	argonMemory    = 64 * 1024 // KiB
	argonThreads   = 4
	argonKeyLen    = 32
	argonSaltLen   = 16
)

// KnownScopes is the complete list of token scopes.
var KnownScopes = []string{
	"read",
	"mcp",
	"audit:read",
	"registry:write",
	"proxy:write",
	"policy:write",
	"dhcp:write",
	"samba:write",
	"system:write",
	"admin",
}

// ErrLocked is returned when auth is enabled but no usable password is set.
var ErrLocked = errors.New("auth locked: no password set (run homelab-agent -set-password as root)")

// File is the on-disk auth.json document.
type File struct {
	Enabled      bool    `json:"enabled"`
	PasswordHash string  `json:"passwordHash,omitempty"`
	Tokens       []Token `json:"tokens,omitempty"`
}

// Token is one scoped API token. Only the SHA-256 hash is stored; the raw
// token is shown exactly once at creation time.
type Token struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Prefix    string    `json:"prefix"`
	Hash      string    `json:"hash"`
	Scopes    []string  `json:"scopes"`
	PinMAC    string    `json:"pinMac,omitempty"`
	PinHost   string    `json:"pinHost,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	LastUsed  time.Time `json:"lastUsed,omitempty"`
	Revoked   bool      `json:"revoked,omitempty"`
}

// Principal is the authenticated caller behind a request.
type Principal struct {
	Kind    string // "session" | "token" | "disabled"
	Name    string
	ID      string
	Scopes  []string
	PinMAC  string
	PinHost string
	CSRF    string // session only
}

// HasScope reports whether the principal may perform scope. Admin implies all.
func (p *Principal) HasScope(scope string) bool {
	if p == nil {
		return false
	}
	if p.Kind == "disabled" {
		return true
	}
	for _, s := range p.Scopes {
		if s == scope || s == "admin" {
			return true
		}
	}
	return false
}

// session is an in-memory browser session (restart = logout).
type session struct {
	id        string
	createdAt time.Time
	lastSeen  time.Time
	csrf      string
}

// Manager guards one auth file plus live sessions and the login limiter.
type Manager struct {
	path    string
	now     func() time.Time
	mu      sync.Mutex
	file    File
	loaded  bool
	corrupt bool
	// corruptErr keeps the load error for /auth/me reporting.
	corruptErr error
	// modTime is the auth file's mtime at last load/save; a changed mtime
	// triggers a reload so CLI changes apply to a running agent.
	modTime time.Time

	sessions map[string]*session // keyed by sha256 hex of the session id

	failMu   sync.Mutex
	failures map[string][]time.Time // ip -> recent failed login times
}

// Options customises a Manager (used in tests).
type Options struct {
	Now func() time.Time
}

// New creates a Manager for path and loads the file if present. A missing
// file is not an error: it yields the locked state.
func New(path string, opts Options) *Manager {
	m := &Manager{
		path:     path,
		now:      opts.Now,
		sessions: make(map[string]*session),
		failures: make(map[string][]time.Time),
	}
	if m.now == nil {
		m.now = time.Now
	}
	m.reloadLocked()
	return m
}

func (m *Manager) reloadLocked() {
	m.modTime = time.Time{}
	if info, err := os.Stat(m.path); err == nil {
		m.modTime = info.ModTime()
	}
	raw, err := os.ReadFile(m.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			m.file = File{Enabled: true}
			m.loaded = true
			m.corrupt = false
			m.corruptErr = nil
			return
		}
		m.file = File{Enabled: true}
		m.corrupt = true
		m.corruptErr = err
		m.loaded = false
		return
	}
	var f File
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		m.file = File{Enabled: true}
		m.corrupt = true
		m.corruptErr = err
		m.loaded = false
		return
	}
	m.file = f
	m.loaded = true
	m.corrupt = false
	m.corruptErr = nil
}

// reloadIfChangedLocked re-reads the file so CLI changes made while the
// agent runs (password set, token created/revoked) take effect immediately.
// Mtime comparison is not reliable enough (rapid successive saves can share
// an mtime), and auth.json is tiny, so we simply reload. Sessions are kept.
func (m *Manager) reloadIfChangedLocked() {
	m.reloadLocked()
}

// Path returns the auth file path.
func (m *Manager) Path() string { return m.path }

// Enabled reports whether auth is turned on. Missing/corrupt files count as
// enabled (locked), never as disabled.
func (m *Manager) Enabled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadIfChangedLocked()
	return m.file.Enabled || m.corrupt || !m.loaded
}

// Disabled reports the explicit opt-out state (enabled:false on disk).
func (m *Manager) Disabled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadIfChangedLocked()
	return m.loaded && !m.file.Enabled
}

// Locked reports enabled-but-unusable auth (no password, or corrupt file).
func (m *Manager) Locked() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadIfChangedLocked()
	if m.corrupt || !m.loaded {
		return true
	}
	return m.file.Enabled && m.file.PasswordHash == ""
}

// CorruptErr returns the load error when the file could not be parsed.
func (m *Manager) CorruptErr() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.corruptErr
}

// Reload re-reads the file from disk (CLI changes while running).
func (m *Manager) Reload() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	if m.file.Enabled {
		// keep sessions; they are revalidated against expiry only
	}
}

// Save writes the current file atomically with mode 0600.
func (m *Manager) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(m.file, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(m.path), ".auth-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after rename
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, m.path); err != nil {
		return err
	}
	if info, err := os.Stat(m.path); err == nil {
		m.modTime = info.ModTime()
	}
	return os.Chmod(m.path, 0o600)
}

// --- password ---------------------------------------------------------------

// HashPassword returns an argon2id encoded hash for password.
func HashPassword(password string) (string, error) {
	if len(password) < passwordMinLen {
		return "", fmt.Errorf("password must be at least %d characters", passwordMinLen)
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	enc := base64.RawURLEncoding.EncodeToString
	return fmt.Sprintf("argon2id$v=1$t=%d,m=%d,p=%d$%s$%s",
		argonTime, argonMemory, argonThreads, enc(salt), enc(key)), nil
}

// VerifyPassword checks password against an encoded argon2id hash.
func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 5 || parts[0] != "argon2id" || parts[1] != "v=1" {
		return false
	}
	var t, mem uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[2], "t=%d,m=%d,p=%d", &t, &mem, &p); err != nil {
		return false
	}
	salt, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	want, err := base64.RawURLEncoding.DecodeString(parts[4])
	if err != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, t, mem, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// SetPassword replaces the password hash and enables auth. Caller must be a
// local root CLI, never the web layer.
func (m *Manager) SetPassword(password string) error {
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadIfChangedLocked()
	m.file.Enabled = true
	m.file.PasswordHash = hash
	m.corrupt = false
	m.corruptErr = nil
	m.loaded = true
	return m.saveLocked()
}

// SetEnabled enables or disables auth outright (CLI only).
func (m *Manager) SetEnabled(enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadIfChangedLocked()
	m.file.Enabled = enabled
	m.corrupt = false
	m.corruptErr = nil
	m.loaded = true
	return m.saveLocked()
}

// CheckPassword verifies a login attempt. It does not touch the limiter;
// callers record failures via RecordLoginFailure.
func (m *Manager) CheckPassword(password string) bool {
	m.mu.Lock()
	m.reloadIfChangedLocked()
	hash := m.file.PasswordHash
	enabled := m.file.Enabled || m.corrupt || !m.loaded
	m.mu.Unlock()
	if !enabled || hash == "" {
		return false
	}
	return VerifyPassword(hash, password)
}

// --- login limiter ----------------------------------------------------------

// LoginAllowed reports whether ip may attempt another login now: at most 5
// failures in the trailing minute.
func (m *Manager) LoginAllowed(ip string) bool {
	m.failMu.Lock()
	defer m.failMu.Unlock()
	return len(m.recentFailuresLocked(ip)) < 5
}

// RecordLoginFailure notes a failed attempt from ip.
func (m *Manager) RecordLoginFailure(ip string) {
	m.failMu.Lock()
	defer m.failMu.Unlock()
	recent := m.recentFailuresLocked(ip)
	m.failures[ip] = append(recent, m.now())
}

// RecordLoginSuccess clears ip's failure history.
func (m *Manager) RecordLoginSuccess(ip string) {
	m.failMu.Lock()
	defer m.failMu.Unlock()
	delete(m.failures, ip)
}

func (m *Manager) recentFailuresLocked(ip string) []time.Time {
	cutoff := m.now().Add(-time.Minute)
	var kept []time.Time
	for _, t := range m.failures[ip] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(m.failures, ip)
	} else {
		m.failures[ip] = kept
	}
	return kept
}

// --- sessions ---------------------------------------------------------------

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// CreateSession mints a new browser session and returns its id and CSRF token.
func (m *Manager) CreateSession() (id, csrf string, err error) {
	id, err = randomToken(32)
	if err != nil {
		return "", "", err
	}
	csrf, err = randomToken(32)
	if err != nil {
		return "", "", err
	}
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[hashOf(id)] = &session{id: hashOf(id), createdAt: now, lastSeen: now, csrf: csrf}
	return id, csrf, nil
}

// SessionPrincipal validates a session id, sliding the idle window forward.
// Expired sessions are dropped. It returns nil when invalid.
func (m *Manager) SessionPrincipal(id string) *Principal {
	if id == "" {
		return nil
	}
	key := hashOf(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[key]
	if !ok {
		return nil
	}
	now := m.now()
	if now.Sub(s.createdAt) > AbsoluteTimeout || now.Sub(s.lastSeen) > IdleTimeout {
		delete(m.sessions, key)
		return nil
	}
	s.lastSeen = now
	return &Principal{
		Kind:   "session",
		Name:   "web session",
		Scopes: []string{"read", "audit:read", "registry:write", "proxy:write", "policy:write", "dhcp:write", "samba:write", "system:write", "tokens:write"},
		CSRF:   s.csrf,
	}
}

// DestroySession ends a session.
func (m *Manager) DestroySession(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, hashOf(id))
}

// --- tokens -----------------------------------------------------------------

// ValidateScopes checks scopes against the known set and de-duplicates them.
func ValidateScopes(scopes []string) ([]string, error) {
	known := make(map[string]bool, len(KnownScopes))
	for _, s := range KnownScopes {
		known[s] = true
	}
	seen := make(map[string]bool)
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !known[s] {
			return nil, fmt.Errorf("unknown scope %q (known: %s)", s, strings.Join(KnownScopes, ", "))
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out, nil
}

// NormalizeScopes splits a comma-separated scope list and validates it.
func NormalizeScopes(csv string) ([]string, error) {
	if strings.TrimSpace(csv) == "" {
		return nil, errors.New("at least one scope is required")
	}
	return ValidateScopes(strings.Split(csv, ","))
}

// CreateToken mints a token, stores only its hash and returns the raw secret
// (shown once) plus the stored record.
func (m *Manager) CreateToken(name string, scopes []string, pinMAC, pinHost string) (string, Token, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", Token{}, errors.New("token name is required")
	}
	scopes, err := ValidateScopes(scopes)
	if err != nil {
		return "", Token{}, err
	}
	if len(scopes) == 0 {
		return "", Token{}, errors.New("at least one scope is required")
	}
	raw, err := randomToken(32)
	if err != nil {
		return "", Token{}, err
	}
	secret := TokenPrefix + raw
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return "", Token{}, err
	}
	prefix := secret
	if len(prefix) > 14 {
		prefix = prefix[:14]
	}
	tok := Token{
		ID:        hex.EncodeToString(idBytes),
		Name:      name,
		Prefix:    prefix,
		Hash:      hashOf(secret),
		Scopes:    scopes,
		PinMAC:    strings.ToLower(strings.TrimSpace(pinMAC)),
		PinHost:   strings.TrimSpace(pinHost),
		CreatedAt: m.now().UTC(),
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadIfChangedLocked()
	m.file.Tokens = append(m.file.Tokens, tok)
	if err := m.saveLocked(); err != nil {
		return "", Token{}, err
	}
	return secret, tok, nil
}

// ListTokens returns non-secret token metadata (revoked ones included).
func (m *Manager) ListTokens() []Token {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadIfChangedLocked()
	out := make([]Token, len(m.file.Tokens))
	for i, t := range m.file.Tokens {
		out[i] = t
		out[i].Hash = ""
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// RevokeToken marks the token with id (or matching prefix) revoked.
func (m *Manager) RevokeToken(idOrPrefix string) (Token, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadIfChangedLocked()
	for i := range m.file.Tokens {
		t := &m.file.Tokens[i]
		if t.ID == idOrPrefix || t.Prefix == idOrPrefix {
			t.Revoked = true
			if err := m.saveLocked(); err != nil {
				return Token{}, err
			}
			out := *t
			out.Hash = ""
			return out, nil
		}
	}
	return Token{}, errors.New("token not found")
}

// TokenPrincipal authenticates a raw bearer token. lastUsed is updated (and
// persisted) at most every 5 minutes.
func (m *Manager) TokenPrincipal(secret string) *Principal {
	if !strings.HasPrefix(secret, TokenPrefix) || len(secret) < 20 {
		return nil
	}
	key := hashOf(secret)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadIfChangedLocked()
	for i := range m.file.Tokens {
		t := &m.file.Tokens[i]
		if t.Revoked || subtle.ConstantTimeCompare([]byte(t.Hash), []byte(key)) != 1 {
			continue
		}
		if m.now().Sub(t.LastUsed) > 5*time.Minute {
			t.LastUsed = m.now().UTC()
			_ = m.saveLocked()
		}
		return &Principal{
			Kind:    "token",
			Name:    t.Name,
			ID:      t.ID,
			Scopes:  append([]string(nil), t.Scopes...),
			PinMAC:  t.PinMAC,
			PinHost: t.PinHost,
		}
	}
	return nil
}
