package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/diagnostic"
	"netscope/internal/journal"
	"netscope/internal/network"
	"netscope/internal/protocol"
)

func TestDiagnosticCancellationAndCrossPageReceipt(t *testing.T) {
	for _, state := range []string{"OK", "Canceled"} {
		count := 0
		a := &workspace{page: 2, running: true, cancel: func() { count++ }, done: make(chan diagnostic.Report, 1)}
		tt := ui.NewTester(a.view, 800, 560)
		if err := tt.Click("Cancel diagnostic"); err != nil {
			t.Fatal(err)
		}
		a.cancelDiagnostic()
		if count != 1 || !a.canceling || !tt.HasText("Canceling…") {
			t.Fatal(count, tt.Texts())
		}
		a.done <- diagnostic.Report{StatusCode: 204, Target: "https://private.fixture.test", Steps: []diagnostic.Step{{Name: "HTTP", State: state}}}
		tt.Frame()
		want := "Task finished"
		if state == "Canceled" {
			want = "Task canceled"
		}
		if a.lastTask.label != want || a.canceling || a.running || !tt.HasText(want) || tt.HasText("private.fixture.test") {
			t.Fatal(a.lastTask, tt.Texts())
		}
		if state == "Canceled" {
			captureAdvanced(t, tt, "p14-activity-en")
			if err := tt.Click("Dismiss"); err != nil || a.page != 2 {
				t.Fatal(err, a.page)
			}
		} else if err := tt.Click("View result"); err != nil || a.page != 0 || a.report == nil {
			t.Fatal(err, a.page)
		}
		if a.lastTask.label != "" || a.anyBusy() {
			t.Fatal("receipt did not clear")
		}
	}
}

func TestTaskResultTracksTheWorkerNotTheCancelClick(t *testing.T) {
	a := &workspace{page: 1}
	a.tools = toolState{job: 4, busy: true, events: make(chan toolEvent, 1)}
	a.tools.events <- toolEvent{finished: true, err: context.Canceled}
	a.service(time.Now())
	if a.lastTask != (taskReceipt{4, "Task canceled"}) {
		t.Fatal(a.lastTask)
	}
	a.network = networkState{page: 12, busy: true, events: make(chan networkEvent, 2)}
	a.service(time.Now())
	if a.lastTask.label != "" {
		t.Fatal("stale task")
	}
	a.network.events <- networkEvent{transfer: &network.TransferReport{State: "Canceled"}}
	a.network.events <- networkEvent{done: true}
	a.service(time.Now())
	if a.lastTask != (taskReceipt{12, "Task canceled"}) {
		t.Fatal(a.lastTask)
	}
	a.advanced = advancedState{page: 5, busy: true, events: make(chan advancedEvent, 2)}
	a.advanced.events <- advancedEvent{report: &protocol.Report{State: "Complete"}}
	a.advanced.events <- advancedEvent{finished: true, err: errors.New("private detail")}
	a.service(time.Now())
	if a.lastTask != (taskReceipt{5, "Task stopped with an error"}) {
		t.Fatal(a.lastTask)
	}
	a.navigate(5)
	a.receipt(5, "Task finished")
	if a.lastTask.label != "" {
		t.Fatal("receipt shown over the result")
	}
}

func TestStorageReceiptWaitsForDBAndLeavesThePathOnOwnerPage(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 2
	done := make(chan storageResult, 1)
	a.storage = storageJob{kind: "export", done: done, canceling: true}
	done <- storageResult{kind: "export", count: 1, path: "private-test.csv"}
	a.service(time.Now())
	if a.lastTask != (taskReceipt{1, "Task finished"}) || a.library.exportPath != "private-test.csv" {
		t.Fatal(a.lastTask)
	}
	release := make(chan struct{})
	if !a.library.db.submit(journalJob{kind: "pending", write: true, run: func(ctx context.Context, _ *journal.Store) (any, error) {
		select {
		case <-release:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}) {
		t.Fatal("submit")
	}
	if a.activity().label != "Saving local changes…" {
		t.Fatal("receipt obscures pending write")
	}
	close(release)
	waitDB(t, a)
	tt := ui.NewTester(a.view, 800, 560)
	if tt.HasText("private-test.csv") || !tt.HasText("View result") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("View result"); err != nil || !tt.HasText("private-test.csv") {
		t.Fatal(err, tt.Texts())
	}
}
