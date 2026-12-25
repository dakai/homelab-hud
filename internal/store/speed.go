package store

import (
	"database/sql"
	"time"
)

// SpeedResult is one persisted speed-test attempt (successful or not).
type SpeedResult struct {
	ID       int64     `json:"id"`
	TS       time.Time `json:"ts"`
	Kind     string    `json:"kind"` // wan | lan | proxy
	Method   string    `json:"method"`
	DownMbps *float64  `json:"downloadMbps,omitempty"`
	UpMbps   *float64  `json:"uploadMbps,omitempty"`
	PingMs   *float64  `json:"pingMs,omitempty"`
	Detail   string    `json:"detail,omitempty"`
}

func nullReal(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

// InsertSpeedResult stores one attempt and returns its id.
func (s *Store) InsertSpeedResult(r SpeedResult) (int64, error) {
	ts := r.TS
	if ts.IsZero() {
		ts = time.Now()
	}
	res, err := s.db.Exec(
		`INSERT INTO speedtests (ts, kind, method, down_mbps, up_mbps, ping_ms, detail) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ts.Unix(), r.Kind, r.Method, nullReal(r.DownMbps), nullReal(r.UpMbps), nullReal(r.PingMs), r.Detail,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListSpeedResults returns recent results newest-first, optionally by kind.
func (s *Store) ListSpeedResults(kind string, limit int) ([]SpeedResult, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	q := `SELECT id, ts, kind, method, down_mbps, up_mbps, ping_ms, detail FROM speedtests`
	args := []any{}
	if kind != "" {
		q += ` WHERE kind = ?`
		args = append(args, kind)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SpeedResult
	for rows.Next() {
		var r SpeedResult
		var ts int64
		var down, up, ping sql.NullFloat64
		if err := rows.Scan(&r.ID, &ts, &r.Kind, &r.Method, &down, &up, &ping, &r.Detail); err != nil {
			return nil, err
		}
		r.TS = time.Unix(ts, 0).UTC()
		if down.Valid {
			v := down.Float64
			r.DownMbps = &v
		}
		if up.Valid {
			v := up.Float64
			r.UpMbps = &v
		}
		if ping.Valid {
			v := ping.Float64
			r.PingMs = &v
		}
		out = append(out, r)
	}
	if out == nil {
		out = []SpeedResult{}
	}
	return out, rows.Err()
}
