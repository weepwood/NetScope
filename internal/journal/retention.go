package journal

import (
	"context"
	"errors"
	"time"
)

type RetentionImpact struct {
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
		(SELECT count(*) FROM sessions WHERE at_ms < ?)`, cutoff, cutoff).Scan(&v.Records, &v.Sessions)
	return v, err
}

func (s *Store) PreviewRetention(ctx context.Context, days int, at time.Time) (RetentionImpact, error) {
	return retentionImpact(ctx, s.db, days, at)
}

func (s *Store) SetRetention(ctx context.Context, days int, at time.Time) error {
	return s.setRetention(ctx, days, at, nil)
}

// ApplyRetention uses the preview cutoff, so time spent reading the dialog
// cannot silently add more records to the deletion.
func (s *Store) ApplyRetention(ctx context.Context, preview RetentionImpact) error {
	return s.setRetention(ctx, preview.Days, preview.At, &preview)
}

func (s *Store) setRetention(ctx context.Context, days int, at time.Time, preview *RetentionImpact) error {
	if !validRetention(days) || at.IsZero() {
		return errors.New("retention must be 7, 30 or 90 days")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if preview != nil {
		got, err := retentionImpact(ctx, tx, days, at)
		if err != nil {
			return err
		}
		if got != *preview {
			return ErrHistoryChanged
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE settings SET value=? WHERE key='retention_days'", days); err != nil {
		return err
	}
	if err = prune(ctx, tx, at); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ClearReviewed(ctx context.Context, expected int) error {
	if expected <= 0 {
		return ErrHistoryChanged
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM records").Scan(&count); err != nil {
		return err
	}
	if count != expected {
		return ErrHistoryChanged
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM records"); err != nil {
		return err
	}
	return tx.Commit()
}
