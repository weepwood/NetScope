package main

import (
	"sync"
	"time"

	"github.com/egoist/mygo"
	"netscope/internal/journal"
)

// All workspace mutations remain on the native main thread. The pulse is not
// tied to drawing frames, and at most one callback is outstanding.
func (a *workspace) service(now time.Time) bool {
	wasBusy := a.anyBusy()
	changed := a.collectStorage()
	a.collect()
	a.tools.collect()
	a.advanced.collect()
	a.collectNetwork()
	a.collectSession()
	l := &a.library
	if l.store != nil && !a.storageBusy() {
		if l.scheduler.EnabledCount() > 0 || l.scheduler.Active() != 0 {
			if e := l.scheduler.Tick(now, l.tasks, a.manualBusy() || a.closing, func(r journal.Record) error { return l.save([]journal.Record{r}) }); e != nil {
				l.fail(e)
			}
		}
		if !a.closing && now.After(l.nextPrune) && !a.anyBusy() {
			ctx, cancel := dbContext()
			e := l.store.Prune(ctx, now)
			cancel()
			l.fail(e)
			l.nextPrune = now.Add(time.Hour)
			a.analysis.loaded = false
			a.sessions.loaded = false
			l.dirty = true
			changed = true
		}
		if !a.closing && l.dirty && !now.Before(l.nextRefresh) && (a.page == 1 || a.page == 10) {
			l.refresh()
			changed = true
		}
	}
	return changed || wasBusy || a.anyBusy()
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
}
