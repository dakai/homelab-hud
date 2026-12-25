package store

import (
	"encoding/json"
	"fmt"
)

// PolicyDevice is one row of per-device policy state. ScheduleJSON holds a
// JSON array of ScheduleWindow; quota is a daily byte budget (0 = unlimited).
type PolicyDevice struct {
	MAC           string `json:"mac"`
	Paused        bool   `json:"paused"`
	ScheduleJSON  string `json:"-"`
	DailyQuota    int64  `json:"dailyQuotaBytes"`
	UpdatedAtUnix int64  `json:"updatedAt"`
}

// ScheduleWindow is a weekly pause window in the site timezone.
// Days: 1=Mon .. 7=Sun. Start/End are "HH:MM"; End<=Start spans midnight.
type ScheduleWindow struct {
	Days  []int  `json:"days"`
	Start string `json:"start"`
	End   string `json:"end"`
}

// Schedule decodes the stored schedule.
func (d PolicyDevice) Schedule() []ScheduleWindow {
	if d.ScheduleJSON == "" {
		return nil
	}
	var ws []ScheduleWindow
	if err := json.Unmarshal([]byte(d.ScheduleJSON), &ws); err != nil {
		return nil
	}
	return ws
}

const policySchema = `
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
`

// PolicyList returns all policy devices sorted by MAC.
func (s *Store) PolicyList() ([]PolicyDevice, error) {
	out := []PolicyDevice{}
	rows, err := s.db.Query(`SELECT mac, paused, schedule, daily_quota, updated_at FROM policy_devices ORDER BY mac`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d PolicyDevice
		var paused int
		if err := rows.Scan(&d.MAC, &paused, &d.ScheduleJSON, &d.DailyQuota, &d.UpdatedAtUnix); err != nil {
			return nil, err
		}
		d.Paused = paused != 0
		out = append(out, d)
	}
	return out, rows.Err()
}

// PolicyUpsert inserts or replaces one device's policy.
func (s *Store) PolicyUpsert(d PolicyDevice) error {
	raw := ""
	if ws := d.Schedule(); len(ws) > 0 {
		b, err := json.Marshal(ws)
		if err != nil {
			return err
		}
		raw = string(b)
	}
	now := s.now().Unix()
	paused := 0
	if d.Paused {
		paused = 1
	}
	_, err := s.db.Exec(
		`INSERT INTO policy_devices (mac, paused, schedule, daily_quota, updated_at) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(mac) DO UPDATE SET paused=excluded.paused, schedule=excluded.schedule,
		 daily_quota=excluded.daily_quota, updated_at=excluded.updated_at`,
		d.MAC, paused, raw, d.DailyQuota, now)
	return err
}

// PolicyDelete removes one device's policy row.
func (s *Store) PolicyDelete(mac string) error {
	_, err := s.db.Exec(`DELETE FROM policy_devices WHERE mac = ?`, mac)
	return err
}

// PolicySetPaused flips every device's manual pause flag (lift-all recovery).
func (s *Store) PolicySetAllPaused(paused bool) error {
	v := 0
	if paused {
		v = 1
	}
	_, err := s.db.Exec(`UPDATE policy_devices SET paused = ?, updated_at = ?`, v, s.now().Unix())
	return err
}

// QuotaAdd accumulates bytes into one device's daily usage.
func (s *Store) QuotaAdd(mac, day string, bytes int64) error {
	if bytes <= 0 {
		return nil
	}
	_, err := s.db.Exec(
		`INSERT INTO quota_usage (mac, day, bytes) VALUES (?, ?, ?)
		 ON CONFLICT(mac, day) DO UPDATE SET bytes = bytes + excluded.bytes`,
		mac, day, bytes)
	return err
}

// QuotaGet returns one device's usage for a day (YYYY-MM-DD).
func (s *Store) QuotaGet(mac, day string) (int64, error) {
	var v int64
	err := s.db.QueryRow(`SELECT bytes FROM quota_usage WHERE mac = ? AND day = ?`, mac, day).Scan(&v)
	if err != nil {
		return 0, nil // no row yet
	}
	return v, nil
}

// QuotaResetDay clears all usage for a day (lift-all recovery).
func (s *Store) QuotaResetDay(day string) error {
	_, err := s.db.Exec(`DELETE FROM quota_usage WHERE day = ?`, day)
	return err
}

// BackupTo writes a consistent SQLite snapshot to dst via VACUUM INTO.
func (s *Store) BackupTo(dst string) error {
	_, err := s.db.Exec(`VACUUM INTO ?`, dst)
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	return nil
}
