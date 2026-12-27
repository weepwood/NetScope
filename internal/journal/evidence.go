package journal

import (
	"context"
	"errors"
	"strings"
)

// VisitTargets streams the three fields needed for exact host matching, most
// recent first. The visitor must not re-enter the single-connection Store.
func (s *Store) VisitTargets(ctx context.Context, visit func(int64, string, string)) error {
	rows, err := s.db.QueryContext(ctx, "SELECT id,kind,target FROM records ORDER BY id DESC LIMIT ?", MaxRecords)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var kind, target string
		if err := rows.Scan(&id, &kind, &target); err != nil {
			return err
		}
		visit(id, kind, target)
	}
	return rows.Err()
}

// RecordsByID returns the requested order, including a pinned comparison pair
// if requested. A pruned row invalidates the selection instead of shifting it.
func (s *Store) RecordsByID(ctx context.Context, ids []int64) ([]Record, error) {
	if len(ids) > PageSize {
		return nil, errors.New("too many selected records")
	}
	if len(ids) == 0 {
		return nil, ctx.Err()
	}
	args := make([]any, len(ids))
	index := make(map[int64]int, len(ids))
	for i, id := range ids {
		if _, exists := index[id]; exists || id <= 0 {
			return nil, errors.New("invalid record selection")
		}
		index[id], args[i] = i, id
	}
	marks := strings.Repeat("?,", len(ids)-1) + "?"
	rows, err := s.db.QueryContext(ctx, "SELECT "+columns+" FROM records WHERE id IN ("+marks+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Record, len(ids))
	n := 0
	var d recordScanner
	var r Record
	for rows.Next() {
		if err := d.scan(rows, &r); err != nil {
			return nil, err
		}
		out[index[r.ID]] = r
		n++
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if n != len(ids) {
		return nil, ErrHistoryChanged
	}
	return out, nil
}
