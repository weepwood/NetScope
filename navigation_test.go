package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPageTrailBranchesAndReusesNavigationCleanup(t *testing.T) {
	a := &workspace{}
	a.navigate(7)
	f := a.advanced.form(7)
	f.auth, f.user, f.password = true, "draft", "draft"
	a.navigate(7)
	a.navigate(-1)
	a.navigate(len(pages))
	a.revisit(false)
	if a.page != 0 || f.user != "" || f.password != "" || len(a.trail.back) != 0 {
		t.Fatal("navigation did not drop transient input or recorded a duplicate page")
	}
	a.revisit(true)
	if a.page != 7 || f.user != "" || f.password != "" || a.anyBusy() {
		t.Fatal("forward replayed a sensitive draft or a request")
	}
	a.revisit(false)
	a.navigate(1)
	a.revisit(true)
	if a.page != 1 || len(a.trail.forward) != 0 {
		t.Fatal("new branch did not replace forward entries")
	}
	for i := 0; i < maxPageTrail*3; i++ {
		a.navigate(i % 2)
	}
	if len(a.trail.back) != maxPageTrail {
		t.Fatal("unbounded page history")
	}
	for i := 0; i <= maxPageTrail; i++ {
		a.revisit(false)
	}
	if len(a.trail.forward) != maxPageTrail || len(a.trail.back) != 0 {
		t.Fatal("wrong history bounds")
	}
}

func TestPageTrailKeyboardHelpAndTextFocus(t *testing.T) {
	a := libraryWorkspace(t)
	tt := ui.NewTester(a.view, 800, 560)
	tt.Key(0, ui.KeyF8)
	tt.Key(0, ui.KeyF1)
	if !a.shortcutsOpen || !tt.HasText("Open selected tool") {
		t.Fatal(tt.Texts())
	}
	back, bk, _ := pageShortcut(false)
	forward, fw, _ := pageShortcut(true)
	tt.Key(back, bk)
	tt.Key(0, ui.KeyF6)
	tt.Key(ui.Cmd, ui.KeyK)
	if a.page != 14 || a.commands.open {
		t.Fatal("shortcut crossed a modal")
	}
	captureAdvanced(t, tt, "p14-shortcuts-en")
	tt.Key(0, ui.KeyEscape)
	tt.Key(back, bk)
	if a.page != 0 {
		t.Fatal("back", a.page)
	}
	tt.Key(forward, fw)
	if a.page != 14 {
		t.Fatal("forward", a.page)
	}
	if err := tt.Click("Back"); err != nil || a.page != 0 {
		t.Fatal(err, a.page, tt.Texts())
	}
	if err := tt.Click("Target URL"); err != nil {
		t.Fatal(err)
	}
	tt.Key(forward, fw)
	tt.Key(0, ui.KeyF7)
	if a.page != 0 {
		t.Fatal("editing was interrupted")
	}
	if err := tt.Click("Forward"); err != nil || a.page != 14 {
		t.Fatal(err, a.page)
	}
}

func TestCommandCursorFilteringAndSubmit(t *testing.T) {
	a := libraryWorkspace(t)
	a.target = "https://private.fixture.test/never-index-me"
	for key, want := range map[string]int{"导出": 1, "F6": 1, "backup": 14, "恢复": 14, "隐私": 14, "证书": 6, "a/b": analysisPage, "归档": sessionPage, "诊断工具 连接": 0} {
		if ids := a.commandMatches(key); len(ids) == 0 || ids[0] != want {
			t.Errorf("%q: %v", key, ids)
		}
	}
	if ids := a.commandMatches("never-index-me"); len(ids) != 0 {
		t.Fatal(ids)
	}
	tt := ui.NewTester(a.view, 800, 560)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Key(0, ui.KeyUp)
	if a.commands.cursor != len(pages)-1 {
		t.Fatal("wrap", a.commands, tt.Texts())
	}
	tt.Type("inspector")
	ids := a.commandMatches("inspector")
	if a.commands.cursor != 0 || len(ids) < 2 {
		t.Fatal(ids, a.commands)
	}
	tt.Key(0, ui.KeyDown)
	if a.commands.cursor != 1 {
		t.Fatal("next", a.commands)
	}
	captureAdvanced(t, tt, "p14-command-en")
	tt.Key(0, ui.KeyEnter)
	if a.commands.open || a.page != ids[1] || a.anyBusy() {
		t.Fatal(a.commands, a.page, ids)
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("no-such-action")
	tt.Key(0, ui.KeyEnter)
	if !a.commands.open || !tt.HasText("No matching tools") || a.page != ids[1] {
		t.Fatal("empty matches navigated")
	}
}

func TestCompactSidebarReachability(t *testing.T) {
	for _, lang := range []int{0, 1} {
		a := libraryWorkspace(t)
		a.prefs.Language = lang
		tt := ui.NewTester(a.view, 800, 560)
		for _, group := range navigation {
			for _, id := range group.pages {
				label := a.tr(pages[id].label)
				if err := tt.Click(label); err != nil || a.page != id {
					t.Fatalf("language %d, %s, page %d: %v", lang, label, a.page, err)
				}
			}
		}
		if lang == 1 {
			tt.SetDark(true)
			captureAdvanced(t, tt, "p14-compact-zh")
			tt.SetSize(1050, 720)
			tt.Key(ui.Cmd, ui.KeyK)
			tt.Type("备份")
			captureAdvanced(t, tt, "p14-command-zh")
		}
	}
}

func TestSidebarEndpointsAtEveryDensity(t *testing.T) {
	for _, lang := range []int{0, 1} {
		a := libraryWorkspace(t)
		a.prefs.Language = lang
		tt := ui.NewTester(a.view, 1050, 720)
		tt.SetLocale(a.languageTag())
		// Click the last entry first. Walking down the list would scroll
		// selected items into view and could mask an offscreen footer.
		for _, height := range []int{720, 710, 709, 690, 610, 609, 560, 800, 900} {
			tt.SetSize(1050, height)
			for _, id := range []int{2, 0, 14, 0} {
				label := a.tr(pages[id].label)
				if err := tt.Click(label); err != nil || a.page != id {
					t.Fatalf("height %d, language %d, %q: %v (page %d)", height, lang, label, err, a.page)
				}
				waitDB(t, a)
				tt.Frame()
			}
		}
	}
}
