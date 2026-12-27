package journal

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"path/filepath"
	"strings"
)

type Preferences struct {
	Language, Theme, ProbeCount, Deadline int
	SaveHistory                           bool
}

func DefaultPreferences() Preferences {
	return Preferences{Language: 1, Theme: 0, ProbeCount: 0, Deadline: 1, SaveHistory: true}
}
func (p Preferences) Validate() error {
	if p.Language < 0 || p.Language > 1 || p.Theme < 0 || p.Theme > 2 || p.ProbeCount < 0 || p.ProbeCount > 2 || p.Deadline < 0 || p.Deadline > 2 {
		return errors.New("invalid preferences")
	}
	return nil
}
func sqliteURI(path, mode string) string {
	path, _ = filepath.Abs(path)
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=" + mode}).String()
}
func (s *Store) Preferences(ctx context.Context) (Preferences, error) {
	return readPreferences(ctx, s.db)
}

func readPreferences(ctx context.Context, q dbQuery) (Preferences, error) {
	p := DefaultPreferences()
	rows, e := q.QueryContext(ctx, "SELECT key,value FROM settings WHERE key IN ('language','theme','probe_count','deadline','save_history')")
	if e != nil {
		return p, e
	}
	defer rows.Close()
	found, historyFound := false, false
	for rows.Next() {
		found = true
		var key string
		var v int
		if e = rows.Scan(&key, &v); e != nil {
			return p, e
		}
		switch key {
		case "language":
			p.Language = v
		case "theme":
			p.Theme = v
		case "probe_count":
			p.ProbeCount = v
		case "deadline":
			p.Deadline = v
		case "save_history":
			historyFound = true
			if v != 0 && v != 1 {
				return p, errors.New("invalid history preference")
			}
			p.SaveHistory = v == 1
		}
	}
	if e = rows.Err(); e != nil {
		return p, e
	}
	// A database with no saved preferences is a first run. Once settings
	// have been saved together, a missing privacy key is not an opt-in.
	if found && !historyFound {
		p.SaveHistory = false
		return p, errors.New("missing history preference")
	}
	return p, p.Validate()
}
func writePrefs(ctx context.Context, tx *sql.Tx, p Preferences) error {
	if e := p.Validate(); e != nil {
		return e
	}
	save := 0
	if p.SaveHistory {
		save = 1
	}
	for k, v := range map[string]int{"language": p.Language, "theme": p.Theme, "probe_count": p.ProbeCount, "deadline": p.Deadline, "save_history": save} {
		if _, e := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", k, v); e != nil {
			return e
		}
	}
	return nil
}
func (s *Store) SetPreferences(ctx context.Context, p Preferences) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = writePrefs(ctx, tx, p); e != nil {
		return e
	}
	return tx.Commit()
}
