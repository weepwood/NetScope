package session

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestConfigurablePlan(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer srv.Close()
	r, e := Run(context.Background(), Config{Target: srv.URL, Family: "IPv4", SkipTCP: true}, nil)
	if e != nil || r.Validate() != nil || len(r.Stages) != 1 || r.State != "Complete" {
		t.Fatal(r, e)
	}
	r, e = Run(context.Background(), Config{Target: srv.URL, Family: "IPv4", TCPCount: 5}, nil)
	if e != nil || r.Validate() != nil || len(r.Stages) != 2 || len(r.Stages[1].TCP) != 5 {
		t.Fatal(r, e)
	}
	for _, c := range []Config{{Target: srv.URL, Family: "IPv4", TCPCount: 31}, {Target: srv.URL, Family: "IPv4", NativeRoute: true}, {Target: srv.URL, Family: "IPv4", HTTP3: true}, {Target: "https://localhost", Family: "IPv4", HTTP3: true, Stream: true}, {Target: "https://localhost", Family: "IPv4", HTTP3: true, Proxy: "http://localhost:8080"}} {
		if Validate(c) == nil {
			t.Fatal(c)
		}
	}
}
func TestHTTP3SessionEvidenceValidation(t *testing.T) {
	s := Session{ID: "00000000000000000000000000000001", Started: time.Now(), Duration: time.Second, State: "Partial", Plan: Plan{Origin: "https://localhost", Family: "Auto", SkipTCP: true, HTTP3: true}, Stages: []Stage{
		{Kind: "Connection", State: "Failed", Steps: []Step{{Name: "DNS", State: "OK"}, {Name: "TCP", State: "Failed"}, {Name: "TLS", State: "Skipped"}, {Name: "HTTP", State: "Skipped"}}},
		{Kind: "Protocol observation", State: "Partial", Duration: time.Second, Observations: []Observation{{Route: "Direct", State: "Failed", Total: time.Millisecond, Spans: []Interval{{Name: "QUIC handshake", State: "Failed", End: time.Millisecond}}}}},
	}}
	if e := s.Validate(); e != nil {
		t.Fatal(e)
	}
	found := false
	for _, f := range Findings(s) {
		if f.Code == "HTTP/3 response headers absent" {
			found = true
		}
	}
	if !found {
		t.Fatal(Findings(s))
	}
	s.Stages[1].Observations[0].HasHeaders = true
	s.Stages[1].Observations[0].HTTPStatus = 200
	s.Stages[1].Observations[0].HTTPVersion = "HTTP/2.0"
	if s.Validate() == nil {
		t.Fatal("HTTP/2 presented as HTTP/3")
	}
}
