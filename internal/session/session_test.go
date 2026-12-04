package session

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSessionRealLoopback(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		fmt.Fprint(w, "data: private-payload\n\n")
		f.Flush()
		time.Sleep(80 * time.Millisecond)
		fmt.Fprint(w, "data: end\n\n")
		f.Flush()
	}))
	defer srv.Close()
	r, e := Run(context.Background(), Config{Target: srv.URL + "/private-path", Family: "IPv4", Stream: true}, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = r.Validate(); e != nil {
		t.Fatalf("%v: %+v", e, r)
	}
	if r.State != "Complete" || len(r.Stages) != 3 || r.Stages[0].HTTPStatus != 200 || len(r.Stages[1].TCP) != 10 || requests.Load() != 2 {
		t.Fatalf("%+v requests=%d", r, requests.Load())
	}
	for _, p := range r.Stages[1].TCP {
		if !p.HasRTT || p.State != "OK" || p.Address != "127.0.0.1" {
			t.Fatal(p)
		}
	}
	o := r.Stages[2].Observations[0]
	if len(o.Events) != 2 || o.Reads < 2 || len(o.Spans) == 0 || o.MaxReadGap < 40*time.Millisecond {
		t.Fatal(o)
	}
	raw, _ := json.Marshal(r)
	for _, s := range []string{string(raw), r.Text()} {
		if strings.Contains(s, "private-path") || strings.Contains(s, "private-payload") {
			t.Fatal("private data leaked")
		}
	}
}

func TestSessionProxyActualObservation(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "private-body") }))
	defer target.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") == "" {
			t.Error("proxy credentials not supplied")
		}
		w.WriteHeader(502)
		io.WriteString(w, "proxy-private-response")
	}))
	defer proxy.Close()
	r, e := Run(context.Background(), Config{Target: target.URL, Family: "IPv4", Proxy: " " + proxy.URL + " ", Username: "private-user", Password: "private-pass"}, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = r.Validate(); e != nil {
		t.Fatalf("%v %+v", e, r)
	}
	o := r.Stages[2].Observations
	if len(o) != 2 || o[0].Route != "Direct" || o[0].HTTPStatus != 200 || o[1].Route != "Proxy" || o[1].HTTPStatus != 502 {
		t.Fatal(o)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "private-") || strings.Contains(r.Text(), "private-") {
		t.Fatal("credentials/body retained")
	}
}
func TestSessionCancellationAndSkipped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, e := Run(ctx, Config{Target: srv.URL, Family: "IPv4", LongTCP: true, Route: true, Stream: true}, func(k string, n int) {
		if k == "TCP stability" && n == 2 {
			cancel()
		}
	})
	if e != nil {
		t.Fatal(e)
	}
	if e = r.Validate(); e != nil {
		t.Fatalf("%v %+v", e, r)
	}
	if r.State != "Canceled" || len(r.Stages) != 4 || len(r.Stages[1].TCP) != 2 || r.Stages[2].State != "Skipped" || r.Stages[3].State != "Skipped" {
		t.Fatal(r)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	x, e := Run(ctx2, Config{Target: srv.URL, Family: "IPv4"}, nil)
	if e != nil || x.Validate() != nil || x.State != "Canceled" || x.Stages[0].State != "Skipped" {
		t.Fatal(x, e)
	}
}
func TestSessionRoutePacedLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer srv.Close()
	r, e := Run(context.Background(), Config{Target: srv.URL, Family: "IPv4", Route: true}, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = r.Validate(); e != nil {
		t.Fatalf("%v %+v", e, r)
	}
	rounds := r.Stages[2].Rounds
	if len(rounds) != 3 {
		t.Fatal(rounds)
	}
	for i, rr := range rounds {
		if !rr.Reached || rr.State != "OK" {
			t.Fatal(rr)
		}
		if i > 0 && rr.At-rounds[i-1].At < 900*time.Millisecond {
			t.Fatal("round pacing absent", rounds)
		}
	}
}
func TestSessionRefusedEvidence(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := l.Addr().String()
	l.Close()
	r, e := Run(context.Background(), Config{Target: "http://" + addr, Family: "IPv4"}, nil)
	if e != nil || r.Validate() != nil {
		t.Fatal(r, e)
	}
	if r.State != "Partial" || r.Stages[0].State != "Failed" || r.Stages[1].State != "Failed" {
		t.Fatal(r)
	}
	found := false
	for _, f := range Findings(r) {
		if f.Code == "No successful TCP handshake" {
			found = true
		}
	}
	if !found {
		t.Fatal(Findings(r))
	}
}
func TestSessionRulesDoNotInferCause(t *testing.T) {
	r := Session{Stages: []Stage{
		{Kind: "TCP stability", TCP: []TCPPoint{{State: "OK"}, {State: "Failed"}, {State: "Canceled"}, {State: "OK"}, {State: "Timeout"}, {State: "OK"}}},
		{Kind: "Repeated route", Rounds: []Round{{State: "OK", Reached: true, Hops: []Hop{{TTL: 1, Unanswered: true}}}}},
		{Kind: "Protocol observation", Observations: []Observation{{Route: "Direct", State: "Complete", HasHeaders: true, Reads: 1, MaxReadGap: 5 * time.Second, Events: []Read{{At: time.Millisecond}, {At: 2 * time.Second}, {At: 2001 * time.Millisecond}}}, {Route: "Proxy", State: "Canceled"}}},
	}}
	codes := map[string]bool{}
	for _, v := range Findings(r) {
		codes[v.Code] = true
	}
	for _, k := range []string{"Intermittent TCP outcomes", "Intermediate silence with destination reply", "Long event gap followed by rapid arrival"} {
		if !codes[k] {
			t.Fatal(k, codes)
		}
	}
	for _, k := range []string{"Long application read gap", "Direct headers observed; proxy headers absent", "No destination reply in observed rounds"} {
		if codes[k] {
			t.Fatal("incorrect rule", k)
		}
	}
}
func TestSessionValidationRejectsUnsafePlans(t *testing.T) {
	for _, raw := range []string{"https://user:pass@host", "https://example.test/?token=x", "https://example.test/#", "http://224.0.0.1", "http://localhost:65536"} {
		if Validate(Config{Target: raw, Family: "Auto"}) == nil {
			t.Fatal(raw)
		}
	}
}

func TestSessionRealTCPRecovery(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := l.Addr().String()
	l.Close()
	var active net.Listener
	defer func() {
		if active != nil {
			active.Close()
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, e := Run(ctx, Config{Target: "http://" + addr, Family: "IPv4"}, func(k string, n int) {
		if k == "TCP stability" && n == 2 {
			active, e = net.Listen("tcp4", addr)
			if e != nil {
				t.Error(e)
				cancel()
				return
			}
			go func(l net.Listener) {
				for {
					c, e := l.Accept()
					if e != nil {
						return
					}
					c.Close()
				}
			}(active)
		}
		if k == "TCP stability" && n == 4 {
			cancel()
		}
	})
	if e != nil || r.Validate() != nil {
		t.Fatal(r, e)
	}
	samples := r.Stages[1].TCP
	if len(samples) != 4 || samples[0].State != "Failed" || samples[1].State != "Failed" || samples[2].State != "OK" || samples[3].State != "OK" {
		t.Fatal(samples)
	}
	for _, f := range Findings(r) {
		if f.Code == "Intermittent TCP outcomes" {
			return
		}
	}
	t.Fatal(Findings(r))
}
