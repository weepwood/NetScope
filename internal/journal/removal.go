package journal

import (
	"context"
	"database/sql"
)

func expectDeleted(result sql.Result, count int) error {
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != int64(count) {
		return ErrHistoryChanged
	}
	return nil
}

// RemoveReviewed deletes only the exact rows shown in a single page's
// confirmation. Neither a rerun of the search nor a shifted page can add
// rows. A duplicate ID, a changed field or a missing row rolls back the lot.
func (s *Store) RemoveReviewed(ctx context.Context, expected ClearReview, rows []Record) error {
	if len(rows) == 0 || len(rows) > PageSize || len(rows) > expected.Total {
		return ErrHistoryChanged
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = expected.check(ctx, tx); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `DELETE FROM records
		WHERE id=? AND at_ms=? AND kind=? AND target=? AND route=? AND state=?
		AND task_id=? AND latency_ms IS ? AND http_status=? AND attempts=? AND success=? AND note=? AND anomaly=?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, r := range rows {
		if r.ID <= 0 {
			return ErrHistoryChanged
		}
		result, err := stmt.ExecContext(ctx, r.ID, r.At.UnixMilli(), r.Kind, r.Target, r.Route, r.State,
			r.TaskID, r.LatencyMS, r.HTTPStatus, r.Attempts, r.Success, r.Note, r.Anomaly)
		if err != nil {
			return err
		}
		if err = expectDeleted(result, 1); err != nil {
			return err
		}
	}
	return tx.Commit()
}
