package main

import (
	"context"
	"fmt"
	"math"
	"netscope/internal/diagnostic"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
	"netscope/internal/network"
	"netscope/internal/protocol"
)

func TestCommandPaletteNavigation(t *testing.T) {
	a := libraryWorkspace(t)
	a.target = "https://fixture.test:8443/private?token=secret"
	tt := ui.NewTester(a.view, 1050, 720)
	tt.Key(ui.Cmd, ui.KeyK)
	if !a.commands.open || !tt.HasText("Quick navigation") {
		t.Fatal(tt.Texts())
	}
	tt.Type("TLS")
	if ids := a.commandMatches(a.commands.query); len(ids) != 1 || ids[0] != 6 {
		t.Fatal(a.commands.query, ids)
	}
	if e := tt.Click("Reuse current target (origin only)"); e != nil {
		t.Fatal(e)
	}
	if !a.commands.reuse {
		t.Fatal("reuse not selected")
	}
	if strings.Contains(a.commands.target.origin, "token=secret") || a.commands.target.origin != "https://fixture.test:8443" {
		t.Fatal(a.commands.target)
	}
	captureAdvanced(t, tt, "p7-command-palette-light")
	if e := tt.Click("Reuse target · TLS Inspector"); e != nil {
		t.Fatal(e)
	}
	if a.page != 6 || a.commands.open || a.anyBusy() || a.advanced.form(6).target != "fixture.test:8443" {
		t.Fatal(a.page, a.commands, a.advanced.form(6))
	}
	if e := protocol.Validate(protocol.Config{Mode: protocol.TLS, Target: a.advanced.form(6).target, Timeout: 10 * time.Second}); e != nil {
		t.Fatal(e)
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(0, ui.KeyEscape)
	if a.commands.open {
		t.Fatal("escape did not close")
	}
}
func TestTargetReuseBoundaries(t *testing.T) {
	for _, raw := range []string{"https://user:pass@fixture.test", "http://fixture.test:99999", "http://[::]:80", "http://fixture.test/#frag"} {
		if v := safeTarget(raw); v.host != "" {
			t.Fatal("invalid target", raw, v)
		}
	}
	a := &workspace{target: "http://[::1]:8080/private?key=secret"}
	a.openCommands()
	a.commands.reuse = true
	a.chooseCommand(3)
	if a.tools.host != "::1" || a.tools.port != "8080" || a.anyBusy() {
		t.Fatal(a.tools)
	}
	a.openCommands()
	a.commands.reuse = true
	a.tools.dnsHost = "unchanged.test"
	a.chooseCommand(4)
	if a.tools.dnsHost != "unchanged.test" {
		t.Fatal("IP incorrectly applied to DNS")
	}
	a.page = 0
	a.target = "https://fixture.test/path?secret=1"
	a.openCommands()
	a.commands.reuse = true
	a.network.target = "https://other.test/upload"
	a.network.authorized = true
	a.chooseCommand(12)
	if a.network.target != "https://other.test/upload" || a.network.authorized {
		t.Fatal("performance config modified or consent retained")
	}
	a.page = 0
	a.openCommands()
	a.commands.reuse = true
	a.running = true
	a.tools.host = "unchanged.test"
	a.chooseCommand(3)
	if a.tools.host != "unchanged.test" {
		t.Fatal("busy reuse")
	}
}
func TestCommandSearchBilingual(t *testing.T) {
	a := &workspace{}
	for _, query := range []string{"TLS", "tls inspector", "TLS 检查", "tls 检查"} {
		ids := a.commandMatches(query)
		if len(ids) != 1 || ids[0] != 6 {
			t.Fatal(query, ids)
		}
	}
	if n := len(a.commandMatches("")); n != len(pages) {
		t.Fatal(n)
	}
	if n := len(a.commandMatches("not-a-real-tool")); n != 0 {
		t.Fatal(n)
	}
}
func TestChartWindowProjection(t *testing.T) {
	v := chartWindow{zoom: 1, pan: 1}
	lo, hi := v.bounds()
	if lo != .5 || hi != 1 {
		t.Fatal(lo, hi)
	}
	if x, ok := v.project(.75); !ok || x != .5 {
		t.Fatal(x, ok)
	}
	if _, ok := v.project(.49); ok {
		t.Fatal("out of range")
	}
	if _, ok := v.project(math.NaN()); ok {
		t.Fatal("NaN")
	}
	v.zoom = 2
	v.pan = .5
	lo, hi = v.bounds()
	if lo != .375 || hi != .625 {
		t.Fatal(lo, hi)
	}
	v.reset()
	if x, ok := v.project(.1); !ok || x != .1 {
		t.Fatal(x, ok)
	}
}
func TestSpeedZoomPanAndReset(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 12
	s := &a.network
	s.labels = []string{"Direct · IPv4"}
	s.points = map[string][]network.Point{}
	for i := 1; i <= 8; i++ {
		s.points[s.labels[0]] = append(s.points[s.labels[0]], network.Point{At: time.Duration(i) * time.Second, Bytes: int64(i * 1000), Mbps: float64(i) / 10})
	}
	tt := ui.NewTester(a.view, 1050, 960)
	if e := tt.Click("2×"); e != nil {
		t.Fatal(e)
	}
	if s.speedWindow.zoom != 1 {
		t.Fatal(s.speedWindow)
	}
	if !tt.HasText("1 / 4") {
		t.Fatal(tt.Texts())
	}
	s.speedWindow.pan = 1
	tt.SetSize(1050, 960)
	if !tt.HasText("4.000 s · 0.40 Mbps · 4000 cumulative bytes") || !tt.HasText("1 / 5") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p7-speed-zoom-light")
	if e := tt.Click("Reset view"); e != nil {
		t.Fatal(e)
	}
	if s.speedWindow.zoom != 0 || s.speedWindow.pan != 0 || len(s.points[s.labels[0]]) != 8 {
		t.Fatal(s.speedWindow)
	}
}
func TestStableProtocolSelection(t *testing.T) {
	s := advancedState{busy: true, page: 5, events: make(chan advancedEvent, 4)}
	s.events <- advancedEvent{report: &protocol.Report{Request: 1}}
	s.collect()
	s.events <- advancedEvent{report: &protocol.Report{Request: 2}}
	s.collect()
	if len(s.results[0].reports) != 2 || s.results[0].selected != 0 {
		t.Fatal(s.results[0])
	}
	s.results[0].selected = 1
	s.events <- advancedEvent{report: &protocol.Report{Request: 3}}
	s.collect()
	if s.results[0].selected != 1 {
		t.Fatal("selection stolen")
	}
}
func TestP7ShellMatrixAndMotion(t *testing.T) {
	a := libraryWorkspace(t)
	a.prefs = journal.DefaultPreferences()
	a.applyPreferences()
	for lang := 0; lang <= 1; lang++ {
		a.prefs.Language = lang
		a.settings.initialized = false
		for page, p := range pages {
			a.navigate(page)
			tt := ui.NewTester(a.view, 1050, 720)
			for _, dark := range []bool{false, true} {
				tt.SetDark(dark)
				tt.SetSize(1050, 720)
				tt.Advance(250 * time.Millisecond)
				if !tt.HasText(a.tr(p.title)) || !tt.HasText(a.tr("Ready")) {
					t.Fatalf("page=%d lang=%d dark=%t %v", page, lang, dark, tt.Texts())
				}
				if lang == 1 {
					captureAdvanced(t, tt, fmt.Sprintf("p7-page-%02d-dark-%t", page, dark))
				}
				tt.SetSize(800, 560)
				if !tt.HasText(a.tr(p.title)) || !tt.HasText(a.tr("Ready")) {
					t.Fatalf("narrow page=%d lang=%d dark=%t", page, lang, dark)
				}
			}
		}
	}
	a.navigate(0)
	tt := ui.NewTester(a.view, 800, 560)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, HighContrast: true, TextScale: 1})
	tt.Key(0, ui.KeyF8)
	if a.page != 14 || !tt.HasText("设置") {
		t.Fatal(a.page, tt.Texts())
	}
	captureAdvanced(t, tt, "p7-reduced-motion-high-contrast")
	tt.Key(ui.Cmd, ui.KeyK)
	if !a.commands.open {
		t.Fatal("no narrow command palette")
	}
	captureAdvanced(t, tt, "p7-command-narrow")
}

func TestMonitorZoomWindow(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 10
	id, e := a.library.store.AddTask(context.Background(), journal.Task{Name: "Fixture", Kind: "TCP", Target: "localhost:443", IntervalSec: 30, SlowMS: 1000})
	if e != nil {
		t.Fatal(e)
	}
	a.library.init(a.library.store)
	now := time.Now().Add(-5 * time.Minute)
	for i := 0; i < 8; i++ {
		if e = a.library.save([]journal.Record{{At: now.Add(time.Duration(i) * 30 * time.Second), Kind: "Monitor TCP", Target: "localhost:443", TaskID: id, State: "OK", LatencyMS: journal.MS(time.Duration(10+i) * time.Millisecond), Attempts: 1, Success: 1}}); e != nil {
			t.Fatal(e)
		}
	}
	waitDB(t, a)
	refreshDB(t, a)
	tt := ui.NewTester(a.view, 1050, 960)
	if e := tt.Click("2×"); e != nil {
		t.Fatal(e)
	}
	if a.library.trendWindow.zoom != 1 || !tt.HasText("1 / 4") {
		t.Fatal(tt.Texts())
	}
	a.library.trendWindow.pan = 1
	tt.SetSize(1050, 960)
	if !tt.HasText("1 / 4") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p7-monitor-zoom")
	if e := tt.Click("Reset view"); e != nil {
		t.Fatal(e)
	}
	if !tt.HasText("1 / 8") {
		t.Fatal(tt.Texts())
	}
}
func TestNarrowShellCrossPageAction(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 1
	a.running = true
	a.done = make(chan diagnostic.Report, 1)
	called := false
	a.cancel = func() { called = true }
	tt := ui.NewTester(a.view, 800, 560)
	if !tt.HasText("Diagnostic running") {
		t.Fatal(tt.Texts())
	}
	if e := tt.Click("Cancel diagnostic"); e != nil {
		t.Fatal(e)
	}
	if !called {
		t.Fatal("footer cancel not delivered")
	}
	if e := tt.Click("View task"); e != nil {
		t.Fatal(e)
	}
	if a.page != 0 {
		t.Fatal(a.page)
	}
}
