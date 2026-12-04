package main

import (
	"netscope/internal/probe"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/networklab"
	"netscope/internal/protocol"
)

func TestP12LocalQUICLabUIAndAction(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 12
	tt := ui.NewTester(a.view, 1050, 1050)
	if !tt.HasText("Local QUIC fault lab") || !tt.HasText("LOOPBACK ONLY") {
		t.Fatal(tt.Texts())
	}
	if e := tt.Click("Run local QUIC test"); e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(8 * time.Second)
	for a.network.busy && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		a.collectNetwork()
	}
	if a.network.busy || a.network.labReport == nil {
		t.Fatal("local lab did not finish", a.network.message)
	}
	r := a.network.labReport
	if r.Protocol.HTTPVersion != "HTTP/3.0" || r.Protocol.QUIC == nil || r.Relay.ClientToServer.Forwarded == 0 || r.Relay.ServerToClient.Forwarded == 0 {
		t.Fatal(r)
	}
	tt.SetSize(1050, 1050)
	if !tt.HasText("Smoothed RTT") || !tt.HasText("Client → server") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p12-network-lab")
}

func TestP12LocalLabReportRendering(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 12
	a.network.labReport = &networklab.QUICLabReport{
		Protocol: protocol.Report{State: "Complete", HTTPVersion: "HTTP/3.0", Total: 40 * time.Millisecond, QUIC: &protocol.QUICStats{Version: "v1", SmoothedRTT: 5 * time.Millisecond, PacketsSent: 10, PacketsLost: 1}},
		Relay:    networklab.Stats{ClientToServer: networklab.DirectionStats{Received: 10, Forwarded: 9, Dropped: 1, BytesForwarded: 1024}, ServerToClient: networklab.DirectionStats{Received: 10, Forwarded: 10, BytesForwarded: 2048}},
	}
	tt := ui.NewTester(a.view, 1050, 1000)
	if !tt.HasText("QUIC packets lost") || !tt.HasText("Server → client") {
		t.Fatal(tt.Texts())
	}
}

func TestP12NetworkLabMinimumWindowAndDNSSECStates(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 12
	tt := ui.NewTester(a.view, 800, 560)
	if !tt.HasText("Local QUIC fault lab") || !tt.HasText("LOOPBACK ONLY") || !tt.HasText("Run local QUIC test") {
		t.Fatal(tt.Texts())
	}
	for _, state := range []string{"Secure", "Bogus", "Indeterminate"} {
		got := a.dnssecText(probe.DNSSECEvidence{AD: true, DO: true, Validation: probe.DNSSECValidation{State: state, Anchor: "IANA KSK-2024 (38696)", Zone: "example.test.", VerifiedRRsets: 3}})
		if !strings.Contains(got, state) || !strings.Contains(got, "38696") {
			t.Fatalf("%s: %s", state, got)
		}
	}
	captureAdvanced(t, tt, "p12-network-lab-small")
}

func TestP12DNSSECStatusNativeUI(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 4
	a.tools.query = "www.example.test"
	a.tools.dnsHost = "www.example.test"
	a.tools.resolvers = "127.0.0.1:5300"
	a.tools.dnsExplicitOnly = true
	a.tools.dnsSEC = true
	a.tools.records = []probe.DNSResult{{Type: "A", Resolver: "127.0.0.1:5300", State: "OK", Records: []string{"www.example.test. 192.0.2.10 TTL 120s"}, DNSSEC: &probe.DNSSECEvidence{DO: true, Validation: probe.DNSSECValidation{State: "Secure", Zone: "example.test.", Anchor: "IANA KSK-2024 (38696)", VerifiedRRsets: 7, Reason: "queried answer RRset, CNAME chain, and DNSKEY/DS chain verified locally"}}}}
	tt := ui.NewTester(a.view, 1050, 850)
	if !tt.HasText("DNSSEC Secure") || !tt.HasText("IANA KSK-2024") || !tt.HasText("7 RRsets verified") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p12-dnssec-validation")
}

func TestP12ChineseLocale(t *testing.T) {
	a := libraryWorkspace(t)
	a.prefs.Language = 1
	a.page = 12
	tt := ui.NewTester(a.view, 1050, 1050)
	for _, label := range []string{"本机 QUIC 故障实验室", "仅限回环地址", "丢包率", "附加延迟", "运行本机 QUIC 测试"} {
		if !tt.HasText(label) {
			t.Fatalf("missing %q: %v", label, tt.Texts())
		}
	}
	if got := a.tr("DNSSEC Secure"); got != "DNSSEC 验证通过" {
		t.Fatal(got)
	}
	if got := a.dnssecText(probe.DNSSECEvidence{DO: true, Validation: probe.DNSSECValidation{State: "Secure", Reason: "queried answer RRset, CNAME chain, and DNSKEY/DS chain verified locally"}}); !strings.Contains(got, "DNSSEC 验证通过") || !strings.Contains(got, "查询应答 RRset") {
		t.Fatal(got)
	}
}
