package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
	"netscope/internal/network"
)

func waitNetwork(t *testing.T, a *workspace) {
	t.Helper()
	until := time.Now().Add(4 * time.Second)
	for a.network.busy && time.Now().Before(until) {
		time.Sleep(5 * time.Millisecond)
		a.collectNetwork()
	}
	if a.network.busy {
		a.network.stop()
		t.Fatal("network job did not finish")
	}
	waitDB(t, a)
}
func TestNetworkConsentAndRealHistory(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 12
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "real payload") }))
	defer server.Close()
	s := &a.network
	s.target = server.URL
	tt := ui.NewTester(a.view, 1050, 720)
	if !tt.HasText("Budget: 1 MiB application payload / 5 s maximum across 1 route(s), plus network overhead") {
		t.Fatal(tt.Texts())
	}
	s.start(12)
	if s.busy {
		t.Fatal("unconfirmed transfer started")
	}
	if e := tt.Click("I authorize this endpoint and traffic budget"); e != nil {
		t.Fatal(e)
	}
	if !s.authorized || s.authorizedConfig != s.config() {
		t.Fatal("consent not bound")
	}
	s.size = 1
	tt.SetSize(1050, 720)
	if s.authorized {
		t.Fatal("budget changed but consent retained")
	}
	s.size = 0
	tt.SetSize(1050, 720)
	if e := tt.Click("I authorize this endpoint and traffic budget"); e != nil {
		t.Fatal(e)
	}
	if e := tt.Click("Start bounded test"); e != nil {
		t.Fatal(e)
	}
	if (!s.busy && len(s.transfers) == 0) || s.authorized {
		t.Fatalf("transfer did not begin or consent retained: busy=%t authorized=%t reports=%+v message=%s", s.busy, s.authorized, s.transfers, s.message[1])
	}
	waitNetwork(t, a)
	if len(s.transfers) != 1 || s.transfers[0].Bytes != 12 || s.transfers[0].State != "OK" {
		t.Fatal(s.transfers)
	}
	rows, e := a.library.store.Query(context.Background(), journal.Filter{Kind: "Download"})
	if e != nil || len(rows) != 1 || !strings.Contains(rows[0].Note, "12 application bytes") {
		t.Fatal(rows, e)
	}
}
func TestNetworkCrossPageCancel(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 12
	started := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		started <- struct{}{}
		<-r.Context().Done()
	}))
	defer srv.Close()
	s := &a.network
	s.target = srv.URL
	s.mode = 2
	s.authorized = true
	s.authorizedConfig = s.config()
	s.start(12)
	defer s.stop()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("no request")
	}
	a.page = 0
	tt := ui.NewTester(a.view, 1050, 720)
	if !a.anyBusy() {
		t.Fatal("mutual exclusion missing")
	}
	a.start()
	if a.running {
		t.Fatal("concurrent diagnostic")
	}
	if e := tt.Click("Cancel network test"); e != nil {
		t.Fatal(e)
	}
	waitNetwork(t, a)
	if len(s.transfers) != 1 || s.transfers[0].State != "Canceled" {
		t.Fatal(s.transfers)
	}
}
func TestNetworkRouteAndIPUI(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 11
	s := &a.network
	s.routeHost = "127.0.0.1"
	tt := ui.NewTester(a.view, 1050, 720)
	if e := tt.Click("Trace route"); e != nil {
		t.Fatal(e)
	}
	waitNetwork(t, a)
	if s.route == nil || s.route.State != "OK" {
		t.Fatal(s.route)
	}
	a.page = 13
	tt.SetSize(1050, 720)
	if e := tt.Click("Refresh local addresses"); e != nil {
		t.Fatal(e)
	}
	until := time.Now().Add(4 * time.Second)
	for s.pending != nil && time.Now().Before(until) {
		a.service(time.Now())
		time.Sleep(time.Millisecond)
	}
	if !s.localLoaded || s.localFailed {
		t.Fatal("no local inspection")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"ip":"192.0.2.10","asn":"AS64500","org":"Fixture"}`)
	}))
	defer srv.Close()
	s.ipEndpoint = srv.URL
	if e := tt.Click("Query provider"); e != nil {
		t.Fatal(e)
	}
	waitNetwork(t, a)
	if s.ip == nil || s.ip.IP != "192.0.2.10" {
		t.Fatal(s.ip)
	}
	rows, e := a.library.store.Query(context.Background(), journal.Filter{Kind: "IP Inspector"})
	if e != nil || len(rows) != 1 || strings.Contains(rows[0].Note, "192.0.2.10") {
		t.Fatal(rows, e)
	}
}
func TestNetworkRender(t *testing.T) {
	a := libraryWorkspace(t)
	s := &a.network
	s.routeHost = "example.test"
	s.routeRounds = 1
	s.rounds = []network.RouteRound{{Number: 1, State: "OK", Reached: true, Hops: network.ParseHops("1 192.0.2.1 2.5 ms\n2 *\n3 198.51.100.1 25.1 ms\n4 203.0.113.1 50 ms\n", 10)}, {Number: 2, State: "Partial", Hops: network.ParseHops("1 192.0.2.1 3 ms\n2 *\n3 198.51.100.2 35 ms\n4 *\n", 10)}}
	s.route = &network.RouteReport{Target: "example.test", Address: "203.0.113.1", Family: "IPv4", State: "Partial", Detail: "Destination replied in 1/2 rounds; intermediate non-response is not forwarding loss.", Rounds: s.rounds}
	s.target = "https://example.test/download"
	s.family = 3
	s.labels = []string{"Direct · IPv4", "Direct · IPv6"}
	s.points = map[string][]network.Point{}
	for i, label := range s.labels {
		for j := 1; j <= 5; j++ {
			s.points[label] = append(s.points[label], network.Point{At: time.Duration(j) * 500 * time.Millisecond, Bytes: int64(j) * 1024 * 100, Mbps: float64(8 + i*5 + j%3*3)})
		}
	}
	s.transfers = []network.TransferReport{{Mode: "Download", Target: "https://example.test", Route: "Direct", Family: "IPv4", State: "Partial", Status: 200, Bytes: network.MiB, Elapsed: 2 * time.Second, Total: 2200 * time.Millisecond, Detail: "Payload cap reached; observation stopped"}}
	s.localLoaded = true
	s.local = []network.Address{{Interface: "lo0", IP: "127.0.0.1", Family: "IPv4"}, {Interface: "en0", IP: "192.0.2.10", Family: "IPv4"}}
	s.ipEndpoint = "https://example.test/ip"
	s.ip = &network.IPReport{IP: "192.0.2.10", ASN: "AS64500", Organization: "Fixture", Provider: "https://example.test", State: "OK", Detail: "Provider-reported information"}
	for page := 11; page <= 13; page++ {
		a.page = page
		tt := ui.NewTester(a.view, 1050, 720)
		expected := []string{"Route observations · 2 round(s)", "Application throughput", "External IP / ASN provider"}[page-11]
		if !tt.HasText(expected) {
			t.Fatalf("%d %v", page, tt.Texts())
		}
		name := []string{"route", "performance", "ip"}[page-11]
		captureAdvanced(t, tt, "p4-"+name+"-light")
		tt.SetDark(true)
		captureAdvanced(t, tt, "p4-"+name+"-dark")
		tt.SetSize(800, 560)
		if !tt.HasText(expected) {
			t.Fatal(tt.Texts())
		}
		captureAdvanced(t, tt, "p4-"+name+"-narrow")
	}
}
