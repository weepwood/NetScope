package journal

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// A restored database may reuse IDs. Compare the complete original row in
// the same statement as each edit so stale dialogs never target a new item.
const (
	matchTask   = " WHERE id=? AND name=? AND kind=? AND target=? AND interval_sec=? AND slow_ms=?"
	matchPreset = " WHERE id=? AND name=? AND origin=? AND family=? AND deadline=?"
)

var ErrDefinitionChanged = errors.New("saved item changed, review it again")

func changedOne(r sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrDefinitionChanged
	}
	return nil
}

// Keep the destination and type tied to their measured series. Updated
// thresholds affect only future observations; past events remain unchanged.
func (s *Store) UpdateTask(ctx context.Context, old, next Task) error {
	if next.ID != old.ID || old.Kind != next.Kind || old.Target != next.Target {
		return ErrDefinitionChanged
	}
	next.Name = strings.TrimSpace(next.Name)
	if err := validateTask(next); err != nil {
		return err
	}
	return changedOne(s.db.ExecContext(ctx, "UPDATE tasks SET name=?,interval_sec=?,slow_ms=?"+matchTask,
		next.Name, next.IntervalSec, next.SlowMS, old.ID, old.Name, old.Kind, old.Target, old.IntervalSec, old.SlowMS))
}

func (s *Store) DeleteTask(ctx context.Context, old Task) error {
	return changedOne(s.db.ExecContext(ctx, "DELETE FROM tasks"+matchTask, old.ID, old.Name, old.Kind, old.Target, old.IntervalSec, old.SlowMS))
}

func (s *Store) UpdatePreset(ctx context.Context, old, next TargetPreset) error {
	if old.ID != next.ID {
		return ErrDefinitionChanged
	}
	next, err := canonicalPreset(next)
	if err != nil {
		return err
	}
	return presetError(changedOne(s.db.ExecContext(ctx, "UPDATE target_presets SET name=?,origin=?,family=?,deadline=?"+matchPreset,
		next.Name, next.Origin, next.Family, next.Deadline, old.ID, old.Name, old.Origin, old.Family, old.Deadline)))
}

func (s *Store) DeletePreset(ctx context.Context, old TargetPreset) error {
	return changedOne(s.db.ExecContext(ctx, "DELETE FROM target_presets"+matchPreset, old.ID, old.Name, old.Origin, old.Family, old.Deadline))
}
