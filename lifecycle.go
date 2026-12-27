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
	if !a.closing && a.network.collectAddresses() {
		changed = true
	}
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
	return changed || wasBusy || a.anyBusy()
}

const (
	activePoll = 250 * time.Millisecond
	dataPoll   = 75 * time.Millisecond
	idlePoll   = 30 * time.Second
)

// Idle windows only need scheduled work and an occasional clock check.
// No UI timer is necessary for hourly maintenance or minimized windows.
func (a *workspace) serviceDelay(now time.Time) time.Duration {
	l := &a.library
	if l.db.Pending() > 0 {
		return dataPoll
	}
	if a.anyBusy() || a.settings.fileResult != nil || a.network.pending != nil {
		return activePoll
	}
	if l.store == nil {
		return idlePoll
	}
	delay := min(idlePoll, l.nextPrune.Sub(now))
	if l.dirty && !l.refreshPending && (a.page == 1 || a.page == 10) {
		delay = min(delay, l.nextRefresh.Sub(now))
	}
	if l.scheduler.EnabledCount() > 0 {
		for _, task := range l.tasks {
			if due, ok := l.scheduler.Next(task.ID); ok {
				delay = min(delay, due.Sub(now))
			}
		}
	}
	return max(20*time.Millisecond, delay)
}

// Native actions originate in view(). Shorten a previously scheduled idle
// wait without queueing one service call per frame. Both fields belong to
// the UI thread; the timer goroutine only owns the captured channel.
func (a *workspace) wakeForWork(now time.Time) {
	if a.closing || a.pulseWake == nil || !now.Before(a.pulseDue) {
		return
	}
	when := now.Add(a.serviceDelay(now))
	if !when.Before(a.pulseDue.Add(-time.Millisecond)) {
		return
	}
	select {
	case a.pulseWake <- struct{}{}:
	default:
	}
}

func (a *workspace) startPulse(w *mygo.Window) func() {
	done := make(chan struct{})
	wake := make(chan struct{}, 1)
	a.pulseWake = wake
	var once sync.Once
	go func() {
		timer := time.NewTimer(0)
		defer timer.Stop()
		for {
			select {
			case <-done:
				return
			case <-wake:
			case <-timer.C:
			}
			// RunOnMain is synchronous. A dropped callback after quit
			// leaves delay at zero, so the timer cannot outlive the app.
			var delay time.Duration
			mygo.RunOnMain(func() {
				select {
				case <-done:
					return
				default:
				}
				if a.closing {
					return
				}
				changed := a.service(time.Now())
				now := time.Now()
				delay = a.serviceDelay(now)
				a.pulseDue = now.Add(delay)
				if changed {
					w.Invalidate()
				}
			})
			if delay <= 0 {
				return
			}
			timer.Reset(delay)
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
	a.network.localAddressView = localAddressView{}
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
