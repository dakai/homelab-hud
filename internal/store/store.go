// Package store keeps bounded time-series history and the event timeline in
// SQLite (pure Go driver, no cgo).
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS iface_samples (
  ts INTEGER NOT NULL,
  iface TEXT NOT NULL,
  rx_bps REAL,
  tx_bps REAL,
  rx_bytes INTEGER NOT NULL DEFAULT 0,
  tx_bytes INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (ts, iface)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS iface_samples_1m (
  ts INTEGER NOT NULL,
  iface TEXT NOT NULL,
  rx_bps REAL,
  tx_bps REAL,
  PRIMARY KEY (ts, iface)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS iface_samples_1h (
  ts INTEGER NOT NULL,
  iface TEXT NOT NULL,
  rx_bps REAL,
  tx_bps REAL,
  PRIMARY KEY (ts, iface)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS host_samples (
  ts INTEGER PRIMARY KEY,
  cpu_pct REAL,
  mem_used_pct REAL,
  load1 REAL,
  temp_max REAL,
  power_w REAL
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS host_samples_1m (
  ts INTEGER PRIMARY KEY,
  cpu_pct REAL,
  mem_used_pct REAL,
  load1 REAL,
  temp_max REAL,
  power_w REAL
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS host_samples_1h (
  ts INTEGER PRIMARY KEY,
  cpu_pct REAL,
  mem_used_pct REAL,
  load1 REAL,
  temp_max REAL,
  power_w REAL
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS client_samples (
  ts INTEGER NOT NULL,
  mac TEXT NOT NULL,
  ip TEXT,
  online INTEGER NOT NULL DEFAULT 0,
  conns INTEGER NOT NULL DEFAULT 0,
  proxy_up INTEGER NOT NULL DEFAULT 0,
  proxy_down INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (ts, mac)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts INTEGER NOT NULL,
  kind TEXT NOT NULL,
  severity TEXT NOT NULL,
  message TEXT NOT NULL,
  data TEXT
);
CREATE INDEX IF NOT EXISTS idx_events_ts ON events(ts);

CREATE TABLE IF NOT EXISTS audit (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts INTEGER NOT NULL,
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  target TEXT NOT NULL DEFAULT '',
  ip TEXT NOT NULL DEFAULT '',
  result TEXT NOT NULL DEFAULT '',
  details TEXT
);
CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit(ts);

CREATE TABLE IF NOT EXISTS policy_devices (
  mac TEXT PRIMARY KEY,
  paused INTEGER NOT NULL DEFAULT 0,
  schedule TEXT NOT NULL DEFAULT '',
  daily_quota INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS quota_usage (
  mac TEXT NOT NULL,
  day TEXT NOT NULL,
  bytes INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (mac, day)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS speedtests (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts INTEGER NOT NULL,
  kind TEXT NOT NULL,
  method TEXT NOT NULL DEFAULT '',
  down_mbps REAL,
  up_mbps REAL,
  ping_ms REAL,
  detail TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_speedtests_ts ON speedtests(ts);
`

type Store struct {
	db  *sql.DB
	now func() time.Time
}

func Open(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create data dir: %w", err)
		}
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	return &Store{db: db, now: time.Now}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// --- samples ---

func (s *Store) InsertIfaceSample(ts time.Time, iface string, rxBps, txBps *float64, rxBytes, txBytes uint64) error {
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO iface_samples (ts, iface, rx_bps, tx_bps, rx_bytes, tx_bytes) VALUES (?, ?, ?, ?, ?, ?)`,
		ts.Unix(), iface, nullFloat(rxBps), nullFloat(txBps), rxBytes, txBytes,
	)
	return err
}

type HostSample struct {
	TS             time.Time
	CPUPercent     *float64
	MemUsedPercent *float64
	Load1          *float64
	TempMaxC       *float64
	PowerW         *float64
}

func (s *Store) InsertHostSample(h HostSample) error {
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO host_samples (ts, cpu_pct, mem_used_pct, load1, temp_max, power_w) VALUES (?, ?, ?, ?, ?, ?)`,
		h.TS.Unix(), nullFloat(h.CPUPercent), nullFloat(h.MemUsedPercent), nullFloat(h.Load1), nullFloat(h.TempMaxC), nullFloat(h.PowerW),
	)
	return err
}

type ClientSample struct {
	TS        time.Time
	MAC       string
	IP        string
	Online    bool
	Conns     int
	ProxyUp   uint64
	ProxyDown uint64
}

func (s *Store) InsertClientSample(c ClientSample) error {
	online := 0
	if c.Online {
		online = 1
	}
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO client_samples (ts, mac, ip, online, conns, proxy_up, proxy_down) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		c.TS.Unix(), c.MAC, c.IP, online, c.Conns, c.ProxyUp, c.ProxyDown,
	)
	return err
}

// --- events ---

type Event struct {
	ID       int64           `json:"id"`
	TS       int64           `json:"ts"`
	Kind     string          `json:"kind"`
	Severity string          `json:"severity"`
	Message  string          `json:"message"`
	Data     json.RawMessage `json:"data,omitempty"`
}

func (s *Store) AddEvent(ts time.Time, kind, severity, message, data string) error {
	var payload any
	if data != "" {
		payload = data
	}
	_, err := s.db.Exec(
		`INSERT INTO events (ts, kind, severity, message, data) VALUES (?, ?, ?, ?, ?)`,
		ts.Unix(), kind, severity, message, payload,
	)
	return err
}

func (s *Store) Events(limit int) ([]Event, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := s.db.Query(`SELECT id, ts, kind, severity, message, data FROM events ORDER BY ts DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		var data sql.NullString
		if err := rows.Scan(&e.ID, &e.TS, &e.Kind, &e.Severity, &e.Message, &data); err != nil {
			return nil, err
		}
		if data.Valid && data.String != "" {
			e.Data = json.RawMessage(data.String)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// --- history ---

type IfacePoint struct {
	TS    int64    `json:"ts"`
	RxBps *float64 `json:"rxBps"`
	TxBps *float64 `json:"txBps"`
}

type IfaceSeries struct {
	Iface  string       `json:"iface"`
	Points []IfacePoint `json:"points"`
}

type InterfaceHistory struct {
	Window      string        `json:"window"`
	StepSeconds int64         `json:"stepSeconds"`
	From        int64         `json:"from"`
	To          int64         `json:"to"`
	Series      []IfaceSeries `json:"series"`
}

type HostPoint struct {
	TS             int64    `json:"ts"`
	CPUPercent     *float64 `json:"cpuPercent"`
	MemUsedPercent *float64 `json:"memUsedPercent"`
	Load1          *float64 `json:"load1"`
	TempMaxC       *float64 `json:"tempMaxC"`
	PowerW         *float64 `json:"powerW"`
}

type HostHistory struct {
	Window      string      `json:"window"`
	StepSeconds int64       `json:"stepSeconds"`
	From        int64       `json:"from"`
	To          int64       `json:"to"`
	Points      []HostPoint `json:"points"`
}

type plan struct {
	table  string
	bucket int64
	span   time.Duration
}

func historyPlan(window string) (plan, error) {
	switch window {
	case "", "1h":
		return plan{table: "iface_samples", bucket: 10, span: time.Hour}, nil
	case "6h":
		return plan{table: "iface_samples_1m", bucket: 60, span: 6 * time.Hour}, nil
	case "24h":
		return plan{table: "iface_samples_1m", bucket: 300, span: 24 * time.Hour}, nil
	case "7d":
		return plan{table: "iface_samples_1m", bucket: 1800, span: 7 * 24 * time.Hour}, nil
	case "30d":
		return plan{table: "iface_samples_1h", bucket: 7200, span: 30 * 24 * time.Hour}, nil
	}
	return plan{}, fmt.Errorf("window %q: use 1h, 6h, 24h, 7d or 30d", window)
}

func hostTable(ifaceTable string) string {
	if ifaceTable == "iface_samples" {
		return "host_samples"
	}
	return "host_" + ifaceTable[len("iface_"):]
}

func (s *Store) InterfaceHistory(window string) (InterfaceHistory, error) {
	p, err := historyPlan(window)
	if err != nil {
		return InterfaceHistory{}, err
	}
	now := s.now().Unix()
	from := now - int64(p.span.Seconds())
	out := InterfaceHistory{Window: window, StepSeconds: p.bucket, From: from, To: now}
	if out.Window == "" {
		out.Window = "1h"
	}

	q := fmt.Sprintf(`SELECT (ts/%d)*%d AS bucket, iface, AVG(rx_bps), AVG(tx_bps) FROM %s WHERE ts >= ? GROUP BY bucket, iface ORDER BY iface, bucket`, p.bucket, p.bucket, p.table)
	rows, err := s.db.Query(q, from)
	if err != nil {
		return InterfaceHistory{}, err
	}
	defer rows.Close()

	byIface := map[string][]IfacePoint{}
	for rows.Next() {
		var bucket int64
		var iface string
		var rx, tx sql.NullFloat64
		if err := rows.Scan(&bucket, &iface, &rx, &tx); err != nil {
			return InterfaceHistory{}, err
		}
		pt := IfacePoint{TS: bucket}
		if rx.Valid {
			v := rx.Float64
			pt.RxBps = &v
		}
		if tx.Valid {
			v := tx.Float64
			pt.TxBps = &v
		}
		byIface[iface] = append(byIface[iface], pt)
	}
	if err := rows.Err(); err != nil {
		return InterfaceHistory{}, err
	}
	names := make([]string, 0, len(byIface))
	for n := range byIface {
		names = append(names, n)
	}
	sort.Strings(names)
	out.Series = make([]IfaceSeries, 0, len(names))
	for _, n := range names {
		out.Series = append(out.Series, IfaceSeries{Iface: n, Points: byIface[n]})
	}
	return out, nil
}

func (s *Store) HostHistory(window string) (HostHistory, error) {
	p, err := historyPlan(window)
	if err != nil {
		return HostHistory{}, err
	}
	now := s.now().Unix()
	from := now - int64(p.span.Seconds())
	out := HostHistory{Window: window, StepSeconds: p.bucket, From: from, To: now}
	if out.Window == "" {
		out.Window = "1h"
	}

	q := fmt.Sprintf(`SELECT (ts/%d)*%d AS bucket, AVG(cpu_pct), AVG(mem_used_pct), AVG(load1), AVG(temp_max), AVG(power_w) FROM %s WHERE ts >= ? GROUP BY bucket ORDER BY bucket`, p.bucket, p.bucket, hostTable(p.table))
	rows, err := s.db.Query(q, from)
	if err != nil {
		return HostHistory{}, err
	}
	defer rows.Close()

	for rows.Next() {
		var bucket int64
		var cpu, mem, load, temp, power sql.NullFloat64
		if err := rows.Scan(&bucket, &cpu, &mem, &load, &temp, &power); err != nil {
			return HostHistory{}, err
		}
		pt := HostPoint{TS: bucket}
		if cpu.Valid {
			v := cpu.Float64
			pt.CPUPercent = &v
		}
		if mem.Valid {
			v := mem.Float64
			pt.MemUsedPercent = &v
		}
		if load.Valid {
			v := load.Float64
			pt.Load1 = &v
		}
		if temp.Valid {
			v := temp.Float64
			pt.TempMaxC = &v
		}
		if power.Valid {
			v := power.Float64
			pt.PowerW = &v
		}
		out.Points = append(out.Points, pt)
	}
	return out, rows.Err()
}

// Rollup aggregates raw samples into 1-minute and 1-hour buckets. Raw data
// older than 5 minutes is rolled up so longer windows work immediately; raw
// stays available for the 1h view. INSERT OR REPLACE makes it idempotent so it
// can run every 30 seconds.
func (s *Store) Rollup(now time.Time) error {
	n := now.Unix()
	stmts := []struct {
		q    string
		args []any
	}{
		{`INSERT OR REPLACE INTO iface_samples_1m (ts, iface, rx_bps, tx_bps)
			SELECT (ts/60)*60, iface, AVG(rx_bps), AVG(tx_bps) FROM iface_samples
			WHERE ts < ? GROUP BY (ts/60)*60, iface`, []any{n - 300}},
		{`INSERT OR REPLACE INTO iface_samples_1h (ts, iface, rx_bps, tx_bps)
			SELECT (ts/3600)*3600, iface, AVG(rx_bps), AVG(tx_bps) FROM iface_samples_1m
			WHERE ts < ? GROUP BY (ts/3600)*3600, iface`, []any{n - 6*86400}},
		{`INSERT OR REPLACE INTO host_samples_1m (ts, cpu_pct, mem_used_pct, load1, temp_max, power_w)
			SELECT (ts/60)*60, AVG(cpu_pct), AVG(mem_used_pct), AVG(load1), AVG(temp_max), AVG(power_w)
			FROM host_samples WHERE ts < ? GROUP BY (ts/60)*60`, []any{n - 300}},
		{`INSERT OR REPLACE INTO host_samples_1h (ts, cpu_pct, mem_used_pct, load1, temp_max, power_w)
			SELECT (ts/3600)*3600, AVG(cpu_pct), AVG(mem_used_pct), AVG(load1), AVG(temp_max), AVG(power_w)
			FROM host_samples_1m WHERE ts < ? GROUP BY (ts/3600)*3600`, []any{n - 6*86400}},
	}
	for _, st := range stmts {
		if _, err := s.db.Exec(st.q, st.args...); err != nil {
			return err
		}
	}
	return nil
}

// Prune enforces retention: raw 1h, 1-minute 7d, 1-hour 90d, client samples 7d,
// events 90d.
func (s *Store) Prune(now time.Time) error {
	n := now.Unix()
	stmts := []struct {
		q    string
		args []any
	}{
		{`DELETE FROM iface_samples WHERE ts < ?`, []any{n - 3600}},
		{`DELETE FROM host_samples WHERE ts < ?`, []any{n - 3600}},
		{`DELETE FROM iface_samples_1m WHERE ts < ?`, []any{n - 7*86400}},
		{`DELETE FROM host_samples_1m WHERE ts < ?`, []any{n - 7*86400}},
		{`DELETE FROM iface_samples_1h WHERE ts < ?`, []any{n - 90*86400}},
		{`DELETE FROM host_samples_1h WHERE ts < ?`, []any{n - 90*86400}},
		{`DELETE FROM client_samples WHERE ts < ?`, []any{n - 7*86400}},
		{`DELETE FROM events WHERE ts < ?`, []any{n - 90*86400}},
		{`DELETE FROM audit WHERE ts < ?`, []any{n - 365*86400}},
		{`DELETE FROM speedtests WHERE ts < ?`, []any{n - 365*86400}},
		{`DELETE FROM quota_usage WHERE day < ?`, []any{time.Unix(n-90*86400, 0).Format("2006-01-02")}},
	}
	for _, st := range stmts {
		if _, err := s.db.Exec(st.q, st.args...); err != nil {
			return err
		}
	}
	return nil
}

func nullFloat(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

var ErrNotFound = errors.New("not found")
