package monitor

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"netscope/internal/diagnostic"
	"netscope/internal/journal"
	"netscope/internal/probe"
)

func Validate(t journal.Task) (journal.Task, error) {
	t.Name = strings.TrimSpace(t.Name)
	t.Target = strings.TrimSpace(t.Target)
	if t.Name == "" || len(t.Name) > 80 || strings.ContainsAny(t.Name, "\r\n\x00") {
		return t, fmt.Errorf("enter a name (1–80 bytes)")
	}
	if t.IntervalSec < 30 || t.IntervalSec > 3600 || t.SlowMS < 100 || t.SlowMS > 10000 {
		return t, fmt.Errorf("interval 30–3600 s; slow threshold 100–10000 ms")
	}
	if len(t.Target) > 1024 {
		return t, fmt.Errorf("target too long")
	}
	switch t.Kind {
	case "TCP":
		host, port, e := net.SplitHostPort(t.Target)
		if e != nil {
			return t, fmt.Errorf("TCP target must be host:port; bracket IPv6")
		}
		host, e = probe.Host(host)
		if e != nil {
			return t, e
		}
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return t, fmt.Errorf("invalid TCP port")
		}
		t.Target = net.JoinHostPort(host, strconv.Itoa(n))
	case "HTTP":
		u, e := url.Parse(t.Target)
		if e != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(t.Target, "#\r\n\x00") {
			return t, fmt.Errorf("HTTP(S) URL without query, credentials or fragment required")
		}
		parsed, e := diagnostic.Parse(t.Target)
		if e != nil {
			return t, e
		}
		t.Target = parsed.URL.String()
	default:
		return t, fmt.Errorf("unknown monitor kind")
	}
	return t, nil
}
func Observe(ctx context.Context, t journal.Task) journal.Record {
	r := journal.Record{At: time.Now(), Kind: "Monitor " + t.Kind, Target: t.Target, Route: "Direct", State: "Failed", TaskID: t.ID, Attempts: 1}
	t, e := Validate(t)
	if e != nil {
		r.State = "Unavailable"
		r.Attempts = 0
		r.Note = "Invalid task definition"
		return r
	}
	if t.Kind == "TCP" {
		start := time.Now()
		c, e := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", t.Target)
		if e == nil {
			r.LatencyMS = journal.MS(time.Since(start))
			c.Close()
			r.State = "OK"
			r.Success = 1
			r.Note = "TCP handshake"
		} else {
			r.Note = "TCP connection failed"
			if ctx.Err() != nil || isTimeout(e) {
				r.Note = "Connection deadline reached"
			}
		}
	} else {
		parsed, _ := diagnostic.Parse(t.Target)
		v := (diagnostic.Engine{Timeout: 8 * time.Second}).Run(ctx, parsed, diagnostic.Auto)
		r.Target = v.Target
		r.HTTPStatus = v.StatusCode
		if v.StatusCode >= 200 && v.StatusCode < 400 {
			r.State = "OK"
			r.Success = 1
			r.LatencyMS = journal.MS(v.Total)
			r.Note = "HTTP headers received (2xx/3xx; no redirect)"
		} else {
			r.Note = "HTTP monitor failed"
			if v.StatusCode > 0 {
				r.Note = "HTTP status outside 200–399"
			}
			for _, s := range v.Steps {
				if s.State == "Failed" || s.State == "Timeout" {
					r.Note = s.Name + " " + s.State
					break
				}
			}
		}
	}
	if ctx.Err() == context.Canceled {
		r.State = "Canceled"
		r.Success = 0
		r.Attempts = 0
		r.LatencyMS = nil
		r.Note = "Canceled"
	}
	return r
}
func isTimeout(e error) bool { n, ok := e.(net.Error); return ok && n.Timeout() }

type slot struct {
	due      time.Time
	failures int
}
type result struct {
	task   journal.Task
	record journal.Record
}

// Scheduler is owned by the UI thread. Worker receives an immutable task snapshot.
// No task is enabled by construction or restored automatically.
type Scheduler struct {
	slots  map[int64]slot
	active int64
	cancel context.CancelFunc
	done   chan result
}

func (s *Scheduler) Enabled(id int64) bool { _, ok := s.slots[id]; return ok }
func (s *Scheduler) Active() int64         { return s.active }
func (s *Scheduler) EnabledCount() int     { return len(s.slots) }
func (s *Scheduler) Resume(t journal.Task, now time.Time) {
	if s.slots == nil {
		s.slots = make(map[int64]slot)
	}
	if !s.Enabled(t.ID) && s.active != t.ID {
		s.slots[t.ID] = slot{due: now}
	}
}
func (s *Scheduler) Pause(id int64) {
	delete(s.slots, id)
	if s.active == id && s.cancel != nil {
		s.cancel()
	}
}
func (s *Scheduler) PauseAll() {
	for id := range s.slots {
		s.Pause(id)
	}
}
func (s *Scheduler) Next(id int64) (time.Time, bool) { v, ok := s.slots[id]; return v.due, ok }

// Tick collects completed work before selecting the earliest due monitor.
// A missed interval is not replayed; backoff is bounded at four intervals.
func (s *Scheduler) Tick(now time.Time, tasks []journal.Task, manualBusy bool, save func(journal.Record) error) error {
	if s.active != 0 {
		select {
		case v := <-s.done:
			s.active = 0
			s.cancel = nil
			s.done = nil
			if x, ok := s.slots[v.task.ID]; ok {
				if v.record.State == "Failed" {
					x.failures = min(x.failures+1, 2)
				} else if v.record.State == "OK" {
					x.failures = 0
				}
				factor := 1 << x.failures
				x.due = now.Add(time.Duration(v.task.IntervalSec*factor) * time.Second)
				s.slots[v.task.ID] = x
			}
			if e := save(v.record); e != nil {
				s.PauseAll()
				return e
			}
			// Admission to the SQLite queue is not a commit. Let the next
			// pulse recheck pending writes before starting another task.
			return nil
		default:
			return nil
		}
	}
	if manualBusy {
		return nil
	}
	var choice journal.Task
	var earliest time.Time
	for _, t := range tasks {
		x, ok := s.slots[t.ID]
		if !ok || x.due.After(now) {
			continue
		}
		if choice.ID == 0 || x.due.Before(earliest) {
			choice = t
			earliest = x.due
		}
	}
	if choice.ID == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	ch := make(chan result, 1)
	s.active = choice.ID
	s.cancel = cancel
	s.done = ch
	go func() { defer cancel(); ch <- result{choice, Observe(ctx, choice)} }()
	return nil
}
