package main

import (
	"strings"
	"testing"
	"time"

	"netscope/internal/journal"
	"netscope/internal/protocol"
)

func TestPresetDoesNotInheritProxyConfiguration(t *testing.T) {
	a := libraryWorkspace(t)
	p := journal.TargetPreset{ID: 1, Name: "Direct", Origin: "https://fixture.test:8443", Family: 1, Deadline: 2}
	for _, page := range []int{5, 6} {
		f := a.advanced.form(page)
		f.proxy = "http://localhost:8080"
		f.user = "prior-user"
		f.password = "prior-password"
		f.message = "prior-message"
		f.compare = true
		f.repeat = true
		f.http1 = true
		f.auth = true
		f.localDNS = true
		a.applyPreset(p, page)
		f = a.advanced.form(page)
		if f.proxy != "" || f.user != "" || f.password != "" || f.message != "" || f.compare || f.repeat || f.http1 || f.auth || f.localDNS || f.deadline != 2 || a.anyBusy() {
			t.Fatal("preset inherited unrelated request settings")
		}
	}
}
func TestEventMedianOddAndEven(t *testing.T) {
	for _, tc := range []struct {
		times  []time.Duration
		median time.Duration
	}{
		{[]time.Duration{0, time.Millisecond, 4 * time.Millisecond}, 2 * time.Millisecond},
		{[]time.Duration{0, time.Millisecond, 4 * time.Millisecond, 14 * time.Millisecond}, 3 * time.Millisecond},
	} {
		var events []protocol.Event
		for i, v := range tc.times {
			events = append(events, protocol.Event{Index: i + 1, At: v})
		}
		got := summarizeEvents(events, time.Second, time.Second)
		if got.Median != tc.median {
			t.Fatalf("median %s, expected %s", got.Median, tc.median)
		}
	}
}

func TestCopiedEvidenceIncludesContextAndLimitations(t *testing.T) {
	at := time.Date(2026, 12, 4, 1, 2, 3, 0, time.UTC)
	a := journal.Record{ID: 1, At: at, Kind: "TCP", Target: "fixture.test port 443", Route: "IPv4", State: "OK", LatencyMS: journal.MS(time.Millisecond), Attempts: 5, Success: 5}
	b := a
	b.ID = 2
	b.LatencyMS = journal.MS(3 * time.Millisecond)
	text := historyComparisonText(a, b)
	for _, v := range []string{"2026-12-04T01:02:03Z", "Duration: 1.00 ms", "successes: 5/5", "+2.00 ms", "do not establish a cause"} {
		if !strings.Contains(text, v) {
			t.Fatal(text)
		}
	}
	b.Route = "IPv6"
	if !strings.Contains(historyComparisonText(a, b), "No comparable duration delta") {
		t.Fatal("cross-route delta")
	}
	r := protocol.Report{Started: at, Mode: protocol.HTTP, Target: "https://fixture.test"}
	if !strings.Contains(r.Text(), "Started: 2026-12-04T01:02:03Z") {
		t.Fatal(r.Text())
	}
}
