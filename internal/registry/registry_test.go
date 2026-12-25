package registry

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCRUDAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r", "registry.json")
	s := New(path, Options{})
	if len(s.List()) != 0 || s.Err() != nil {
		t.Fatalf("empty store: %v err=%v", s.List(), s.Err())
	}
	e, err := s.Upsert(Entry{Name: "NAS Box", Host: "192.0.2.20", Port: 5000, Scheme: "https", Tags: []string{"Storage", "storage"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != "nas-box" {
		t.Errorf("derived id = %q", e.ID)
	}
	if len(e.Tags) != 1 || e.Tags[0] != "storage" {
		t.Errorf("tags = %v", e.Tags)
	}
	if got, ok := s.Get("nas-box"); !ok || got.Host != "192.0.2.20" {
		t.Errorf("get = %+v %v", got, ok)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("registry mode = %o", info.Mode().Perm())
	}
	// Reload sees it; update keeps createdAt.
	s2 := New(path, Options{})
	if len(s2.List()) != 1 {
		t.Fatalf("reloaded = %v", s2.List())
	}
	upd, err := s2.Upsert(Entry{ID: "nas-box", Name: "NAS Box 2", Host: "nas.example", Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	if !upd.CreatedAt.Equal(e.CreatedAt) || upd.CreatedAt.After(upd.UpdatedAt) {
		t.Errorf("times: %+v vs %+v", upd, e)
	}
	if _, err := s2.Delete("nas-box"); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.Delete("nas-box"); err == nil {
		t.Fatal("double delete accepted")
	}
	if len(New(path, Options{}).List()) != 0 {
		t.Fatal("delete not persisted")
	}
}

func TestValidation(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "registry.json"), Options{})
	bad := []Entry{
		{Name: "", Host: "nas.example"},
		{Name: "x", Host: ""},
		{Name: "x", Host: "https://nas.example"},
		{Name: "x", Host: "nas example"},
		{Name: "x", Host: "nas.example", Port: 70000},
		{Name: "x", Host: "nas.example", Scheme: "ftp"},
		{Name: "x", Host: "nas.example", Path: "relative"},
		{ID: "Bad ID!", Name: "x", Host: "nas.example"},
		{Name: "x", Host: "nas.example", Tags: []string{"two words"}},
	}
	for i, e := range bad {
		if _, err := s.Upsert(e); err == nil {
			t.Errorf("case %d accepted: %+v", i, e)
		}
	}
	good := Entry{Name: "x", Host: "nas.example"}
	if _, err := s.Upsert(good); err != nil {
		t.Errorf("valid entry rejected: %v", err)
	}
	_ = time.Now
}

func TestCorruptFileReported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.json")
	if err := os.WriteFile(path, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(path, Options{})
	// A bare array is not our document shape without the wrapper failing
	// decode into fileDoc? json into struct from array errors; either way a
	// corrupt shape must surface.
	if len(s.List()) != 0 {
		t.Fatalf("list = %v", s.List())
	}
	if s.Err() == nil {
		t.Fatal("expected load error for corrupt file")
	}
	// A valid write recovers.
	if _, err := s.Upsert(Entry{Name: "ok", Host: "ok.example"}); err != nil {
		t.Fatal(err)
	}
	if s.Err() != nil {
		t.Errorf("err after recovery = %v", s.Err())
	}
}
