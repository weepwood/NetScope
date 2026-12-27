package main

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestP10PlanAndEchoAuthorization(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = sessionPage
	a.sessions.target = "https://localhost"
	a.sessions.authorized = true
	a.sessions.confirmed = a.sessions.config()
	a.sessions.http3 = true
	a.startSession()
	if a.sessions.busy {
		t.Fatal("stale session consent")
	}
	a.navigate(3)
	a.tools.host = "127.0.0.1"
	a.tools.port = "12345"
	a.tools.mode = 2
	a.tools.holdEcho = true
	a.tools.startProbe()
	if a.tools.busy {
		t.Fatal("echo without authorization")
	}
	c, e := a.tools.holdConfig()
	if e != nil {
		t.Fatal(e)
	}
	a.tools.holdEchoAuthorized = true
	a.tools.holdEchoConfig = c
	a.tools.port = "12346"
	a.tools.startProbe()
	if a.tools.busy {
		t.Fatal("stale echo consent")
	}
	a.navigate(4)
	if a.tools.holdEchoAuthorized {
		t.Fatal("navigation did not revoke")
	}
}
func TestP10NativeControls(t *testing.T) {
	a := libraryWorkspace(t)
	a.page = 5
	tt := ui.NewTester(a.view, 1050, 850)
	if e := tt.Click("HTTP/3 only (QUIC)"); e != nil {
		t.Fatal(e)
	}
	if !a.advanced.form(5).http3 || !tt.HasText("Direct HTTPS over QUIC only; no TCP fallback, proxy or 0-RTT.") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p10-http3")
	a.navigate(11)
	tt.SetSize(1050, 850)
	if e := tt.Click("Native ICMP route"); e != nil {
		t.Fatal(e)
	}
	if a.network.nativeRoute != (runtime.GOOS != "windows") || !tt.HasText("Route Trace") {
		t.Fatalf("native route checkbox on %s: %v", runtime.GOOS, a.network.nativeRoute)
	}
	captureAdvanced(t, tt, "p10-native-route")
	a.navigate(16)
	a.sessions.target = "https://localhost"
	a.sessions.http3 = true
	tt.SetSize(1050, 850)
	if !tt.HasText("Skip TCP samples") || !tt.HasText("Diagnostic sessions") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p10-plan")
	if err := tt.Click("Repeated route (3 rounds)"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Native ICMP route"); err != nil {
		t.Fatal(err)
	}
	if a.sessions.nativeRoute != (runtime.GOOS != "windows") {
		t.Fatalf("session route checkbox on %s: %v", runtime.GOOS, a.sessions.nativeRoute)
	}
	a.navigate(3)
	a.tools.mode = 2
	a.tools.holdEcho = true
	tt.SetSize(1050, 850)
	if !tt.HasText("I authorize this exact echo endpoint") || !tt.HasText("Connectivity") || a.tools.canStartProbe() {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "p10-active-echo")
}
