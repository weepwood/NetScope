package main

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"netscope/internal/journal"
)

// All workspace mutations remain on the native main thread. The pulse is not
// tied to drawing frames, and at most one callback is outstanding.
func (a *workspace) service(now time.Time) bool {
	wasBusy := a.anyBusy()
	if a.running || a.tools.busy || a.advanced.busy || a.network.busy || a.sessions.busy || a.storageBusy() {
		a.lastTask = taskReceipt{}
	}
	changed := a.collectFileSelection()
	if a.collectStorage() {
		changed = true
	}
	a.collect()
	if result := a.tools.collect(); result != "" {
		a.receipt(a.tools.job, result)
	}
	if result := a.advanced.collect(); result != "" {
		a.receipt(a.advanced.page, result)
	}
	a.collectNetwork()
	a.collectSession()
	l := &a.library
	if l.db != nil && l.db.collect() {
		changed = true
	}
	if len(l.expiredSessionIDs) > 0 {
		a.expireArchivedSessions(l.expiredSessionIDs)
		l.expiredSessionIDs = nil
		changed = true
	}
	if l.store != nil && !a.storageBusy() && !l.reloading {
		if l.historyDisabled && l.scheduler.EnabledCount() > 0 {
			l.scheduler.PauseAll()
		}
		if l.scheduler.EnabledCount() > 0 || l.scheduler.Active() != 0 {
			if e := l.scheduler.Tick(now, l.tasks, a.manualBusy() || a.closing, func(r journal.Record) error { return l.save([]journal.Record{r}) }); e != nil {
				l.fail(e)
			}
		}
		if !a.closing && a.settings.fileResult == nil && now.After(l.nextPrune) && !a.anyBusy() && l.db != nil && l.db.Pending() == 0 {
			at := now
			l.nextPrune = now.Add(time.Hour)
			job := journalJob{kind: "prune history", timeout: 10 * time.Second, write: true, run: func(ctx context.Context, s *journal.Store) (any, error) {
				return s.PruneWithResult(ctx, at)
			}}
			job.apply = func(v any, e error) {
				if e != nil {
					l.fail(e)
					l.nextPrune = now.Add(5 * time.Minute)
					return
				}
				removed := v.(journal.PruneResult)
				if removed.Records > 0 {
					a.analysis.discardEvidence()
				}
				a.expireArchivedSessions(removed.SessionIDs)
			}
			if e := l.db.submitOrError(job); e != nil {
				l.fail(e)
				l.nextPrune = now.Add(5 * time.Minute)
			}
			changed = true
		}
		if !a.closing && l.dirty && !l.refreshPending && !now.Before(l.nextRefresh) && (a.page == 1 || a.page == 10) {
			l.refresh()
			changed = true
		}
	}
	return changed || wasBusy || a.anyBusy() || l.db != nil && l.db.Pending() > 0
}
func (a *workspace) startPulse(w *mygo.Window) func() {
	done := make(chan struct{})
	var once sync.Once
	go func() {
		timer := time.NewTicker(250 * time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case <-done:
				return
			case <-timer.C:
				// RunOnMain is synchronous in MyGo v0.11.1.
				mygo.RunOnMain(func() {
					select {
					case <-done:
						return
					default:
					}
					if !a.closing && a.service(time.Now()) {
						w.Invalidate()
					}
				})
			}
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}
func (a *workspace) shutdown() {
	if a.closing {
		return
	}
	a.closing = true
	a.settings.fileResult = nil
	a.library.scheduler.PauseAll()
	if a.storageBusy() {
		a.storage.cancel()
	}
	a.network.stop()
	a.sessions.stop()
	a.tools.stop()
	a.advanced.stop()
	if a.cancel != nil {
		a.cancel()
	}
	deadline := time.Now().Add(1500 * time.Millisecond)
	for {
		a.service(time.Now())
		if !a.anyBusy() || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Storage jobs use the same SQLite handle outside the serialized worker.
	// Do not close either handle until their cancellation result is collected.
	storageDeadline := time.Now().Add(16 * time.Second)
	for a.storageBusy() && time.Now().Before(storageDeadline) {
		a.service(time.Now())
		time.Sleep(10 * time.Millisecond)
	}
	// Database writes are already accepted user actions. Give the bounded
	// SQLite queue a separate graceful-drain window before canceling its worker.
	writeDeadline := time.Now().Add(10 * time.Second)
	for a.library.db != nil && a.library.db.WritesPending() > 0 && time.Now().Before(writeDeadline) {
		a.service(time.Now())
		time.Sleep(10 * time.Millisecond)
	}
	a.library.closeDB()
}
