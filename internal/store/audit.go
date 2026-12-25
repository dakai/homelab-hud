package store

import (
	"database/sql"
	"encoding/json"
	"time"
)

// AuditEntry is one row of the append-only audit log (auth events, token and
// registry changes, MCP calls). Retention is 365 days (see Prune).
type AuditEntry struct {
	ID      int64           `json:"id"`
	TS      int64           `json:"ts"`
	Actor   string          `json:"actor"`
	Action  string          `json:"action"`
	Target  string          `json:"target,omitempty"`
	IP      string          `json:"ip,omitempty"`
	Result  string          `json:"result,omitempty"`
	Details json.RawMessage `json:"details,omitempty"`
}

// AddAudit appends one audit row. details may be nil.
func (s *Store) AddAudit(ts time.Time, actor, action, target, ip, result string, details any) error {
	var det any
	if details != nil {
		raw, err := json.Marshal(details)
		if err != nil {
			return err
		}
		det = string(raw)
	}
	_, err := s.db.Exec(
		`INSERT INTO audit (ts, actor, action, target, ip, result, details) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ts.Unix(), actor, action, target, ip, result, det,
	)
	return err
}

// Audit returns the newest audit entries, at most limit.
func (s *Store) Audit(limit int) ([]AuditEntry, error) {
	if limit < 1 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := s.db.Query(
		`SELECT id, ts, actor, action, target, ip, result, details FROM audit ORDER BY ts DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var det sql.NullString
		if err := rows.Scan(&e.ID, &e.TS, &e.Actor, &e.Action, &e.Target, &e.IP, &e.Result, &det); err != nil {
			return nil, err
		}
		if det.Valid && det.String != "" {
			e.Details = json.RawMessage(det.String)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
