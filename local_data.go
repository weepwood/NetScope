package main

import (
	"context"
	"errors"

	"netscope/internal/journal"
)

// Open failures must not turn on the in-memory history when we cannot
// determine the user's saved preferences.
func (a *workspace) openLocalData(dir string) {
	a.dataDir = dir
	store, err := journal.Open(dir)
	var prefs journal.Preferences
	if err == nil {
		a.library.init(store)
		ctx, cancel := dbContext()
		defer cancel()
		prefs, err = store.Preferences(ctx)
	}
	a.loadPreferences(prefs, err)
}

func (a *workspace) closeLocalData() {
	a.library.closeDB()
	if a.library.store != nil {
		a.library.store.Close()
	}
}

func (a *workspace) loadPreferences(p journal.Preferences, err error) {
	if err != nil {
		a.library.fail(err)
		p = journal.DefaultPreferences()
		p.SaveHistory = false
	}
	a.prefs = p
	a.applyPreferences()
}

func (a *workspace) reloadLocalData(store *journal.Store, done func(error)) {
	a.library.closeDB()
	// Block new writes until the privacy setting has been read. Never copy
	// session-only reports into the newly attached database.
	a.library = libraryState{reloading: true, historyDisabled: true}
	a.history = nil
	s := &a.settings
	s.resetRestore()
	s.showCheck = false
	s.backupsLoaded, s.loadingBackups = false, false
	a.library.initAsync(store, func(p journal.Preferences, err error) {
		a.library.reloading = false
		a.loadPreferences(p, err)
		a.discardSettings()
		a.refreshBackups()
		done(err)
	})
}

func (a *workspace) retryLocalData() {
	dir := a.dataDir
	if dir == "" || a.library.store != nil || a.page != 14 || a.settingsChanged() {
		return
	}
	if a.startStorage("reopen", func(ctx context.Context, _ *journal.Store) storageResult {
		store, err := journal.OpenContext(ctx, dir)
		return storageResult{opened: store, err: err}
	}) {
		a.settings.notice = "Opening local database…"
	}
}

func (a *workspace) checkLocalData() {
	if a.page != 14 || a.settings.confirm {
		return
	}
	if a.startStorage("check", func(ctx context.Context, store *journal.Store) storageResult {
		v, err := store.CheckStorage(ctx)
		return storageResult{check: v, err: err}
	}) {
		a.settings.showCheck = false
		a.settings.notice = "Checking local storage…"
	}
}

func (a *workspace) finishLocalCheck(r storageResult, canceling bool) {
	s := &a.settings
	if canceling || errors.Is(r.err, context.Canceled) {
		s.notice = "Storage operation canceled"
		return
	}
	if r.err != nil {
		a.library.fail(r.err)
		s.notice = "Unable to read local data. No repair was attempted."
		if errors.Is(r.err, context.DeadlineExceeded) {
			s.notice = "Storage operation timed out"
		}
		return
	}
	if r.kind == "reopen" {
		a.analysis.discardEvidence()
		a.sessions.archive.discard()
		a.reloadLocalData(r.opened, func(err error) {
			s.notice = "Local database reopened. Saved settings loaded."
			if err != nil {
				s.notice = "Settings unavailable. History remains off."
			}
		})
		return
	}
	s.check = r.check
	s.showCheck = a.page == 14
	s.notice = ""
	a.library.problem = ""
	a.library.dirty = true
}
