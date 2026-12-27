package journal

import (
	"context"
	"errors"
	"time"
)

// Store uses a single pooled SQLite connection. total_changes() observes its
// own writes, while data_version observes commits by other connections. Read
// both alongside the counts and verify again in the destructive transaction.
const revisionColumns = "total_changes(), (SELECT data_version FROM pragma_data_version)"

type dataRevision struct {
	local, external int64
}

type ClearReview struct {
	Total    int
	revision dataRevision
}

type RetentionImpact struct {
	revision          dataRevision
	Days              int
	At                time.Time
	Records, Sessions int
}

func retentionImpact(ctx context.Context, q dbQuery, days int, at time.Time) (RetentionImpact, error) {
	if !validRetention(days) || at.IsZero() {
		return RetentionImpact{}, errors.New("invalid retention preview")
	}
	cutoff := at.AddDate(0, 0, -days).UnixMilli()
	v := RetentionImpact{Days: days, At: at}
	err := q.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM records WHERE at_ms < ?),
		(SELECT count(*) FROM sessions WHERE at_ms < ?), `+revisionColumns, cutoff, cutoff).Scan(&v.Records, &v.Sessions, &v.revision.local, &v.revision.external)
	return v, err
}

func (s *Store) PreviewRetention(ctx context.Context, days int, at time.Time) (RetentionImpact, error) {
	return retentionImpact(ctx, s.db, days, at)
}

func (s *Store) SetRetention(ctx context.Context, days int, at time.Time) (PruneResult, error) {
	return s.setRetention(ctx, days, at, nil)
}

// ApplyRetention uses the preview cutoff, so time spent reading the dialog
// cannot silently add more records to the deletion.
func (s *Store) ApplyRetention(ctx context.Context, preview RetentionImpact) (PruneResult, error) {
	return s.setRetention(ctx, preview.Days, preview.At, &preview)
}

func (s *Store) setRetention(ctx context.Context, days int, at time.Time, preview *RetentionImpact) (PruneResult, error) {
	if !validRetention(days) || at.IsZero() {
		return PruneResult{}, errors.New("retention must be 7, 30 or 90 days")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PruneResult{}, err
	}
	defer tx.Rollback()
	if preview != nil {
		got, err := retentionImpact(ctx, tx, days, at)
		if err != nil {
			return PruneResult{}, err
		}
		if got != *preview {
			return PruneResult{}, ErrHistoryChanged
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE settings SET value=? WHERE key='retention_days'", days); err != nil {
		return PruneResult{}, err
	}
	return pruneAndCommit(ctx, tx, at)
}

func (expected ClearReview) check(ctx context.Context, tx dbQuery) error {
	if expected.Total <= 0 {
		return ErrHistoryChanged
	}
	var current ClearReview
	if err := tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM records), "+revisionColumns).
		Scan(&current.Total, &current.revision.local, &current.revision.external); err != nil {
		return err
	}
	if current != expected {
		return ErrHistoryChanged
	}
	return nil
}

func (s *Store) ClearReviewed(ctx context.Context, expected ClearReview) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = expected.check(ctx, tx); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM records")
	if err != nil {
		return err
	}
	if err = expectDeleted(result, expected.Total); err != nil {
		return err
	}
	return tx.Commit()
}
