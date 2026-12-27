package main

import (
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/probe"
	"netscope/internal/protocol"
	"netscope/internal/session"
)

func TestP11PlanReuseNeedsNewConsent(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = sessionPage
	a.sessions.target = "https://old.test/private"
	a.sessions.user = "secret"
	a.sessions.password = "secret"
	a.sessions.authorized = true
	a.sessions.confirmed = a.sessions.config()
	p := session.Plan{Origin: "https://fixture.test", Family: "IPv6", SkipTCP: true, Route: true, NativeRoute: true, HTTP3: true}
	a.reuseSessionPlan(p)
	c := a.sessions.config()
	if c.Target != p.Origin || c.Family != "IPv6" || !c.SkipTCP || !c.HTTP3 || c.Password != "" || c.Username != "" || a.sessions.authorized || a.sessions.busy {
		t.Fatal(c)
	}
	if c.Route != (runtime.GOOS != "windows") || c.NativeRoute != c.Route {
		t.Fatalf("unsupported method was substituted while copying plan: %+v", c)
	}
	a.startSession()
	if a.sessions.busy {
		t.Fatal("reuse auto-authorized")
	}
}
func TestP11EvidenceUI(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 4
	a.tools.query = "fixture.test"
	a.tools.dnsHost = "fixture.test"
	a.tools.resolvers = "127.0.0.1:53"
	a.tools.dnsExplicitOnly = true
	a.tools.dnsSEC = true
	a.tools.dnsRepeat = true
	a.tools.recordType = 1
	now := time.Now()
	for i := 1; i <= 3; i++ {
		a.tools.records = append(a.tools.records, probe.DNSResult{Round: i, Endpoint: 1, Started: now.Add(time.Duration(i) * time.Second), Type: "A", Resolver: "127.0.0.1:53", State: "OK", Duration: time.Millisecond, Records: []string{"fixture.test. 192.0.2.1 TTL 60s"}, DNSSEC: &probe.DNSSECEvidence{AD: true}})
	}
	tt := ui.NewTester(a.view, 1050, 850)
	if !tt.HasText("Observed minimum answer TTL") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p11-dns-ttl")
	a.navigate(5)
	a.advanced.form(5).http3 = true
	a.advanced.form(5).target = "https://fixture.test"
	a.advanced.results[0].reports = []protocol.Report{{Mode: protocol.HTTP, State: "Complete", Target: "https://fixture.test", Route: "Direct · HTTP/3 only", Request: 1, Total: 20 * time.Millisecond, HTTPVersion: "HTTP/3.0", QUIC: &protocol.QUICStats{Version: "v1", SmoothedRTT: time.Millisecond, PacketsSent: 10, PacketsLost: 1}}}
	tt.SetSize(1050, 1000)
	if !tt.HasText("QUIC transport evidence") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p11-quic")
}
