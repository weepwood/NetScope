package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/diagnostic"
	"netscope/internal/journal"
)

func TestQuickReuseDoesNotInheritProxyOrPayload(t *testing.T) {
	for _, page := range []int{5, 6} {
		a := &workspace{target: "https://new.test:8443/path?key=private"}
		a.prefs = journal.DefaultPreferences()
		a.applyPreferences()
		f := a.advanced.form(page)
		*f = advancedForm{initialized: true, target: "old.test", proxy: "http://old-proxy.test:8080", user: "draft", password: "draft",
			message: "old text", auth: true, compare: true, http1: true, http3: true, localDNS: true, repeat: true, deadline: 2}
		a.openCommands()
		a.commands.reuse = true
		a.chooseCommand(page)
		target := "https://new.test:8443"
		if page == 6 {
			target = "new.test:8443"
		}
		if *f != (advancedForm{initialized: true, target: target, deadline: a.prefs.Deadline}) || a.anyBusy() {
			t.Fatalf("reused target inherited earlier form state on page %d", page)
		}
	}
	a := &workspace{target: "https://new.test"}
	a.tools.holdEcho = true
	a.openCommands()
	a.commands.reuse = true
	a.chooseCommand(3)
	if a.tools.holdEcho || a.tools.holdEchoAuthorized || a.anyBusy() {
		t.Fatal("new target inherited an active echo request")
	}
}

func TestNavigationClearsUnsubmittedSignIn(t *testing.T) {
	a := &workspace{page: 7}
	f := a.advanced.form(7)
	f.auth, f.user, f.password = true, "draft", "draft"
	f.proxy = "http://fixture.test:8080"
	a.navigate(1)
	if f.user != "" || f.password != "" || f.proxy == "" {
		t.Fatal("proxy credentials survived navigation or endpoint was lost")
	}
	a.navigate(sessionPage)
	s := &a.sessions
	s.user, s.password, s.authorized = "draft", "draft", true
	s.confirmed = s.config()
	a.navigate(0)
	if s.user != "" || s.password != "" || s.authorized || s.confirmed.Password != "" || s.confirmed.Username != "" {
		t.Fatal("session credentials survived navigation")
	}
}

func TestProxyEditOrOptOutClearsSignIn(t *testing.T) {
	a := &workspace{page: 7}
	f := a.advanced.form(7)
	f.proxy = "http://fixture.test:80"
	f.auth, f.user, f.password = true, "draft", "draft"
	tt := ui.NewTester(a.view, 1050, 850)
	if err := tt.Click("Proxy credentials"); err != nil {
		t.Fatal(err)
	}
	if f.auth || f.user != "" || f.password != "" {
		t.Fatal("disabling proxy authentication retained the form credentials")
	}
	if err := tt.Click("Proxy credentials"); err != nil {
		t.Fatal(err)
	}
	f.user, f.password = "draft", "draft"
	old := f.proxy
	if err := tt.Click("Proxy endpoint"); err != nil {
		t.Fatal(err)
	}
	tt.Type("1")
	if old == f.proxy || f.user != "" || f.password != "" || a.anyBusy() {
		t.Fatal("editing the proxy did not invalidate the previous sign-in")
	}
}

func TestSessionProxyEditClearsSignInAndConsent(t *testing.T) {
	a := &workspace{page: sessionPage}
	s := &a.sessions
	s.target, s.proxy, s.user, s.password = "https://session.test", "http://fixture.test:80", "draft", "draft"
	s.authorized, s.confirmed = true, s.config()
	old := s.proxy
	tt := ui.NewTester(a.view, 1050, 850)
	if err := tt.Click("Optional proxy"); err != nil {
		t.Fatal(err)
	}
	tt.Type("1")
	if old == s.proxy || s.user != "" || s.password != "" || s.authorized || s.confirmed.Password != "" || a.anyBusy() {
		t.Fatal("editing the session proxy retained credentials or consent")
	}
}

func TestPersistentHistoryHasNoHiddenFallbackCopy(t *testing.T) {
	a := libraryWorkspace(t)
	a.done = make(chan diagnostic.Report, 1)
	a.running = true
	a.done <- diagnostic.Report{Target: "https://fixture.test", Started: time.Now(), StatusCode: 200}
	a.collect()
	waitDB(t, a)
	if n, err := a.library.store.Count(t.Context()); err != nil || n != 1 || a.report == nil || len(a.history) != 0 {
		t.Fatalf("persistent=%d fallback=%d, error=%v", n, len(a.history), err)
	}
}

func TestEditingWebSocketEndpointDropsOldDraft(t *testing.T) {
	a := &workspace{page: 9}
	f := a.advanced.form(9)
	f.target, f.message = "wss://previous.test/", "fixture payload"
	tt := ui.NewTester(a.view, 1050, 850)
	if err := tt.Click("Protocol target"); err != nil {
		t.Fatal(err)
	}
	tt.Type("x")
	if f.target == "wss://previous.test/" || f.message != "" || a.advanced.busy || !tt.HasText("Message draft cleared after the endpoint changed") {
		t.Fatal("old message survived an endpoint edit or user feedback was missing")
	}
}
