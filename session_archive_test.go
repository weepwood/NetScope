package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/session"
)

func archivedFixture(i int) session.Session {
	return session.Session{
		ID: fmt.Sprintf("%08x%024x", i, i), Plan: session.Plan{Origin: fmt.Sprintf("https://service-%02d.test", i), Family: "IPv4"},
		Started: time.Now().Truncate(time.Hour).Add(time.Duration(i-120) * time.Second), Duration: time.Second, State: "Canceled",
		Stages: []session.Stage{{Kind: "Connection", State: "Skipped"}, {Kind: "TCP stability", State: "Skipped"}},
	}
}

func archiveUI(t *testing.T, n int) (*workspace, *ui.Tester) {
	t.Helper()
	a := libraryWorkspace(t)
	for i := 1; i <= n; i++ {
		if err := a.library.store.SaveSession(t.Context(), archivedFixture(i)); err != nil {
			t.Fatal(err)
		}
	}
	a.navigate(sessionPage)
	tt := ui.NewTester(a.view, 1050, 720)
	if err := tt.Click("Saved sessions"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	tt.SetSize(1050, 720)
	return a, tt
}

func TestArchiveClearRejectsChangedList(t *testing.T) {
	a, tt := archiveUI(t, 1)
	if err := tt.Click("Clear saved sessions"); err != nil {
		t.Fatal(err)
	}
	if err := a.library.store.SaveSession(t.Context(), archivedFixture(2)); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Confirm clear sessions"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	if got, err := a.library.store.Sessions(t.Context()); err != nil || len(got) != 2 {
		t.Fatal("the confirmation for one session deleted the newly saved session", len(got), err)
	}
	tt.SetSize(1050, 720)
	waitDB(t, a)
	tt.SetSize(1050, 720)
	if !tt.HasText("saved sessions changed, review the list again") || len(a.sessions.archive.saved) != 2 || a.sessions.archive.confirm {
		t.Fatal("the changed list was not refreshed", tt.Texts())
	}
}

func TestArchiveClearPreservesMemoryOnlySession(t *testing.T) {
	a, tt := archiveUI(t, 1)
	memory := archivedFixture(77)
	a.sessions.current = &memory
	tt.SetSize(1050, 720)
	for _, button := range []string{"Clear saved sessions", "Confirm clear sessions"} {
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
	}
	waitDB(t, a)
	if a.sessions.current == nil || a.sessions.current.ID != memory.ID {
		t.Fatal("clearing saved sessions discarded an unrelated in-memory session")
	}
	if rows, err := a.library.store.Sessions(t.Context()); err != nil || len(rows) != 0 {
		t.Fatal("reviewed sessions were not cleared", len(rows), err)
	}
}

func TestArchiveSearchMatchesDisplayedDateAndTranslatedState(t *testing.T) {
	a, _ := archiveUI(t, 1)
	a.prefs.Language = 1
	ar := &a.sessions.archive
	for _, q := range []string{"已取消", "canceled", "IPv4", ar.saved[0].Started.Local().Format("2006-01-02 15:04:05"), ar.saved[0].ID[:8]} {
		ar.search = q
		a.filterArchive()
		if len(ar.matches) != 1 {
			t.Fatal(q, ar.matches)
		}
	}
}

func TestArchivePageInspectBackAndReuse(t *testing.T) {
	a, tt := archiveUI(t, 23)
	ar := &a.sessions.archive
	if len(ar.saved) != 23 || len(ar.matches) != 23 || ar.detail != nil || !tt.HasText("Page 1 / 3 · 23 of 23 sessions") {
		t.Fatal("archive did not load summaries", tt.Texts())
	}
	tt.SetSize(800, 560)
	if err := tt.Click("Older"); err != nil {
		t.Fatal(err)
	}
	if ar.page != 1 || !tt.HasText("https://service-13.test") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Inspect session"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	tt.SetSize(800, 560)
	if ar.detail == nil || ar.detail.Plan.Origin != "https://service-13.test" || !tt.HasText("Session evidence") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Back to list"); err != nil {
		t.Fatal(err)
	}
	if ar.detail != nil || ar.page != 1 || !tt.HasText("Page 2 / 3 · 23 of 23 sessions") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Search sessions"); err != nil {
		t.Fatal(err)
	}
	tt.Type("service-17")
	if len(ar.matches) != 1 || ar.page != 0 {
		t.Fatal("archive search did not reset to the first page", tt.Texts())
	}
	if err := tt.Click("Inspect session"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	tt.SetSize(1050, 720)
	if err := tt.Click("Reuse saved plan"); err != nil {
		t.Fatal(err)
	}
	if a.sessions.tab != 0 || ar.detail != nil || ar.loaded || len(ar.saved) != 0 || a.sessions.target != "https://service-17.test" || a.sessions.authorized || a.anyBusy() {
		t.Fatal("reuse must copy only the plan, drop cached evidence, and require a fresh confirmation")
	}
}

func TestArchiveReviewScopeAndCancel(t *testing.T) {
	a, tt := archiveUI(t, 12)
	ar := &a.sessions.archive
	a.prefs.Language = 1
	tt.SetSize(1050, 720)
	captureAdvanced(t, tt, "archive-list-zh")
	tt.SetSize(800, 560)
	tt.SetDark(true)
	captureAdvanced(t, tt, "archive-list-narrow-zh")
	if err := tt.Click("搜索会话"); err != nil {
		t.Fatal(err)
	}
	tt.Type("service-09")
	if err := tt.Click("清空已保存会话"); err != nil {
		t.Fatal(err)
	}
	if !ar.confirm || !tt.HasText("确定删除全部 12 个已保存会话？") || !tt.HasText("搜索仅匹配 1 个会话。搜索范围外的会话也将删除。") {
		t.Fatal(tt.Texts())
	}
	captureAdvanced(t, tt, "archive-clear-zh")
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if ar.confirm || a.library.db.WritesPending() != 0 {
		t.Fatal("canceled a destructive operation but a write was queued")
	}
	if err := tt.Click(a.tr("Remove")); err != nil {
		t.Fatal(err)
	}
	if ar.remove == nil || ar.remove.Origin != "https://service-09.test" || !tt.HasText("移除此会话？") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click(a.tr("Confirm remove")); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	tt.SetSize(800, 560)
	waitDB(t, a)
	tt.SetSize(800, 560)
	if ar.confirm || len(ar.saved) != 11 || len(ar.matches) != 0 || !tt.HasText("无匹配会话") {
		t.Fatal("remove must preserve all other sessions", tt.Texts())
	}
}

func TestArchiveRevokesSignInAndDiscardsLateDetail(t *testing.T) {
	a, tt := archiveUI(t, 1)
	if err := tt.Click("Current session"); err != nil {
		t.Fatal(err)
	}
	s := &a.sessions
	s.proxy, s.user, s.password = "http://proxy.test:80", "draft", "draft"
	s.authorized, s.confirmed = true, s.config()
	if err := tt.Click("Saved sessions"); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	if s.authorized || s.user != "" || s.password != "" || s.confirmed != (session.Config{}) || len(s.archive.saved) != 1 {
		t.Fatal("archive inherited sign-in details or consent")
	}
	a.readArchive(&s.archive.saved[0])
	a.navigate(1)
	waitDB(t, a)
	if s.archive.loading || s.archive.loaded || s.archive.detail != nil || len(s.archive.saved) != 0 || s.archive.confirm || s.tab != 0 {
		t.Fatal("a delayed inspection re-populated a closed page")
	}
}

func TestArchiveClearAlsoDismissesTheDeletedCurrentCopy(t *testing.T) {
	a, tt := archiveUI(t, 1)
	current := archivedFixture(1)
	a.sessions.current = &current
	for _, button := range []string{"Clear saved sessions", "Confirm clear sessions"} {
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
	}
	waitDB(t, a)
	if a.sessions.current != nil {
		t.Fatal("the deleted session is still visible as the current result")
	}
	if got, err := a.library.store.Sessions(t.Context()); err != nil || len(got) != 0 {
		t.Fatal("clear did not remove reviewed sessions", len(got), err)
	}
}
