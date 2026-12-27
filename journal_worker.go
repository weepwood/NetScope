package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"netscope/internal/journal"
)

const journalQueueLimit = 32

type journalJob struct {
	kind    string
	timeout time.Duration
	write   bool
	run     func(context.Context, *journal.Store) (any, error)
	apply   func(any, error)
}
type journalResult struct {
	job   journalJob
	value any
	err   error
}

// journalWorker serializes SQLite access away from the native UI thread.
// Result callbacks are only invoked by collect on the UI thread.
type journalWorker struct {
	store   *journal.Store
	onWrite func() // UI thread only, invalidates reviews before applying the result
	jobs    chan journalJob
	results chan journalResult
	stop    chan struct{}
	done    chan struct{}

	mu            sync.Mutex
	started       bool
	closed        bool
	currentCancel context.CancelFunc
	pending       int
	writes        int
}

func newJournalWorker(store *journal.Store) *journalWorker {
	return &journalWorker{store: store, jobs: make(chan journalJob, journalQueueLimit), results: make(chan journalResult, journalQueueLimit), stop: make(chan struct{}), done: make(chan struct{})}
}
func (w *journalWorker) submit(job journalJob) bool {
	if w == nil || w.store == nil || job.run == nil {
		return false
	}
	if job.timeout <= 0 {
		job.timeout = 4 * time.Second
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.pending >= journalQueueLimit {
		return false
	}
	if !w.started {
		w.started = true
		go w.loop()
	}
	select {
	case w.jobs <- job:
		w.pending++
		if job.write {
			w.writes++
		}
		return true
	default:
		return false
	}
}
func (w *journalWorker) loop() {
	defer close(w.done)
	for {
		select {
		case <-w.stop:
			return
		default:
		}
		select {
		case <-w.stop:
			return
		case job := <-w.jobs:
			w.mu.Lock()
			if w.closed {
				w.mu.Unlock()
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), job.timeout)
			w.currentCancel = cancel
			w.mu.Unlock()
			value, err := runJournalJob(job, ctx, w.store)
			cancel()
			w.mu.Lock()
			w.currentCancel = nil
			w.mu.Unlock()
			select {
			case w.results <- journalResult{job: job, value: value, err: err}:
			case <-w.stop:
				return
			}
		}
	}
}
func runJournalJob(job journalJob, ctx context.Context, store *journal.Store) (value any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = errors.New("local database worker recovered from a task panic")
		}
	}()
	return job.run(ctx, store)
}
func (w *journalWorker) collect() bool {
	if w == nil {
		return false
	}
	changed := false
	for {
		select {
		case r := <-w.results:
			w.mu.Lock()
			if w.pending > 0 {
				w.pending--
			}
			if r.job.write && w.writes > 0 {
				w.writes--
			}
			w.mu.Unlock()
			if r.job.write && w.onWrite != nil {
				w.onWrite()
			}
			if r.job.apply != nil {
				r.job.apply(r.value, r.err)
			}
			changed = true
		default:
			return changed
		}
	}
}
func (w *journalWorker) Pending() int {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.pending
}
func (w *journalWorker) WritesPending() int {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writes
}
func (w *journalWorker) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	cancel := w.currentCancel
	started := w.started
	close(w.stop)
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if started {
		<-w.done
	}
	w.mu.Lock()
	w.pending = 0
	w.writes = 0
	w.mu.Unlock()
}
func (w *journalWorker) submitOrError(job journalJob) error {
	if !w.submit(job) {
		return errors.New("local database queue is busy or closed")
	}
	return nil
}
