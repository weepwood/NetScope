package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func TestServiceDelayHonorsOnlyScheduledWork(t *testing.T) {
	a := libraryWorkspace(t)
	l := &a.library
	now := time.Now()
	if a.service(now) || a.serviceDelay(now) != idlePoll {
		t.Fatal("idle home should not redraw or refresh history")
	}
	l.nextPrune = now.Add(12 * time.Second)
	if d := a.serviceDelay(now); d != 12*time.Second {
		t.Fatal(d)
	}
	l.tasks = []journal.Task{{ID: 40}, {ID: 72}}
	l.scheduler.Resume(l.tasks[0], now.Add(15*time.Second))
	l.scheduler.Resume(l.tasks[1], now.Add(4*time.Second))
	if d := a.serviceDelay(now); d != 4*time.Second {
		t.Fatal("did not respect the next scheduled event", d)
	}
	l.scheduler.PauseAll()
	a.page = 1
	l.dirty = true
	l.nextRefresh = now.Add(time.Second)
	if d := a.serviceDelay(now); d != time.Second {
		t.Fatal("did not respect refresh backoff", d)
	}
	l.refresh()
	if d := a.serviceDelay(now); d != dataPoll {
		t.Fatal(d)
	}
	waitDB(t, a)
	a.running = true
	if d := a.serviceDelay(now); d != activePoll {
		t.Fatal("active work would wait for maintenance", d)
	}
	a.running = false
	a.settings.fileResult = make(chan fileSelection, 1)
	if d := a.serviceDelay(now); d != activePoll {
		t.Fatal("selection would wait for maintenance", d)
	}
	a.settings.fileResult = nil
}

func TestFrameWakesIdlePulseForNewWorkOnce(t *testing.T) {
	a := libraryWorkspace(t)
	// Startup loads a current snapshot. A completed write on another page
	// invalidates it, but should not wake the home view just to refresh it.
	if err := a.library.save([]journal.Record{{Kind: "TCP", Target: "fixture.test", State: "OK"}}); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	if !a.library.dirty || a.library.history.Total != 0 {
		t.Fatal("expected a pending history refresh")
	}
	a.nativePulse = true
	a.pulseWake = make(chan struct{}, 1)
	a.pulseDue = time.Now().Add(idlePoll)
	tt := ui.NewTester(a.view, 1050, 720)
	if len(a.pulseWake) != 0 {
		t.Fatal("idle frame caused a wakeup")
	}
	if err := tt.Click("Review history"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.pulseWake) != 1 {
		t.Fatal("history navigation did not interrupt the idle timer")
	}
	<-a.pulseWake
	if !a.service(time.Now()) {
		t.Fatal("expected history read")
	}
	waitDB(t, a)
	if a.library.dirty || a.library.history.Total != 1 {
		t.Fatal("the deferred record was not loaded")
	}
	a.pulseDue = time.Now().Add(idlePoll)
	tt.Frame()
	if len(a.pulseWake) != 0 {
		t.Fatal("completed read kept waking idle service")
	}
	a.closing = true
	a.running = true
	a.wakeForWork(time.Now())
	if len(a.pulseWake) != 0 {
		t.Fatal("closing workspace requested another service call")
	}
	a.running = false
}
