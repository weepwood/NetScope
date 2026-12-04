package journal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"netscope/internal/session"
)

func encodeSession(s session.Session) (string, error) {
	if e := s.Validate(); e != nil {
		return "", e
	}
	b, e := json.Marshal(s)
	if e != nil {
		return "", e
	}
	if len(b) > session.MaxEncoded {
		return "", errors.New("session evidence too large")
	}
	return string(b), nil
}
func decodeSession(id string, at int64, raw string) (session.Session, error) {
	var s session.Session
	if len(raw) > session.MaxEncoded {
		return s, errors.New("session evidence too large")
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(&s); e != nil {
		return s, e
	}
	if s.ID != id || s.Started.UnixMilli() != at {
		return s, errors.New("session identity mismatch")
	}
	if e := s.Validate(); e != nil {
		return s, e
	}
	// Ensure no trailing object or data.
	var extra any
	if e := d.Decode(&extra); e == nil {
		return s, errors.New("trailing session data")
	} else if e != io.EOF {
		return s, e
	}
	return s, nil
}
func readSessions(ctx context.Context, q presetQuery) ([]session.Session, error) {
	rows, e := q.QueryContext(ctx, "SELECT id,at_ms,evidence FROM sessions ORDER BY at_ms DESC,id DESC LIMIT ?", session.MaxSessions+1)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []session.Session
	for rows.Next() {
		var id, raw string
		var at int64
		if e = rows.Scan(&id, &at, &raw); e != nil {
			return nil, e
		}
		s, e := decodeSession(id, at, raw)
		if e != nil {
			return nil, e
		}
		out = append(out, s)
	}
	if len(out) > session.MaxSessions {
		return nil, errors.New("too many saved sessions")
	}
	return out, rows.Err()
}
func (s *Store) Sessions(ctx context.Context) ([]session.Session, error) {
	return readSessions(ctx, s.db)
}
func insertSession(ctx context.Context, tx *sql.Tx, v session.Session) error {
	raw, e := encodeSession(v)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, "INSERT INTO sessions(id,at_ms,evidence) VALUES(?,?,?)", v.ID, v.Started.UnixMilli(), raw)
	return e
}
func (s *Store) SaveSession(ctx context.Context, v session.Session) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = insertSession(ctx, tx, v); e != nil {
		return e
	}
	if e = pruneSessions(ctx, tx, time.Now()); e != nil {
		return e
	}
	return tx.Commit()
}
func pruneSessions(ctx context.Context, tx *sql.Tx, now time.Time) error {
	var days int
	if e := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='retention_days'").Scan(&days); e != nil {
		return e
	}
	if !validRetention(days) {
		return errors.New("invalid stored retention; no sessions deleted")
	}
	if _, e := tx.ExecContext(ctx, "DELETE FROM sessions WHERE at_ms < ?", now.AddDate(0, 0, -days).UnixMilli()); e != nil {
		return e
	}
	_, e := tx.ExecContext(ctx, "DELETE FROM sessions WHERE id IN (SELECT id FROM sessions ORDER BY at_ms DESC,id DESC LIMIT -1 OFFSET ?)", session.MaxSessions)
	return e
}
func (s *Store) DeleteSession(ctx context.Context, id string) error {
	_, e := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE id=?", id)
	return e
}
func (s *Store) ClearSessions(ctx context.Context) error {
	_, e := s.db.ExecContext(ctx, "DELETE FROM sessions")
	return e
}
