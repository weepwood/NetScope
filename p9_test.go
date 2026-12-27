package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/session"
)

func TestP9AuthorizationLifecycle(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = sessionPage
	a.sessions.target = "http://127.0.0.1:8080"
	a.sessions.authorized = true
	a.sessions.confirmed = a.sessions.config()
	a.sessions.target = "http://127.0.0.1:8081"
	a.startSession()
	if a.sessions.busy {
		t.Fatal("stale authorization accepted")
	}
	a.sessions.authorized = true
	a.sessions.confirmed = a.sessions.config()
	a.navigate(0)
	if a.sessions.authorized || a.sessions.confirmed != (session.Config{}) {
		t.Fatal("navigation did not revoke")
	}
}
func TestP9RealSessionUIAndSave(t *testing.T) {
	a := libraryWorkspace(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer server.Close()
	a.page = sessionPage
	a.sessions.target = server.URL
	a.sessions.family = 1
	tt := ui.NewTester(a.view, 1050, 960)
	if e := tt.Click("I authorize this exact session plan"); e != nil {
		t.Fatal(e)
	}
	if e := tt.Click("Run session"); e != nil {
		t.Fatal(e)
	}
	until := time.Now().Add(8 * time.Second)
	for a.sessions.busy && time.Now().Before(until) {
		a.service(time.Now())
		time.Sleep(20 * time.Millisecond)
	}
	if a.sessions.busy || a.sessions.current == nil || a.sessions.current.State != "Complete" {
		t.Fatal(a.sessions.notice, a.sessions.current)
	}
	waitDB(t, a)
	tt.SetSize(1050, 960)
	if !tt.HasText("Session evidence") || !tt.HasText("Session saved") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p9-session-complete")
	rows, e := a.library.store.Sessions(context.Background())
	if e != nil || len(rows) != 1 || rows[0].ID != a.sessions.current.ID {
		t.Fatal(rows, e)
	}
	if e = tt.Click("Stage 2"); e != nil {
		t.Fatal(e)
	}
	if !tt.HasText("10 successful · 0 failed · 0 excluded") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p9-tcp-detail")
}
func TestP9CrossPageCancelAndPrivacy(t *testing.T) {
	a := libraryWorkspace(t)
	a.library.historyDisabled = true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer server.Close()
	a.page = sessionPage
	a.sessions.target = server.URL
	a.sessions.longTCP = true
	a.sessions.authorized = true
	a.sessions.confirmed = a.sessions.config()
	a.startSession()
	if !a.sessions.busy {
		t.Fatal(a.sessions.notice)
	}
	a.navigate(1)
	tt := ui.NewTester(a.view, 800, 560)
	if e := tt.Click("Cancel session"); e != nil {
		t.Fatal(e)
	}
	until := time.Now().Add(3 * time.Second)
	for a.sessions.busy && time.Now().Before(until) {
		a.service(time.Now())
		time.Sleep(10 * time.Millisecond)
	}
	if a.sessions.busy || a.sessions.current == nil || a.sessions.current.State != "Canceled" {
		t.Fatal(a.sessions.notice, a.sessions.current)
	}
	rows, e := a.library.store.Sessions(context.Background())
	if e != nil || len(rows) > 0 {
		t.Fatal(rows, e)
	}
}
func TestP9RouteMatrixAndStreamRender(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = sessionPage
	r := session.Session{ID: "00000000000000000000000000000001", Plan: session.Plan{Origin: "https://fixture.test", Family: "Auto", Route: true, Stream: true}, Started: time.Now(), Duration: 5 * time.Second, State: "Partial"}
	ms := 12.0
	r.Stages = []session.Stage{
		{Kind: "Connection", State: "OK", Duration: time.Second},
		{Kind: "TCP stability", State: "Partial", Offset: time.Second, Duration: time.Second, TCP: []session.TCPPoint{{Index: 1, At: time.Millisecond, State: "OK", HasRTT: true, RTT: time.Millisecond}, {Index: 2, At: time.Second, State: "Timeout"}}},
		{Kind: "Repeated route", State: "OK", Offset: 2 * time.Second, Duration: time.Second, Rounds: []session.Round{{Number: 1, State: "OK", Reached: true, Hops: []session.Hop{{TTL: 1, Unanswered: true}, {TTL: 2, RTTMS: &ms, Addresses: []string{"127.0.0.1"}}}}}},
		{Kind: "Protocol observation", State: "Partial", Offset: 3 * time.Second, Duration: 2 * time.Second, Observations: []session.Observation{{Route: "Direct", State: "Complete", Total: 2 * time.Second, Reads: 2, MaxReadGap: time.Second, ReadSamples: []session.Read{{At: time.Millisecond, Bytes: 10}, {At: time.Second + time.Millisecond, Bytes: 20}}, Events: []session.Read{{At: time.Millisecond, Bytes: 3}, {At: time.Second + time.Millisecond, Bytes: 4}}}}},
	}
	a.sessions.current = &r
	a.sessions.stage = 2
	tt := ui.NewTester(a.view, 1050, 1300)
	if !tt.HasText("Round / hop observations") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p9-route-matrix")
	a.sessions.stage = 3
	tt.SetSize(1050, 1300)
	if !tt.HasText("Application body reads") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p9-stream-evidence")
}
func TestP9SessionNativeMatrix(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = sessionPage
	for lang := 0; lang < 2; lang++ {
		a.prefs.Language = lang
		for _, dark := range []bool{false, true} {
			for _, size := range [][2]int{{1050, 720}, {800, 560}} {
				tt := ui.NewTester(a.view, size[0], size[1])
				tt.SetDark(dark)
				if !tt.HasText(a.tr("Diagnostic sessions")) || !tt.HasText(a.tr("Diagnostic plan")) {
					t.Fatal(tt.Texts())
				}
				captureAdvanced(t, tt, fmt.Sprintf("p9-session-%d-%t-%d", lang, dark, size[0]))
			}
		}
	}
}
