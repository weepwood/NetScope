package main

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"netscope/internal/journal"
)

// Only one long-running storage operation may own the data store. Workers
// capture immutable arguments; the UI thread alone applies their results.
type storageResult struct {
	kind, path, safety string
	count              int
	err                error
}
type storageJob struct {
	kind   string
	cancel context.CancelFunc
	done   chan storageResult
}

func (a *workspace) storageBusy() bool { return a.storage.done != nil }
func (a *workspace) storageLocked() bool {
	return a.closing || a.anyBusy() || a.library.scheduler.EnabledCount() > 0 || a.library.store == nil || a.library.db.Pending() > 0
}
func (a *workspace) startStorage(kind string, fn func(context.Context, *journal.Store) storageResult) bool {
	if a.storageLocked() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	ch := make(chan storageResult, 1)
	store := a.library.store
	a.storage = storageJob{kind: kind, cancel: cancel, done: ch}
	go func() { defer cancel(); r := fn(ctx, store); r.kind = kind; ch <- r }()
	return true
}
func (a *workspace) startBackup() {
	if a.startStorage("backup", func(ctx context.Context, s *journal.Store) storageResult {
		path, e := s.Backup(ctx)
		return storageResult{path: path, err: e}
	}) {
		a.settings.confirm = false
		a.settings.confirmName = ""
		a.settings.notice = "Creating backup…"
	}
}
func (a *workspace) startRestore(name string) {
	if a.startStorage("restore", func(ctx context.Context, s *journal.Store) storageResult {
		safety, e := s.Restore(ctx, name)
		return storageResult{safety: safety, err: e}
	}) {
		a.settings.confirm = false
		a.settings.confirmName = ""
		a.settings.notice = "Restoring backup…"
	}
}
func (a *workspace) startExport(format string) {
	f := a.library.filter()
	f.BeforeID = 0
	f.Limit = 1000
	if a.startStorage("export", func(ctx context.Context, s *journal.Store) storageResult {
		rows, e := s.Query(ctx, f)
		if e != nil {
			return storageResult{err: e}
		}
		path, e := s.Export(format, rows)
		return storageResult{path: path, count: len(rows), err: e}
	}) {
		a.library.notice = "Exporting history…"
	}
}
func (a *workspace) collectStorage() bool {
	if !a.storageBusy() {
		return false
	}
	select {
	case r := <-a.storage.done:
		a.storage = storageJob{}
		if a.closing {
			return true
		}
		if r.kind == "export" {
			if r.err != nil {
				a.library.fail(r.err)
				a.library.notice = "Export failed"
			} else {
				a.library.notice = fmt.Sprintf(a.tr("Exported %d records (up to 1000 latest matches): %s"), r.count, r.path)
			}
			return true
		}
		s := &a.settings
		if r.err != nil {
			s.notice = r.err.Error()
			if r.safety != "" {
				s.notice += " · " + filepath.Base(r.safety)
			}
			return true
		}
		if r.kind == "backup" {
			s.notice = a.tr("Backup created") + ": " + filepath.Base(r.path)
			a.refreshBackups()
			s.selected = filepath.Base(r.path)
		} else if r.kind == "restore" {
			a.finishRestore(r.safety)
		}
		return true
	default:
		return false
	}
}
