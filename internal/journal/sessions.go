package journal

import (
	"context"
	"database/sql"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"slices"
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
	if e := jsonv2.Unmarshal([]byte(raw), &s, storedJSONOptions); e != nil {
		return s, e
	}
	if s.ID != id || s.Started.UnixMilli() != at {
		return s, errors.New("session identity mismatch")
	}
	if e := s.Validate(); e != nil {
		return s, e
	}
	return s, nil
}
func visitSessions(ctx context.Context, q dbQuery, visit func(session.Session, string)) error {
	rows, err := q.QueryContext(ctx, "SELECT id,at_ms,evidence FROM sessions ORDER BY at_ms DESC,id DESC LIMIT ?", session.MaxSessions+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		if n >= session.MaxSessions {
			return errors.New("too many saved sessions")
		}
		var id, raw string
		var at int64
		if err := rows.Scan(&id, &at, &raw); err != nil {
			return err
		}
		v, err := decodeSession(id, at, raw)
		if err != nil {
			return err
		}
		visit(v, raw)
		n++
	}
	return rows.Err()
}

func readSessions(ctx context.Context, q dbQuery) ([]session.Session, error) {
	var out []session.Session
	err := visitSessions(ctx, q, func(v session.Session, _ string) {
		out = append(out, v)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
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
	_, err := s.SaveSessionWithResult(ctx, v)
	return err
}

// SaveSessionWithResult reports whether the committed archive actually
// contains this session. A delayed retry may already be outside retention.
func (s *Store) SaveSessionWithResult(ctx context.Context, v session.Session) (bool, error) {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return false, e
	}
	defer tx.Rollback()
	if e = insertSession(ctx, tx, v); e != nil {
		return false, e
	}
	days, e := retentionDays(ctx, tx)
	if e != nil {
		return false, e
	}
	removed, e := pruneSessions(ctx, tx, time.Now().AddDate(0, 0, -days).UnixMilli())
	if e != nil {
		return false, e
	}
	if e = tx.Commit(); e != nil {
		return false, e
	}
	return !slices.Contains(removed, v.ID), nil
}
func pruneSessions(ctx context.Context, tx *sql.Tx, cutoff int64) ([]string, error) {
	// Expired sessions are always a suffix of the time-ordered archive.
	rows, err := tx.QueryContext(ctx, `DELETE FROM sessions WHERE at_ms < ? OR id IN
		(SELECT id FROM sessions ORDER BY at_ms DESC,id DESC LIMIT -1 OFFSET ?) RETURNING id`, cutoff, session.MaxSessions)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
func (s *Store) DeleteSession(ctx context.Context, id string) error {
	_, e := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE id=?", id)
	return e
}
func (s *Store) ClearSessions(ctx context.Context) error {
	_, e := s.db.ExecContext(ctx, "DELETE FROM sessions")
	return e
}
