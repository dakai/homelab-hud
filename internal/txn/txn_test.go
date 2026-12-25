package txn

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeRunner struct{ calls []string }

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	return "", nil
}

func setup(t *testing.T) (*Manager, string, *fakeRunner) {
	t.Helper()
	dir := t.TempDir()
	targetDir := filepath.Join(dir, "etc")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fr := &fakeRunner{}
	m := New(filepath.Join(dir, "data"), []string{targetDir}, Options{Runner: fr})
	return m, targetDir, fr
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAutoConfirmSuccess(t *testing.T) {
	m, dir, _ := setup(t)
	target := filepath.Join(dir, "conf.txt")
	writeFile(t, target, "old\n")
	p, err := m.Run(context.Background(), Spec{
		Kind: "test", AutoConfirm: true,
		Files: []FileChange{{Path: target, Content: []byte("new\n")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if p == nil || p.ID == "" {
		t.Fatal("no pending returned")
	}
	if got := readFile(t, target); got != "new\n" {
		t.Errorf("content = %q", got)
	}
	if pend, _ := m.LoadPending(); pend != nil {
		t.Errorf("pending not cleared: %+v", pend)
	}
	// Snapshot retained with COMMITTED marker.
	if _, err := os.Stat(filepath.Join(m.snapshotDir(p.ID), "COMMITTED")); err != nil {
		t.Errorf("no COMMITTED marker: %v", err)
	}
}

func TestValidationFailureLeavesFile(t *testing.T) {
	m, dir, _ := setup(t)
	target := filepath.Join(dir, "conf.txt")
	writeFile(t, target, "old\n")
	_, err := m.Run(context.Background(), Spec{
		Kind:  "test",
		Files: []FileChange{{Path: target, Content: []byte("bad\n")}},
		Validate: func(context.Context, map[string]string) error {
			return errors.New("invalid content")
		},
	})
	if err == nil || !strings.Contains(err.Error(), "validation failed") {
		t.Fatalf("err = %v", err)
	}
	if got := readFile(t, target); got != "old\n" {
		t.Errorf("content changed: %q", got)
	}
	if pend, _ := m.LoadPending(); pend != nil {
		t.Errorf("pending leaked: %+v", pend)
	}
}

func TestApplyFailureRollsBack(t *testing.T) {
	m, dir, fr := setup(t)
	target := filepath.Join(dir, "conf.txt")
	writeFile(t, target, "old\n")
	_, err := m.Run(context.Background(), Spec{
		Kind:       "test",
		Files:      []FileChange{{Path: target, Content: []byte("new\n")}},
		RestoreCmd: []string{"systemctl", "reload", "demo"},
		Apply: func(context.Context) error {
			if readFile(t, target) != "new\n" {
				t.Error("apply should see new content")
			}
			return errors.New("boom")
		},
	})
	if err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("err = %v", err)
	}
	if got := readFile(t, target); got != "old\n" {
		t.Errorf("content = %q, want restored old", got)
	}
	if len(fr.calls) != 1 || !strings.Contains(fr.calls[0], "reload demo") {
		t.Errorf("restore cmd calls = %v", fr.calls)
	}
	if pend, _ := m.LoadPending(); pend != nil {
		t.Errorf("pending leaked: %+v", pend)
	}
}

func TestManualConfirmAndCancel(t *testing.T) {
	m, dir, _ := setup(t)
	target := filepath.Join(dir, "conf.txt")
	writeFile(t, target, "v1\n")

	p, err := m.Run(context.Background(), Spec{
		Kind:  "test",
		Files: []FileChange{{Path: target, Content: []byte("v2\n")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Second transaction blocked while pending.
	if _, err := m.Run(context.Background(), Spec{Kind: "test", Files: []FileChange{{Path: target, Content: []byte("v3\n")}}}); !errors.Is(err, ErrPendingExists) {
		t.Fatalf("second run err = %v", err)
	}
	// Cancel restores v1.
	if _, err := m.Cancel(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, target); got != "v1\n" {
		t.Errorf("after cancel = %q", got)
	}
	// Fresh change + confirm keeps it.
	p2, err := m.Run(context.Background(), Spec{
		Kind:  "test",
		Files: []FileChange{{Path: target, Content: []byte("v2\n")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Confirm(p2.ID); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, target); got != "v2\n" {
		t.Errorf("after confirm = %q", got)
	}
	if _, err := m.Confirm(p2.ID); !errors.Is(err, ErrNoPending) {
		t.Errorf("double confirm err = %v", err)
	}
	if _, err := m.Confirm("nope"); !errors.Is(err, ErrNoPending) {
		t.Errorf("confirm unknown err = %v", err)
	}
}

func TestExpiredPendingRestoredOnNextRun(t *testing.T) {
	m, dir, _ := setup(t)
	target := filepath.Join(dir, "conf.txt")
	writeFile(t, target, "v1\n")
	now := time.Now()
	m.now = func() time.Time { return now }
	p, err := m.Run(context.Background(), Spec{
		Kind:          "test",
		ConfirmWindow: time.Second,
		Files:         []FileChange{{Path: target, Content: []byte("v2\n")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = p
	// Advance past the deadline; a new Run must restore v1 first, then apply.
	now = now.Add(2 * time.Second)
	if _, err := m.Run(context.Background(), Spec{
		Kind:        "test2",
		AutoConfirm: true,
		Files:       []FileChange{{Path: target, Content: []byte("v3\n")}},
	}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, target); got != "v3\n" {
		t.Errorf("content = %q", got)
	}
	// The v2 snapshot was restored then overwritten; committed marker for
	// the new txn exists and no pending remains.
	if pend, _ := m.LoadPending(); pend != nil {
		t.Errorf("pending leaked: %+v", pend)
	}
}

func TestCreateNewFileAndCancelDeletes(t *testing.T) {
	m, dir, _ := setup(t)
	target := filepath.Join(dir, "new.txt")
	p, err := m.Run(context.Background(), Spec{
		Kind:  "test",
		Files: []FileChange{{Path: target, Content: []byte("hello\n")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, target); got != "hello\n" {
		t.Errorf("content = %q", got)
	}
	if _, err := m.Cancel(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Errorf("file should be deleted after cancel, stat err = %v", err)
	}
}

func TestTargetGuards(t *testing.T) {
	m, dir, _ := setup(t)
	// Outside allowlist.
	outside := filepath.Join(t.TempDir(), "evil.txt")
	if _, err := m.Run(context.Background(), Spec{Kind: "x", Files: []FileChange{{Path: outside, Content: []byte("x")}}}); err == nil {
		t.Error("outside-root target accepted")
	}
	// Symlink target.
	real := filepath.Join(dir, "real.txt")
	writeFile(t, real, "x")
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Run(context.Background(), Spec{Kind: "x", Files: []FileChange{{Path: link, Content: []byte("y")}}}); err == nil {
		t.Error("symlink target accepted")
	}
	// Duplicate basenames across dirs.
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	a := filepath.Join(dir, "same.txt")
	b := filepath.Join(sub, "same.txt")
	writeFile(t, a, "a")
	writeFile(t, b, "b")
	if _, err := m.Run(context.Background(), Spec{Kind: "x", Files: []FileChange{{Path: a, Content: []byte("1")}, {Path: b, Content: []byte("2")}}}); err == nil {
		t.Error("duplicate basenames accepted")
	}
}
