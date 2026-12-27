package journal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"slices"
	"time"

	"netscope/internal/session"
)

var ErrSessionsChanged = errors.New("saved sessions changed, review the list again")

// SavedSession is a list row, not the full evidence tree. The private digest
// binds inspection and deletion to exactly the bytes the user reviewed.
type SavedSession struct {
	ID, Origin, Family, State string
	Started                   time.Time
	Duration                  time.Duration
	digest                    [sha256.Size]byte
}

func sessionSummary(v session.Session, raw string) SavedSession {
	return SavedSession{
		ID: v.ID, Origin: v.Plan.Origin, Family: v.Plan.Family, State: v.State,
		Started: v.Started.UTC(), Duration: v.Duration, digest: sha256.Sum256([]byte(raw)),
	}
}

func sessionArchive(ctx context.Context, q dbQuery) ([]SavedSession, error) {
	var out []SavedSession
	err := visitSessions(ctx, q, func(v session.Session, raw string) {
		out = append(out, sessionSummary(v, raw))
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) SessionArchive(ctx context.Context) ([]SavedSession, error) {
	return sessionArchive(ctx, s.db)
}

func inspectSession(ctx context.Context, q dbQuery, expected SavedSession) (session.Session, error) {
	var raw string
	var at int64
	err := q.QueryRowContext(ctx, "SELECT at_ms,evidence FROM sessions WHERE id=?", expected.ID).Scan(&at, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return session.Session{}, ErrSessionsChanged
	}
	if err != nil {
		return session.Session{}, err
	}
	v, err := decodeSession(expected.ID, at, raw)
	if err != nil {
		return session.Session{}, err
	}
	if sessionSummary(v, raw) != expected {
		return session.Session{}, ErrSessionsChanged
	}
	return v, nil
}

func (s *Store) InspectSession(ctx context.Context, expected SavedSession) (session.Session, error) {
	return inspectSession(ctx, s.db, expected)
}

func (s *Store) DeleteReviewedSession(ctx context.Context, expected SavedSession) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := inspectSession(ctx, tx, expected); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE id=?", expected.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearReviewedSessions deliberately checks the session rows, not a global
// change counter. An unrelated monitor sample cannot invalidate this review.
func (s *Store) ClearReviewedSessions(ctx context.Context, expected []SavedSession) error {
	if len(expected) == 0 || len(expected) > session.MaxSessions {
		return ErrSessionsChanged
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := sessionArchive(ctx, tx)
	if err != nil {
		return err
	}
	if !slices.Equal(rows, expected) {
		return ErrSessionsChanged
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions"); err != nil {
		return err
	}
	return tx.Commit()
}
