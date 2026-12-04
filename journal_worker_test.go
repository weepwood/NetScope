package main

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"netscope/internal/journal"
)

func TestJournalWorkerAppliesOnlyOnUICollection(t *testing.T) {
	store, e := journal.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	w := newJournalWorker(store)
	defer w.Close()
	var applied atomic.Bool
	if e = w.submitOrError(journalJob{kind: "fixture read", run: func(context.Context, *journal.Store) (any, error) { return 42, nil }, apply: func(v any, e error) {
		if e != nil || v.(int) != 42 {
			t.Errorf("%v %v", v, e)
		}
		applied.Store(true)
	}}); e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(time.Second)
	for w.Pending() > 0 && time.Now().Before(deadline) {
		if len(w.results) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if applied.Load() {
		t.Fatal("result callback ran on worker thread")
	}
	if !w.collect() || !applied.Load() || w.Pending() != 0 {
		t.Fatal("UI collection did not apply result")
	}
}
func TestJournalWorkerSerializesAndBoundsQueue(t *testing.T) {
	store, e := journal.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	w := newJournalWorker(store)
	started := make(chan struct{})
	release := make(chan struct{})
	first := journalJob{kind: "blocked", run: func(ctx context.Context, _ *journal.Store) (any, error) {
		close(started)
		select {
		case <-release:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
	if !w.submit(first) {
		t.Fatal("first job rejected")
	}
	<-started
	for i := 1; i < journalQueueLimit; i++ {
		if !w.submit(journalJob{kind: "queued", run: func(context.Context, *journal.Store) (any, error) { return nil, nil }}) {
			t.Fatalf("queue rejected job %d", i)
		}
	}
	if w.Pending() != journalQueueLimit {
		t.Fatal(w.Pending())
	}
	if w.submit(journalJob{kind: "overflow", run: func(context.Context, *journal.Store) (any, error) { return nil, nil }}) {
		t.Fatal("unbounded queue accepted overflow")
	}
	if w.WritesPending() != 0 {
		t.Fatal("read-only jobs counted as writes")
	}
	w.Close()
	_ = store.Close()
	if w.Pending() != 0 {
		t.Fatal(w.Pending())
	}
}
func TestJournalWorkerCloseCancelsActiveJob(t *testing.T) {
	store, e := journal.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	w := newJournalWorker(store)
	started := make(chan struct{})
	finished := make(chan struct{})
	w.submit(journalJob{kind: "cancel", timeout: time.Hour, run: func(ctx context.Context, _ *journal.Store) (any, error) {
		close(started)
		<-ctx.Done()
		close(finished)
		return nil, ctx.Err()
	}})
	<-started
	done := make(chan struct{})
	go func() { w.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Close did not cancel active database job")
	}
	select {
	case <-finished:
	default:
		t.Fatal("active job did not observe cancellation")
	}
	_ = store.Close()
}
func TestJournalWorkerWriteAccountingAndFIFO(t *testing.T) {
	store, e := journal.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	w := newJournalWorker(store)
	defer w.Close()
	var mu sync.Mutex
	order := []int{}
	for i := 0; i < 8; i++ {
		n := i
		if !w.submit(journalJob{kind: "ordered", write: n%2 == 0, run: func(context.Context, *journal.Store) (any, error) {
			mu.Lock()
			order = append(order, n)
			mu.Unlock()
			return nil, nil
		}}) {
			t.Fatal("submit")
		}
	}
	deadline := time.Now().Add(time.Second)
	for w.Pending() > 0 && time.Now().Before(deadline) {
		w.collect()
		time.Sleep(time.Millisecond)
	}
	w.collect()
	mu.Lock()
	defer mu.Unlock()
	if len(order) != 8 {
		t.Fatal(order)
	}
	for i, n := range order {
		if i != n {
			t.Fatalf("non-FIFO order: %v", order)
		}
	}
	if w.WritesPending() != 0 {
		t.Fatal(w.WritesPending())
	}
}

func TestJournalWorkerCloseNeverStartsQueuedTasks(t *testing.T) {
	store, e := journal.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	w := newJournalWorker(store)
	started := make(chan struct{})
	ran := atomic.Bool{}
	w.submit(journalJob{kind: "active", run: func(ctx context.Context, _ *journal.Store) (any, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	<-started
	w.submit(journalJob{kind: "queued", run: func(context.Context, *journal.Store) (any, error) { ran.Store(true); return nil, nil }})
	w.Close()
	_ = store.Close()
	if ran.Load() {
		t.Fatal("queued database task started during shutdown")
	}
}

func TestShutdownWaitsForStorageBeforeClosingDatabaseWorker(t *testing.T) {
	a := libraryWorkspace(t)
	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	done := make(chan storageResult, 1)
	a.storage = storageJob{kind: "fixture storage", cancel: cancel, done: done}
	go func() { <-ctx.Done(); <-release; done <- storageResult{kind: "fixture storage"} }()
	finished := make(chan struct{})
	go func() { a.shutdown(); close(finished) }()
	time.Sleep(1600 * time.Millisecond)
	a.library.db.mu.Lock()
	closed := a.library.db.closed
	a.library.db.mu.Unlock()
	if closed {
		t.Fatal("database worker closed while storage job still owns the store")
	}
	close(release)
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not finish after storage result")
	}
	a.library.db.mu.Lock()
	closed = a.library.db.closed
	a.library.db.mu.Unlock()
	if !closed {
		t.Fatal("database worker remained open after shutdown")
	}
}
