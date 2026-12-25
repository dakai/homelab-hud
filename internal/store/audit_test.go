package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestAuditRoundTrip(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	now := time.Now()
	if err := st.AddAudit(now, "session", "auth.login", "", "192.0.2.5", "ok", map[string]any{"via": "password"}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddAudit(now.Add(time.Second), "token:laptop", "registry.upsert", "nas-box", "192.0.2.6", "ok", nil); err != nil {
		t.Fatal(err)
	}
	entries, err := st.Audit(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Action != "registry.upsert" || entries[1].Actor != "session" {
		t.Fatalf("entries = %+v", entries)
	}
	if string(entries[1].Details) == "" {
		t.Fatal("details not stored")
	}
}
