package journal

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// StorageCheck contains only counts and metadata. A successful read check
// does not imply that a previous write succeeded, or test external files.
type StorageCheck struct {
	At          time.Time
	Schema      int
	Bytes       int64
	Retention   int
	Counts      DataCounts
	SaveHistory bool
}

func (s *Store) CheckStorage(ctx context.Context) (StorageCheck, error) {
	var out StorageCheck
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var result string
	if err = tx.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&result); err != nil {
		return out, err
	}
	if result != "ok" {
		return out, errors.New("SQLite quick check failed")
	}
	if err = tx.QueryRowContext(ctx, `SELECT user_version, page_count * page_size
		FROM pragma_user_version, pragma_page_count, pragma_page_size`).Scan(&out.Schema, &out.Bytes); err != nil {
		return out, err
	}
	if out.Schema != 4 {
		return StorageCheck{}, errors.New("unexpected local database version")
	}
	snap, err := readSnapshot(ctx, tx)
	if err != nil {
		return StorageCheck{}, err
	}
	out.At = snap.Created
	out.Retention = snap.Retention
	out.SaveHistory = snap.Preferences.SaveHistory
	out.Counts = DataCounts{
		Records: len(snap.Records), Tasks: len(snap.Tasks),
		Presets: len(snap.Presets), Sessions: len(snap.Sessions),
	}
	return out, tx.Commit()
}
