package main

import (
	"context"

	"github.com/egoist/mygo"
	"netscope/internal/journal"
)

type fileSelection struct {
	paths []string
	err   error
}

func (a *workspace) chooseBackupFile() {
	opts := mygo.OpenDialogOptions{
		Parent:      mygo.FocusedWindow(),
		Title:       a.tr("Import backup"),
		ButtonLabel: a.tr("Import copy"),
		Message:     a.tr("Validate a JSON file and save a local copy without restoring."),
		Filters:     []mygo.FileFilter{{Name: "NetScope JSON", Extensions: []string{"json"}}},
	}
	a.requestBackupFile(func() ([]string, error) { return mygo.Dialog.Open(opts) })
}

func (a *workspace) requestBackupFile(open func() ([]string, error)) {
	if a.page != 14 || a.storageLocked() || a.dialogOpen() {
		return
	}
	// Each picker owns one buffered reply. Leaving Settings invalidates the
	// request, even if a subsequent picker is already open when it returns.
	result := make(chan fileSelection, 1)
	a.settings.fileResult = result
	a.settings.resetRestore()
	go func() {
		paths, err := open()
		result <- fileSelection{paths, err}
	}()
}

func (a *workspace) collectFileSelection() bool {
	s := &a.settings
	select {
	case got := <-s.fileResult:
		s.fileResult = nil
		if a.closing || a.page != 14 {
			return true
		}
		if got.err != nil || len(got.paths) > 1 {
			s.notice = "Could not select a backup file. Try again."
			return true
		}
		if len(got.paths) == 0 {
			return true
		}
		selected := got.paths[0]
		if a.startStorage("import", func(ctx context.Context, store *journal.Store) storageResult {
			path, err := store.ImportBackup(ctx, selected)
			return storageResult{path: path, err: err}
		}) {
			s.notice = "Checking backup…"
		} else {
			s.notice = "Local data is busy. Import the backup again when idle."
		}
		return true
	default:
		return false
	}
}
