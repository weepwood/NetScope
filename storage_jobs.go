package main

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"netscope/internal/journal"
)

// Only one long-running storage operation may own the data store. Workers
// capture immutable arguments; the UI thread alone applies their results.
type storageResult struct {
	kind, path, safety string
	preview            journal.BackupPreview
	check              journal.StorageCheck
	opened             *journal.Store
	count              int
	summary            bool
	err                error
}
type storageJob struct {
	kind      string
	cancel    context.CancelFunc
	canceling bool
	done      chan storageResult
}

func (a *workspace) storageBusy() bool { return a.storage.done != nil }
func (a *workspace) cancelStorage() {
	if a.storageBusy() && !a.storage.canceling {
		a.storage.canceling = true
		a.storage.cancel()
	}
}
func (a *workspace) storageLocked() bool {
	return a.library.store == nil || a.storageInUse()
}
func (a *workspace) storageInUse() bool {
	return a.closing || a.settings.fileResult != nil || a.anyBusy() || a.library.scheduler.EnabledCount() > 0 || a.library.db.Pending() > 0
}
func (a *workspace) startStorage(kind string, fn func(context.Context, *journal.Store) storageResult) bool {
	if a.storageInUse() || (a.library.store == nil) != (kind == "reopen") {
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
		a.settings.resetRestore()
		a.settings.notice = "Creating backup…"
	}
}
func (a *workspace) reviewBackup() {
	name := a.settings.selected
	if name == "" || a.page != 14 || a.settingsChanged() {
		return
	}
	if a.startStorage("preview", func(ctx context.Context, store *journal.Store) storageResult {
		p, err := store.PreviewBackup(ctx, name)
		return storageResult{preview: p, err: err}
	}) {
		a.settings.resetRestore()
		a.settings.confirmName = name
		a.settings.notice = "Checking backup…"
	}
}
func (a *workspace) startRestore(preview journal.BackupPreview) {
	if a.startStorage("restore", func(ctx context.Context, s *journal.Store) storageResult {
		safety, e := s.RestorePreview(ctx, preview)
		return storageResult{safety: safety, err: e}
	}) {
		a.settings.resetRestore()
		a.settings.notice = "Restoring backup…"
	}
}
func (a *workspace) startExport(format string) {
	l := &a.library
	if !l.exportOpen || l.unapplied() || l.dirty || l.refreshPending {
		return
	}
	f := l.history.ExportFilter(journal.ExportScope(l.exportScope))
	f.SummaryOnly = l.exportSummary
	if f.Limit <= 0 || f.Limit > journal.MaxRecords {
		return
	}
	if a.startStorage("export", func(ctx context.Context, s *journal.Store) storageResult {
		path, e := s.ExportHistory(ctx, format, f)
		return storageResult{path: path, count: f.Limit, summary: f.SummaryOnly, err: e}
	}) {
		l.exportOpen = false
		l.exportPath = ""
		l.notice = "Exporting history…"
	}
}
func (a *workspace) collectStorage() bool {
	if !a.storageBusy() {
		return false
	}
	select {
	case r := <-a.storage.done:
		canceling := a.storage.canceling
		a.storage = storageJob{}
		if r.kind == "reopen" && r.opened != nil && (a.closing || canceling) {
			r.opened.Close()
			r.err = context.Canceled
		}
		if a.closing {
			return true
		}
		if r.kind == "export" {
			a.receipt(1, taskResult(r.err, ""))
			if errors.Is(r.err, context.Canceled) {
				a.library.notice = "Export canceled"
			} else if errors.Is(r.err, journal.ErrHistoryChanged) {
				a.library.notice = "History changed. Refresh before exporting."
				a.library.dirty = true
			} else if r.err != nil {
				a.library.fail(r.err)
				a.library.notice = "Export failed"
			} else {
				a.library.exportPath = r.path
				a.library.exportCount = r.count
				a.library.summaryReceipt = r.summary
				a.library.notice = ""
				a.library.scroll.Y = 0
			}
			return true
		}
		s := &a.settings
		if r.kind == "backup" || r.kind == "import" || r.kind == "restore" || r.kind == "reopen" {
			a.receipt(14, taskResult(r.err, ""))
		}
		if r.kind == "reopen" || r.kind == "check" {
			a.finishLocalCheck(r, canceling)
			return true
		}
		if r.kind == "preview" && (a.page != 14 || s.confirmName == "" || s.confirmName != s.selected) {
			s.resetRestore()
			s.notice = ""
			return true
		}
		// A read may already have finished when Cancel was clicked.
		if r.kind == "preview" && canceling {
			r.err = context.Canceled
		}
		if r.err != nil {
			s.resetRestore()
			switch {
			case errors.Is(r.err, journal.ErrBackupChanged):
				s.notice = a.tr("Backup or restore impact changed. Review the backup again.")
			case errors.Is(r.err, context.Canceled):
				s.notice = a.tr("Storage operation canceled")
			case errors.Is(r.err, context.DeadlineExceeded):
				s.notice = a.tr("Storage operation timed out")
			case r.kind == "preview":
				s.notice = a.tr("Backup validation failed. Nothing was restored.")
			case r.kind == "import":
				s.notice = "Import failed. Choose a readable NetScope JSON backup of up to 128 MiB and check free space."
			default:
				s.notice = r.err.Error()
			}
			if r.safety != "" {
				s.notice += " · " + a.tr("Safety backup") + " " + filepath.Base(r.safety)
				a.refreshBackups()
			}
			return true
		}
		if r.kind == "preview" {
			s.preview = r.preview
			s.confirm = true
			s.notice = ""
		} else if r.kind == "backup" || r.kind == "import" {
			if r.kind == "import" {
				s.notice = "Backup imported. Review the copy before restoring. Local data is unchanged."
			} else {
				s.notice = a.tr("Backup created") + ": " + filepath.Base(r.path)
			}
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
