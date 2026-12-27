package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/diagnostic"
	"netscope/internal/network"
	"netscope/internal/probe"
	"netscope/internal/protocol"
)

func workspaceWithResults() *workspace {
	a := &workspace{target: "fixture.test"}
	a.report = &diagnostic.Report{Target: "https://fixture.test:443", Family: diagnostic.Auto, StatusCode: 204, Total: 40 * time.Millisecond}
	for _, stage := range []string{"DNS", "TCP", "TLS", "HTTP"} {
		a.report.Steps = append(a.report.Steps, diagnostic.Step{Name: stage, State: "OK", Duration: 10 * time.Millisecond})
	}
	a.tools.config = probe.Config{Host: "fixture.test", Kind: probe.TCP, Count: 10}
	a.tools.query = "fixture.test"
	round := network.RouteRound{Number: 1}
	for i := 1; i <= 10; i++ {
		ip := fmt.Sprintf("192.0.2.%d", i)
		a.tools.samples = append(a.tools.samples, probe.Sample{Index: i, Family: probe.V4, Address: ip, Status: probe.OK, RTT: time.Millisecond, RTTValid: true})
		a.tools.records = append(a.tools.records, probe.DNSResult{Type: "A", Resolver: ip, State: "OK", Records: []string{ip}, Duration: 2 * time.Millisecond})
		round.Hops = append(round.Hops, network.Hop{TTL: i, Addresses: []string{ip}, Replies: []float64{2.5}})
		a.network.local = append(a.network.local, network.Address{Interface: "fixture", IP: ip, Family: "IPv4"})
	}
	a.network.localLoaded = true
	a.network.rounds = []network.RouteRound{round}
	a.network.transfers = []network.TransferReport{{Target: "https://fixture.test", Mode: "Download", Family: "IPv4", Route: "Direct", State: "Complete", Status: 204}}
	for page := 5; page <= 9; page++ {
		a.advanced.results[page-5].reports = []protocol.Report{fixtureReport(modeForPage(page))}
	}
	return a
}

func TestJumpToResultAndBackAcrossTools(t *testing.T) {
	for lang := 0; lang <= 1; lang++ {
		a := workspaceWithResults()
		a.prefs.Language = lang
		tt := ui.NewTester(a.view, 800, 560)
		for _, page := range []int{0, 3, 4, 5, 6, 7, 8, 9, 11, 12, 13} {
			a.navigate(page)
			tt.Frame()
			tt.Frame()
			v := &a.readers[page]
			if err := tt.Click(a.tr("Jump to results")); err != nil || v.scroll.Y <= 1 {
				t.Fatalf("lang=%d page=%d jump=%v available=%t position=%v/%v", lang, page, err, v.available, v.scroll.Y, v.scroll.MaxY)
			}
			tt.Frame()
			if page == 5 && lang == 1 {
				captureAdvanced(t, tt, "p14-results-small-zh")
			}
			tt.Key(0, ui.KeyF4)
			if v.scroll.Y != 0 || a.anyBusy() {
				t.Fatalf("lang=%d page=%d back=%v busy=%v", lang, page, v.scroll.Y, a.anyBusy())
			}
		}
	}
}

func TestResultPositionBelongsToOnePage(t *testing.T) {
	a := workspaceWithResults()
	a.navigate(5)
	tt := ui.NewTester(a.view, 800, 560)
	tt.Frame()
	tt.Key(0, ui.KeyF4)
	pos := a.readers[5].scroll.Y
	if pos <= 1 {
		t.Fatal("not scrolled to report")
	}
	a.navigate(6)
	tt.Frame()
	if a.readers[6].scroll.Y != 0 {
		t.Fatal("different tool inherited position")
	}
	a.revisit(false)
	tt.Frame()
	if a.readers[5].scroll.Y != pos {
		t.Fatal("position lost on back", pos, a.readers[5].scroll.Y)
	}
	if err := tt.Click("Back to inputs"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Protocol target"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyF4)
	if a.readers[5].scroll.Y != 0 {
		t.Fatal("shortcut intercepted while editing")
	}
	a.advanced.results[0] = advancedResult{}
	tt.Frame()
	if a.readers[5].action() != "" {
		t.Fatal("jump retained for a missing report")
	}
}
