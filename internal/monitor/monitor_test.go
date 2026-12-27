package monitor

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"netscope/internal/journal"
)

func task(kind, target string) journal.Task {
	return journal.Task{ID: 1, Name: "local", Kind: kind, Target: target, IntervalSec: 30, SlowMS: 1000}
}
func TestValidation(t *testing.T) {
	for _, v := range []journal.Task{task("TCP", "localhost:443"), task("TCP", "[::1]:443"), task("HTTP", "https://example.test/health")} {
		if _, e := Validate(v); e != nil {
			t.Fatal(e)
		}
	}
	for _, v := range []journal.Task{task("TCP", "localhost:0"), task("TCP", "http://localhost:80"), task("HTTP", "https://user:pass@localhost/health"), task("HTTP", "http://localhost/?token=secret"), task("HTTP", "https://localhost/#x"), task("DNS", "localhost")} {
		if _, e := Validate(v); e == nil {
			t.Fatal("accepted", v)
		}
	}
}
func TestRealTCPAndHTTP(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	target := l.Addr().String()
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			c.Close()
		}
	}()
	r := Observe(context.Background(), task("TCP", target))
	if r.State != "OK" || r.LatencyMS == nil || r.Success != 1 {
		t.Fatal(r)
	}
	l.Close()
	r = Observe(context.Background(), task("TCP", target))
	if r.State != "Failed" || r.LatencyMS != nil {
		t.Fatal(r)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			w.WriteHeader(503)
		} else {
			io.WriteString(w, "ok")
		}
	}))
	defer s.Close()
	r = Observe(context.Background(), task("HTTP", s.URL+"/health"))
	if r.State != "OK" || r.HTTPStatus != 200 || r.Target != s.URL {
		t.Fatal(r)
	}
	r = Observe(context.Background(), task("HTTP", s.URL+"/bad"))
	if r.State != "Failed" || r.HTTPStatus != 503 {
		t.Fatal(r)
	}
}
func TestSchedulerOptInBackoffAndNoCatchup(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := l.Addr().String()
	l.Close()
	tsk := task("TCP", addr)
	var s Scheduler
	now := time.Now()
	var rows []journal.Record
	save := func(r journal.Record) error { rows = append(rows, r); return nil }
	if e = s.Tick(now, []journal.Task{tsk}, false, save); e != nil || s.Active() != 0 {
		t.Fatal("auto-start", e)
	}
	s.Resume(tsk, now)
	if e = s.Tick(now, []journal.Task{tsk}, true, save); e != nil || s.Active() != 0 {
		t.Fatal("manual task not respected", e)
	}
	if e = s.Tick(now, []journal.Task{tsk}, false, save); e != nil || s.Active() != 1 {
		t.Fatal("not started", e)
	}
	wait := time.Now().Add(2 * time.Second)
	for s.Active() != 0 && time.Now().Before(wait) {
		time.Sleep(5 * time.Millisecond)
		if e = s.Tick(now, []journal.Task{tsk}, false, save); e != nil {
			t.Fatal(e)
		}
	}
	if len(rows) != 1 || rows[0].State != "Failed" {
		t.Fatal(rows)
	}
	due, ok := s.Next(1)
	if !ok || !due.Equal(now.Add(60*time.Second)) {
		t.Fatal(due)
	}
	if e = s.Tick(now.Add(59*time.Second), []journal.Task{tsk}, false, save); e != nil || s.Active() != 0 {
		t.Fatal("early retry", e)
	}
	s.PauseAll()
	if s.EnabledCount() != 0 {
		t.Fatal("not paused")
	}
}
func TestPauseCancelsInFlight(t *testing.T) {
	started := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { started <- struct{}{}; <-r.Context().Done() }))
	defer srv.Close()
	tsk := task("HTTP", srv.URL)
	var s Scheduler
	now := time.Now()
	var r journal.Record
	save := func(v journal.Record) error { r = v; return nil }
	s.Resume(tsk, now)
	if e := s.Tick(now, []journal.Task{tsk}, false, save); e != nil {
		t.Fatal(e)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("not started")
	}
	s.Pause(1)
	s.Resume(tsk, now)
	if s.Enabled(1) {
		t.Fatal("resumed during cancellation")
	}
	until := time.Now().Add(2 * time.Second)
	for s.Active() != 0 && time.Now().Before(until) {
		time.Sleep(5 * time.Millisecond)
		if e := s.Tick(now, []journal.Task{tsk}, false, save); e != nil {
			t.Fatal(e)
		}
	}
	if s.Active() != 0 || s.EnabledCount() != 0 || r.State != "Canceled" || !strings.Contains(r.Note, "Canceled") {
		t.Fatal(r, s.Active())
	}
}

func TestTickYieldsAfterSubmittingObservation(t *testing.T) {
	now := time.Now()
	prev := journal.Task{ID: 1, IntervalSec: 60}
	next := journal.Task{ID: 2, IntervalSec: 60}
	var s Scheduler
	s.Resume(prev, now)
	s.Resume(next, now)
	s.active = prev.ID
	s.done = make(chan result, 1)
	s.done <- result{task: prev, record: journal.Record{TaskID: prev.ID, State: "OK"}}
	defer s.PauseAll()
	writes := 0
	err := s.Tick(now, []journal.Task{prev, next}, false, func(journal.Record) error { writes++; return nil })
	if err != nil || writes != 1 || s.Active() != 0 || !s.Enabled(next.ID) {
		t.Fatalf("expected a new tick before scheduling the next task, active=%d writes=%d err=%v", s.Active(), writes, err)
	}
}
