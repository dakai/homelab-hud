// Package registry stores the user-curated list of well-known hosts and
// services on the LAN (the "host service registry"). It lives in
// <dataDir>/registry.json (mode 600) and is edited through the scoped
// registry:write API or by hand as root.
package registry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	idPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	hostPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,252}[A-Za-z0-9]$|^[A-Za-z0-9]$`)
)

// Entry is one registry row: a named host/service on the LAN.
type Entry struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Host        string    `json:"host"`
	Port        int       `json:"port,omitempty"`
	Scheme      string    `json:"scheme,omitempty"`
	Path        string    `json:"path,omitempty"`
	Description string    `json:"description,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// fileDoc is the on-disk registry.json shape.
type fileDoc struct {
	Entries []Entry `json:"entries"`
}

// Store is a concurrency-safe registry backed by one JSON file.
type Store struct {
	path    string
	now     func() time.Time
	mu      sync.Mutex
	entries map[string]Entry
	err     error // load error, kept for reporting
	modTime time.Time
}

// Options customises a Store.
type Options struct {
	Now func() time.Time
}

// New loads path if it exists. A missing file is an empty registry.
func New(path string, opts Options) *Store {
	s := &Store{path: path, now: opts.Now, entries: make(map[string]Entry)}
	if s.now == nil {
		s.now = time.Now
	}
	s.loadLocked()
	return s
}

func (s *Store) loadLocked() {
	s.entries = make(map[string]Entry)
	s.err = nil
	s.modTime = time.Time{}
	if info, err := os.Stat(s.path); err == nil {
		s.modTime = info.ModTime()
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.err = err
		}
		return
	}
	var doc fileDoc
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		s.err = fmt.Errorf("parse %s: %w", s.path, err)
		return
	}
	for _, e := range doc.Entries {
		s.entries[e.ID] = e
	}
}

// reloadIfChangedLocked re-reads the file so out-of-band edits (e.g. root
// editing registry.json by hand) are picked up. Mtime comparison is not
// reliable enough (rapid successive saves can share an mtime); the file is
// tiny, so we simply reload.
func (s *Store) reloadIfChangedLocked() {
	s.loadLocked()
}

// Path returns the registry file path.
func (s *Store) Path() string { return s.path }

// Err returns the load error, if any.
func (s *Store) Err() error { return s.err }

// List returns all entries sorted by name.
func (s *Store) List() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfChangedLocked()
	out := make([]Entry, 0, len(s.entries))
	for _, e := range s.entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return out[i].ID < out[j].ID
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Get returns one entry by id.
func (s *Store) Get(id string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfChangedLocked()
	e, ok := s.entries[id]
	return e, ok
}

// Upsert validates and stores e, stamping created/updated times. When id is
// empty a slug is derived from the name.
func (s *Store) Upsert(e Entry) (Entry, error) {
	e = normalize(e)
	if err := e.validate(); err != nil {
		return Entry{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfChangedLocked()
	now := s.now().UTC()
	if prev, ok := s.entries[e.ID]; ok {
		e.CreatedAt = prev.CreatedAt
	} else {
		e.CreatedAt = now
	}
	e.UpdatedAt = now
	s.entries[e.ID] = e
	if err := s.saveLocked(); err != nil {
		delete(s.entries, e.ID)
		return Entry{}, err
	}
	return e, nil
}

// Delete removes an entry by id.
func (s *Store) Delete(id string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfChangedLocked()
	prev, ok := s.entries[id]
	if !ok {
		return Entry{}, errors.New("entry not found")
	}
	delete(s.entries, id)
	if err := s.saveLocked(); err != nil {
		s.entries[id] = prev
		return Entry{}, err
	}
	return prev, nil
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	doc := fileDoc{Entries: make([]Entry, 0, len(s.entries))}
	for _, e := range s.entries {
		doc.Entries = append(doc.Entries, e)
	}
	sort.Slice(doc.Entries, func(i, j int) bool { return doc.Entries[i].ID < doc.Entries[j].ID })
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".registry-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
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
	if err := os.Rename(tmpName, s.path); err != nil {
		return err
	}
	s.err = nil
	if info, err := os.Stat(s.path); err == nil {
		s.modTime = info.ModTime()
	}
	return os.Chmod(s.path, 0o600)
}

// normalize trims whitespace and derives an id from the name when missing.
func normalize(e Entry) Entry {
	e.ID = strings.ToLower(strings.TrimSpace(e.ID))
	e.Name = strings.TrimSpace(e.Name)
	e.Host = strings.TrimSpace(e.Host)
	e.Scheme = strings.ToLower(strings.TrimSpace(e.Scheme))
	e.Path = strings.TrimSpace(e.Path)
	e.Description = strings.TrimSpace(e.Description)
	if e.ID == "" && e.Name != "" {
		e.ID = slugify(e.Name)
	}
	seen := make(map[string]bool)
	tags := e.Tags[:0]
	tags = nil
	for _, t := range e.Tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		tags = append(tags, t)
	}
	e.Tags = tags
	return e
}

func slugify(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case r == '_' || r == '-':
			if !lastDash && b.Len() > 0 {
				b.WriteRune('-')
				lastDash = true
			}
		default:
			if !lastDash && b.Len() > 0 {
				b.WriteRune('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

func (e Entry) validate() error {
	if !idPattern.MatchString(e.ID) {
		return fmt.Errorf("id %q must match [a-z0-9][a-z0-9_-]{0,63}", e.ID)
	}
	if e.Name == "" {
		return errors.New("name is required")
	}
	if len(e.Name) > 120 {
		return errors.New("name is too long (max 120)")
	}
	if e.Host == "" {
		return errors.New("host is required")
	}
	if net.ParseIP(e.Host) == nil && !hostPattern.MatchString(e.Host) {
		return fmt.Errorf("host %q is not a valid hostname or IP address", e.Host)
	}
	if strings.ContainsAny(e.Host, " \t/\\") {
		return fmt.Errorf("host %q must not contain spaces or slashes (no scheme, no path)", e.Host)
	}
	if e.Port < 0 || e.Port > 65535 {
		return fmt.Errorf("port %d out of range 0..65535", e.Port)
	}
	switch e.Scheme {
	case "", "http", "https", "ssh", "tcp", "udp":
	default:
		return fmt.Errorf("scheme %q not allowed (http, https, ssh, tcp, udp)", e.Scheme)
	}
	if e.Path != "" && !strings.HasPrefix(e.Path, "/") {
		return fmt.Errorf("path %q must start with /", e.Path)
	}
	if len(e.Description) > 500 {
		return errors.New("description is too long (max 500)")
	}
	for _, t := range e.Tags {
		if len(t) > 32 || strings.ContainsAny(t, " \t") {
			return fmt.Errorf("tag %q must be a single short word", t)
		}
	}
	return nil
}
