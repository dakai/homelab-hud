// Package txn implements the safe-write transaction engine shared by the
// agent and the guardian:
//
//  1. Snapshot current target files into <dataDir>/snapshots/<id>/ and write
//     pending.json (deadline + rollback description) BEFORE changing anything.
//  2. Stage new contents to temp files in the target directories and run the
//     caller's validator on the staged files.
//  3. Atomically rename into place, run Apply side-effects (reload/SIGHUP),
//     then Probe health.
//  4. Leave the change pending for ConfirmWindow (default 30s). Confirm
//     commits; Cancel or guardian timeout restores the snapshot and runs the
//     restore command.
//
// Runtime-only changes (mihomo mode/select) carry no files; their previous
// value rides in MihomoRestore and is replayed through the controller API on
// rollback (by the agent on Cancel, by the guardian on timeout).
package txn

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultConfirmWindow is how long a change stays pending.
	DefaultConfirmWindow = 30 * time.Second
	// KeepSnapshots bounds retained snapshot directories.
	KeepSnapshots = 24
)

// ErrPendingExists is returned when another transaction is still pending.
var ErrPendingExists = errors.New("another change is pending confirmation")

// ErrNoPending is returned when confirm/cancel names a missing transaction.
var ErrNoPending = errors.New("no pending transaction")

// FileChange is one target file replacement.
type FileChange struct {
	Path    string
	Content []byte
}

type fileRec struct {
	Path     string `json:"path"`
	Snapshot string `json:"snapshot,omitempty"` // basename inside snapshots/<id>/
	Mode     uint32 `json:"mode"`
	Exists   bool   `json:"exists"`
}

// MihomoRestore describes how to undo a runtime mihomo switch.
type MihomoRestore struct {
	API        string `json:"api"`
	ConfigFile string `json:"configFile,omitempty"`
	Mode       string `json:"mode,omitempty"`
	Group      string `json:"group,omitempty"`
	Node       string `json:"node,omitempty"`
}

// Pending is the on-disk pending.json document.
type Pending struct {
	ID            string         `json:"id"`
	Kind          string         `json:"kind"`
	Description   string         `json:"description"`
	Scope         string         `json:"scope,omitempty"`
	CreatedAt     time.Time      `json:"createdAt"`
	Deadline      time.Time      `json:"deadline"`
	Files         []fileRec      `json:"files,omitempty"`
	RestoreCmd    []string       `json:"restoreCmd,omitempty"`
	MihomoRestore *MihomoRestore `json:"mihomoRestore,omitempty"`
	AutoConfirm   bool           `json:"autoConfirm,omitempty"`
}

// Expired reports whether the confirm deadline has passed.
func (p *Pending) Expired(now time.Time) bool { return !now.Before(p.Deadline) }

// SecondsLeft returns whole seconds until the deadline (min 0).
func (p *Pending) SecondsLeft(now time.Time) int {
	s := int(p.Deadline.Sub(now).Seconds())
	if s < 0 {
		return 0
	}
	return s
}

// Spec is one transaction request.
type Spec struct {
	Kind        string
	Description string
	Scope       string
	Files       []FileChange
	// Validate runs on staged temp files (path = temp path) before rename.
	Validate func(ctx context.Context, staged map[string]string) error
	// Apply runs after rename (reloads, signals).
	Apply func(ctx context.Context) error
	// Probe verifies health after Apply; failure rolls back.
	Probe func(ctx context.Context) error
	// RestoreCmd runs (after snapshot files are back) on rollback.
	RestoreCmd []string
	// MihomoRestore undoes a runtime mihomo switch on rollback.
	MihomoRestore *MihomoRestore
	// AutoConfirm commits immediately after a successful probe.
	AutoConfirm bool
	// ConfirmWindow overrides the default 30s window.
	ConfirmWindow time.Duration
}

// Runner executes external commands (injectable for tests).
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Manager serializes transactions for one data directory.
type Manager struct {
	dataDir string
	roots   []string
	now     func() time.Time
	runner  Runner
	mu      sync.Mutex
}

// Options customizes a Manager.
type Options struct {
	Now    func() time.Time
	Runner Runner
}

// New creates a Manager. roots are the only directories target files may
// live in (symlinked targets are rejected).
func New(dataDir string, roots []string, opts Options) *Manager {
	m := &Manager{dataDir: dataDir, roots: roots, now: opts.Now, runner: opts.Runner}
	if m.now == nil {
		m.now = time.Now
	}
	if m.runner == nil {
		m.runner = execRunner{}
	}
	clean := make([]string, 0, len(roots))
	for _, r := range roots {
		if r != "" {
			clean = append(clean, filepath.Clean(r))
		}
	}
	m.roots = clean
	return m
}

// Runner exposes the command runner for caller-side validation commands.
func (m *Manager) Runner() Runner { return m.runner }

// DataDir returns the manager's data directory.
func (m *Manager) DataDir() string { return m.dataDir }

func (m *Manager) snapshotsDir() string { return filepath.Join(m.dataDir, "snapshots") }
func (m *Manager) pendingPath() string  { return filepath.Join(m.snapshotsDir(), "pending.json") }
func (m *Manager) snapshotDir(id string) string {
	return filepath.Join(m.snapshotsDir(), id)
}

// LoadPending reads pending.json (nil when absent).
func (m *Manager) LoadPending() (*Pending, error) {
	raw, err := os.ReadFile(m.pendingPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var p Pending
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("parse pending.json: %w", err)
	}
	return &p, nil
}

func (m *Manager) writePendingLocked(p *Pending) error {
	if err := os.MkdirAll(m.snapshotsDir(), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(m.pendingPath(), raw, 0o600)
}

func (m *Manager) clearPendingLocked() error {
	return os.Remove(m.pendingPath())
}

func writeAtomic(path string, content []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".homelab-txn-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return nil
}

func (m *Manager) checkTargetLocked(path string) (exists bool, mode os.FileMode, err error) {
	if !filepath.IsAbs(path) {
		return false, 0, fmt.Errorf("target %q must be absolute", path)
	}
	clean := filepath.Clean(path)
	allowed := false
	for _, root := range m.roots {
		if clean == root || strings.HasPrefix(clean, root+string(filepath.Separator)) {
			allowed = true
			break
		}
	}
	if !allowed {
		return false, 0, fmt.Errorf("target %q is outside the allowlisted directories", path)
	}
	info, err := os.Lstat(clean)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, 0o644, nil
		}
		return false, 0, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, 0, fmt.Errorf("target %q is a symlink; refusing to follow", path)
	}
	if info.IsDir() {
		return false, 0, fmt.Errorf("target %q is a directory", path)
	}
	return true, info.Mode().Perm(), nil
}

func newID(now time.Time) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s-%s", now.UTC().Format("20060102-150405"), hex.EncodeToString(b))
}

// Run executes one transaction. On success with AutoConfirm=false the change
// stays pending until Confirm/Cancel (or guardian timeout).
func (m *Manager) Run(ctx context.Context, spec Spec) (*Pending, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Self-heal a stale pending left by a dead agent (guardian normally
	// handles this; belt and braces).
	if p, err := m.LoadPending(); err == nil && p != nil {
		if p.Expired(m.now()) {
			_ = m.restoreLocked(ctx, p, true)
		} else {
			return nil, ErrPendingExists
		}
	}

	window := spec.ConfirmWindow
	if window <= 0 {
		window = DefaultConfirmWindow
	}
	id := newID(m.now())
	snapDir := m.snapshotDir(id)
	if err := os.MkdirAll(snapDir, 0o700); err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(snapDir)
		}
	}()

	pending := &Pending{
		ID:            id,
		Kind:          spec.Kind,
		Description:   spec.Description,
		Scope:         spec.Scope,
		CreatedAt:     m.now().UTC(),
		Deadline:      m.now().Add(window).UTC(),
		RestoreCmd:    spec.RestoreCmd,
		MihomoRestore: spec.MihomoRestore,
		AutoConfirm:   spec.AutoConfirm,
	}
	modes := make(map[string]os.FileMode, len(spec.Files))
	seenBase := make(map[string]bool, len(spec.Files))
	for _, f := range spec.Files {
		base := filepath.Base(f.Path)
		if seenBase[base] {
			return nil, fmt.Errorf("duplicate snapshot basename %q", base)
		}
		seenBase[base] = true
		exists, mode, err := m.checkTargetLocked(f.Path)
		if err != nil {
			return nil, err
		}
		modes[f.Path] = mode
		rec := fileRec{Path: filepath.Clean(f.Path), Mode: uint32(mode), Exists: exists}
		if exists {
			raw, err := os.ReadFile(f.Path)
			if err != nil {
				return nil, err
			}
			base := filepath.Base(f.Path)
			rec.Snapshot = base
			if err := writeAtomic(filepath.Join(snapDir, base), raw, 0o600); err != nil {
				return nil, err
			}
		}
		pending.Files = append(pending.Files, rec)
	}
	// Pending first: from here on the guardian owns rollback on timeout.
	if err := m.writePendingLocked(pending); err != nil {
		return nil, err
	}

	// Stage + validate.
	staged := make(map[string]string, len(spec.Files))
	stagedTmp := make([]string, 0, len(spec.Files))
	cleanupStaged := func() {
		for _, t := range stagedTmp {
			_ = os.Remove(t)
		}
	}
	for _, f := range spec.Files {
		target := filepath.Clean(f.Path)
		tmp, err := os.CreateTemp(filepath.Dir(target), ".homelab-txn-*")
		if err != nil {
			cleanupStaged()
			_ = m.clearPendingLocked()
			return nil, fmt.Errorf("stage %s: %w", target, err)
		}
		stagedTmp = append(stagedTmp, tmp.Name())
		if _, err := tmp.Write(f.Content); err != nil {
			_ = tmp.Close()
			cleanupStaged()
			_ = m.clearPendingLocked()
			return nil, err
		}
		_ = tmp.Chmod(modes[target])
		if err := tmp.Sync(); err != nil {
			_ = tmp.Close()
			cleanupStaged()
			_ = m.clearPendingLocked()
			return nil, err
		}
		_ = tmp.Close()
		staged[target] = tmp.Name()
	}
	if spec.Validate != nil {
		if err := spec.Validate(ctx, staged); err != nil {
			cleanupStaged()
			_ = m.clearPendingLocked()
			return nil, fmt.Errorf("validation failed: %w", err)
		}
	}
	// Rename into place.
	for _, f := range spec.Files {
		target := filepath.Clean(f.Path)
		if err := os.Rename(staged[target], target); err != nil {
			cleanupStaged()
			_ = m.restoreLocked(ctx, pending, true)
			return nil, fmt.Errorf("install %s: %w", target, err)
		}
	}
	stagedTmp = nil

	// Apply + probe; any failure restores immediately.
	applyErr := error(nil)
	if spec.Apply != nil {
		applyErr = spec.Apply(ctx)
	}
	if applyErr == nil && spec.Probe != nil {
		applyErr = spec.Probe(ctx)
	}
	if applyErr != nil {
		_ = m.restoreLocked(ctx, pending, true)
		return nil, fmt.Errorf("apply failed (rolled back): %w", applyErr)
	}

	m.pruneSnapshotsLocked()
	if spec.AutoConfirm {
		_ = m.clearPendingLocked()
		_ = os.WriteFile(filepath.Join(snapDir, "COMMITTED"), []byte(m.now().UTC().Format(time.RFC3339)+"\n"), 0o600)
		committed = true
		pending.Deadline = pending.CreatedAt
		return pending, nil
	}
	committed = true // snapshot dir stays as the rollback source
	return pending, nil
}

// Confirm commits the pending transaction.
func (m *Manager) Confirm(id string) (*Pending, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, err := m.LoadPending()
	if err != nil {
		return nil, err
	}
	if p == nil || p.ID != id {
		return nil, ErrNoPending
	}
	if err := m.clearPendingLocked(); err != nil {
		return nil, err
	}
	_ = os.WriteFile(filepath.Join(m.snapshotDir(p.ID), "COMMITTED"), []byte(m.now().UTC().Format(time.RFC3339)+"\n"), 0o600)
	return p, nil
}

// Cancel rolls the pending transaction back now.
func (m *Manager) Cancel(ctx context.Context, id string) (*Pending, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, err := m.LoadPending()
	if err != nil {
		return nil, err
	}
	if p == nil || p.ID != id {
		return nil, ErrNoPending
	}
	if err := m.restoreLocked(ctx, p, true); err != nil {
		return p, err
	}
	return p, nil
}

// RestoreExpired restores the pending transaction iff its deadline passed.
// Returns true when a restore happened.
func (m *Manager) RestoreExpired(ctx context.Context) (bool, *Pending, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, err := m.LoadPending()
	if err != nil || p == nil {
		return false, nil, err
	}
	if !p.Expired(m.now()) {
		return false, p, nil
	}
	if err := m.restoreLocked(ctx, p, true); err != nil {
		return false, p, err
	}
	return true, p, nil
}

func (m *Manager) restoreLocked(ctx context.Context, p *Pending, clear bool) error {
	snapDir := m.snapshotDir(p.ID)
	var firstErr error
	for _, f := range p.Files {
		if !f.Exists {
			if err := os.Remove(f.Path); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
				firstErr = err
			}
			continue
		}
		raw, err := os.ReadFile(filepath.Join(snapDir, f.Snapshot))
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := writeAtomic(f.Path, raw, os.FileMode(f.Mode)); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if p.MihomoRestore != nil {
		if err := RestoreMihomo(ctx, p.MihomoRestore); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if len(p.RestoreCmd) > 0 {
		rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		_, err := m.runner.Run(rctx, p.RestoreCmd[0], p.RestoreCmd[1:]...)
		cancel()
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil && clear {
		_ = os.WriteFile(filepath.Join(snapDir, "ROLLEDBACK"), []byte(m.now().UTC().Format(time.RFC3339)+"\n"), 0o600)
		_ = m.clearPendingLocked()
	}
	return firstErr
}

func (m *Manager) pruneSnapshotsLocked() {
	entries, err := os.ReadDir(m.snapshotsDir())
	if err != nil {
		return
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Strings(dirs)
	for len(dirs) > KeepSnapshots {
		_ = os.RemoveAll(filepath.Join(m.snapshotsDir(), dirs[0]))
		dirs = dirs[1:]
	}
}

// --- standalone restore (guardian) ------------------------------------------

// LoadPendingFile reads a pending.json from a snapshots directory.
func LoadPendingFile(dataDir string) (*Pending, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, "snapshots", "pending.json"))
	if err != nil {
		return nil, err
	}
	var p Pending
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// RestorePendingFromDisk restores snapshot files + mihomo runtime state +
// restore command for a pending transaction read from dataDir. Used by the
// guardian process. On success pending.json is removed (unless keepPending).
func RestorePendingFromDisk(ctx context.Context, dataDir string, p *Pending, runner Runner) error {
	if runner == nil {
		runner = execRunner{}
	}
	m := &Manager{dataDir: dataDir, now: time.Now, runner: runner}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Mutex is uncontended in the guardian (single goroutine); reuse the
	// shared restore path but keep/clear pending explicitly.
	err := m.restoreLocked(ctx, p, false)
	if err != nil {
		return err
	}
	return os.Remove(m.pendingPath())
}

var secretLine = regexp.MustCompile(`(?m)^\s*secret:\s*"?([^"\s]+)"?\s*$`)

// RestoreMihomo replays a runtime mihomo switch backwards. The controller
// secret is read from the root-only config and never logged.
func RestoreMihomo(ctx context.Context, r *MihomoRestore) error {
	if r == nil || r.API == "" {
		return nil
	}
	secret := ""
	if r.ConfigFile != "" {
		if b, err := os.ReadFile(r.ConfigFile); err == nil {
			if mm := secretLine.FindSubmatch(b); mm != nil {
				secret = string(mm[1])
			}
		}
	}
	client := &http.Client{Timeout: 10 * time.Second}
	send := func(method, path string, body any) error {
		raw, _ := json.Marshal(body)
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(r.API, "/")+path, strings.NewReader(string(raw)))
		if err != nil {
			return err
		}
		if secret != "" {
			req.Header.Set("Authorization", "Bearer "+secret)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("%s %s: HTTP %d", method, path, resp.StatusCode)
		}
		return nil
	}
	if r.Mode != "" {
		if err := send(http.MethodPatch, "/configs", map[string]string{"mode": r.Mode}); err != nil {
			return err
		}
	}
	if r.Group != "" && r.Node != "" {
		if err := send(http.MethodPut, "/proxies/"+r.Group, map[string]string{"name": r.Node}); err != nil {
			return err
		}
	}
	return nil
}
