package protocol

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRealBodyReadTiming(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f := w.(http.Flusher)
		io.WriteString(w, "private-first")
		f.Flush()
		time.Sleep(80 * time.Millisecond)
		io.WriteString(w, "private-second")
		f.Flush()
		time.Sleep(80 * time.Millisecond)
	}))
	defer s.Close()
	r := run(t, Engine{}, Config{Mode: HTTP, Target: s.URL, Timeout: 2 * time.Second})[0]
	if r.State != "Complete" || r.Started.IsZero() || r.Reads.Count < 2 || r.Reads.MaxGap < 40*time.Millisecond || r.Reads.Tail < 40*time.Millisecond || r.Reads.Last > r.Total || r.Reads.First > r.Reads.Last {
		t.Fatalf("%+v", r)
	}
	if strings.Contains(r.Text(), "private-first") || strings.Contains(r.Text(), "private-second") {
		t.Fatal("payload leaked")
	}
	var n int
	for _, v := range r.Reads.Samples {
		n += v.Bytes
	}
	if int64(n) != r.Bytes {
		t.Fatal(n, r.Bytes)
	}
}
func TestSSEReadsVsCompleteEvents(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		io.WriteString(w, ": comment\n\n")
		f.Flush()
		time.Sleep(60 * time.Millisecond)
		io.WriteString(w, "data: private-fragment\n")
		f.Flush()
		time.Sleep(60 * time.Millisecond)
		io.WriteString(w, "\ndata: y\n\n")
		f.Flush()
		time.Sleep(60 * time.Millisecond)
	}))
	defer s.Close()
	r := run(t, Engine{}, Config{Mode: SSE, Target: s.URL, Timeout: 2 * time.Second})[0]
	if len(r.Events) != 2 || r.Reads.Count < 3 || r.Events[0].At-r.Reads.First < 60*time.Millisecond || r.Reads.MaxGap < 30*time.Millisecond || r.Reads.Tail < 30*time.Millisecond {
		t.Fatalf("%+v", r)
	}
	if strings.Contains(r.Text(), "private-fragment") || strings.Contains(r.Text(), "comment") {
		t.Fatal("payload leaked")
	}
}
func TestSSEEmptyAndTimeoutReadEvidence(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, ": heartbeat\n\n")
		w.(http.Flusher).Flush()
		if r.URL.Path == "/hold" {
			<-r.Context().Done()
		}
	}))
	defer s.Close()
	r := run(t, Engine{}, Config{Mode: SSE, Target: s.URL})[0]
	if r.State != "Partial" || len(r.Events) != 0 || r.Reads.Count == 0 || !r.BodyComplete {
		t.Fatal(r)
	}
	r = run(t, Engine{}, Config{Mode: SSE, Target: s.URL + "/hold", Timeout: 120 * time.Millisecond})[0]
	if r.State != "Timeout" || r.Reads.Count == 0 || r.Reads.Tail < 40*time.Millisecond || len(r.Events) != 0 {
		t.Fatal(r)
	}
}

type byteReader struct{ remaining int }

func (r *byteReader) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	r.remaining--
	p[0] = 'x'
	return 1, nil
}
func TestReadSampleBound(t *testing.T) {
	r := &timingReader{r: &byteReader{remaining: 100}, start: time.Now()}
	n, e := io.Copy(io.Discard, r)
	v := r.finish()
	if e != nil || n != 100 || v.Count != 100 || len(v.Samples) != MaxReadSamples || v.Samples[63].Index != 64 || v.Last < v.Samples[63].At {
		t.Fatal(n, e, v)
	}
}
func TestRealProxyPairTimingEvidence(t *testing.T) {
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "private-body") }))
	defer target.Close()
	proxy := tunnel(t, target, false)
	defer proxy.Close()
	var reports []Report
	e := trust(target).Run(context.Background(), Config{Mode: HTTP, Target: target.URL, Proxy: proxy.URL, Username: "alice", Password: "proxy-secret", Compare: true, Repeat: true, Timeout: 2 * time.Second}, func(r Report) { reports = append(reports, r) }, nil)
	if e != nil || len(reports) != 4 {
		t.Fatal(e, reports)
	}
	for i, r := range reports {
		if r.Request != i%2+1 || r.Reads.Count == 0 || r.Started.IsZero() || r.State != "Complete" || strings.Contains(r.Text(), "private-body") || strings.Contains(r.Text(), "proxy-secret") {
			t.Fatal(r)
		}
		if i >= 2 && (r.Route == "Direct" || r.Status != 200) {
			t.Fatal(r)
		}
	}
}
