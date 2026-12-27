package main

import (
	"fmt"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/probe"
)

func TestProbeUIValidationAndCancel(t *testing.T) {
	a := &workspace{tools: toolState{host: "localhost", port: "bad"}}
	tt := ui.NewTester(a.view, 1050, 720)
	if err := tt.Click("Connectivity"); err != nil {
		t.Fatal(err)
	}
	if a.page != 3 {
		t.Fatal(a.page)
	}
	if err := tt.Click("Start probe"); err != nil {
		t.Fatal(err)
	}
	if a.tools.busy || !tt.HasText("Enter a valid TCP port") {
		t.Fatal(tt.Texts())
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	// Hold one loopback connection open until the UI cancels it. Rendering
	// the next page under -race can outlast a short sampling run.
	if err := tt.Click("TCP Hold"); err != nil {
		t.Fatal(err)
	}
	a.tools.host = "127.0.0.1"
	a.tools.port = fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
	if err := tt.Click("Start probe"); err != nil {
		t.Fatal(err)
	}
	defer a.tools.stop()
	if err := l.(*net.TCPListener).SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := tt.Click("DNS Inspector"); err != nil {
		t.Fatal(err)
	}
	if !a.tools.busy || a.page != 4 {
		t.Fatalf("navigation lost task: page=%d busy=%t status=%q", a.page, a.tools.busy, a.tools.message)
	}
	if err := tt.Click("Cancel task"); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(2 * time.Second)
	for a.tools.busy && time.Now().Before(until) {
		time.Sleep(10 * time.Millisecond)
		a.tools.collect()
	}
	if a.tools.busy || a.tools.hold == nil || a.tools.hold.State != "Canceled" || a.tools.message != "Observation canceled" {
		t.Fatal(a.tools.hold, a.tools.message)
	}
}

func TestCancelAfterFirstSample(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	host, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	// Only put the sampling timers on the test clock. MyGo shares rendering
	// workers with the rest of the process.
	synctest.Test(t, func(t *testing.T) {
		a := &workspace{tools: toolState{host: host, port: port}}
		a.tools.startProbe()
		defer a.tools.stop()
		if !a.tools.busy {
			t.Fatal(a.tools.message)
		}
		event := <-a.tools.events
		if event.sample == nil {
			t.Fatal("missing first sample", event.err)
		}
		a.tools.samples = append(a.tools.samples, *event.sample)
		a.navigate(4)
		a.tools.stop()
		synctest.Wait()
		a.tools.collect()
		if a.tools.busy || len(a.tools.samples) != 1 || !strings.Contains(a.tools.message, "canceled") {
			t.Fatal(a.tools.message, a.tools.samples)
		}
	})
}

func TestDNSUIValidationAndLookup(t *testing.T) {
	a := &workspace{page: 4, tools: toolState{dnsHost: "127.0.0.1"}}
	tt := ui.NewTester(a.view, 1050, 720)
	if err := tt.Click("Run lookup"); err != nil {
		t.Fatal(err)
	}
	if a.tools.busy || !tt.HasText("DNS requires a hostname") {
		t.Fatal(tt.Texts())
	}
	a.tools.dnsHost = "localhost"
	a.tools.resolvers = "not-a-server"
	if err := tt.Click("Run lookup"); err != nil {
		t.Fatal(err)
	}
	if a.tools.busy || !tt.HasText("Use up to two comma-separated DNS endpoints") {
		t.Fatal(tt.Texts())
	}
	a.tools.resolvers = ""
	a.tools.recordType = 1
	if err := tt.Click("Run lookup"); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(5 * time.Second)
	for a.tools.busy && time.Now().Before(until) {
		time.Sleep(10 * time.Millisecond)
		a.tools.collect()
	}
	if a.tools.busy || len(a.tools.records) != 1 || a.tools.records[0].State != "OK" {
		t.Fatalf("%+v", a.tools.records)
	}
}
func TestToolsRenderAndResize(t *testing.T) {
	a := &workspace{page: 3, tools: toolState{host: "example.test", port: "443", family: 3, count: 1, dnsHost: "example.test", resolvers: "127.0.0.1:5353", query: "example.test", config: probe.Config{Host: "example.test", Kind: probe.TCP, Count: 10}}}
	for i := 1; i <= 10; i++ {
		for j, f := range []probe.Family{probe.V4, probe.V6} {
			s := probe.Sample{Index: i, Family: f, Address: []string{"192.0.2.10", "2001:db8::1"}[j], Status: probe.OK, RTT: time.Duration(20+i%3*7+j*18) * time.Millisecond, RTTValid: true, Detail: "TCP handshake completed"}
			if i == 4 && f == probe.V6 {
				s.Status = probe.Timeout
				s.RTTValid = false
				s.Detail = "timeout"
			}
			a.tools.samples = append(a.tools.samples, s)
		}
	}
	a.tools.records = []probe.DNSResult{{Type: "A", Resolver: "System", State: "OK", Records: []string{"192.0.2.10"}, Duration: 3 * time.Millisecond}, {Type: "AAAA", Resolver: "127.0.0.1:5353", State: "OK", Records: []string{"example.test.  2001:db8::1  TTL 60s"}, Duration: 8 * time.Millisecond, Detail: "TCP fallback · DNS response (not DNSSEC validated)"}}
	tt := ui.NewTester(a.view, 1050, 720)
	if !tt.HasText("Latency by sample") || !tt.HasText("TCP connection failure: 10.0% · 0 excluded") {
		t.Fatal(tt.Texts())
	}
	capture := func(name string) {
		if dir := os.Getenv("NETSCOPE_CAPTURE"); dir != "" {
			f, e := os.Create(filepath.Join(dir, name+".png"))
			if e != nil {
				t.Fatal(e)
			}
			e = png.Encode(f, tt.Image())
			ce := f.Close()
			if e != nil {
				t.Fatal(e)
			}
			if ce != nil {
				t.Fatal(ce)
			}
		}
	}
	capture("p1-connectivity-light")
	tt.SetDark(true)
	capture("p1-connectivity-dark")
	tt.SetSize(800, 560)
	if !tt.HasText("Latency by sample") {
		t.Fatal(tt.Texts())
	}
	capture("p1-connectivity-narrow")
	tt.SetSize(1050, 720)
	if e := tt.Click("DNS Inspector"); e != nil {
		t.Fatal(e)
	}
	if !tt.HasText("example.test.  2001:db8::1  TTL 60s") {
		t.Fatal(tt.Texts())
	}
	capture("p1-dns-dark")
	tt.SetDark(false)
	capture("p1-dns-light")
}

func TestDNSExplicitOnlyAndComparisonUI(t *testing.T) {
	a := &workspace{page: 4, tools: toolState{dnsHost: "fixture.test", dnsExplicitOnly: true}}
	tt := ui.NewTester(a.view, 1050, 850)
	if e := tt.Click("Run lookup"); e != nil {
		t.Fatal(e)
	}
	if a.tools.busy || !tt.HasText("Enter at least one explicit DNS endpoint") {
		t.Fatal(tt.Texts())
	}
	a.tools.query = "fixture.test"
	a.tools.records = []probe.DNSResult{
		{Type: "A", Resolver: "127.0.0.1:53", State: "OK", Records: []string{"fixture.test.  192.0.2.10  TTL 1s"}},
		{Type: "A", Resolver: "tls://127.0.0.1:853", State: "OK", Records: []string{"fixture.test.  192.0.2.11  TTL 2s"}},
	}
	tt.SetSize(1050, 850)
	if !tt.HasText("A · Different observed address sets") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p9-dns-compare")
}
