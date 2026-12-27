package main

import (
	"runtime"

	"github.com/egoist/mygo/ui"
)

// Keep page IDs only. Never capture editable fields, reports or consent in
// a second history, and apply the same cleanup rules on every transition.
type pageTrail struct {
	back, forward []int
	reveal        bool
	sidebarHeight float32
}

const maxPageTrail = 32

func rememberPage(stack []int, page int) []int {
	if len(stack) == maxPageTrail {
		copy(stack, stack[1:])
		stack = stack[:len(stack)-1]
	}
	return append(stack, page)
}

func (a *workspace) navigate(page int) {
	if page < 0 || page >= len(pages) || a.page == page {
		return
	}
	a.trail.back = rememberPage(a.trail.back, a.page)
	a.trail.forward = nil
	a.changePage(page)
}

func (a *workspace) revisit(forward bool) {
	from, to := &a.trail.back, &a.trail.forward
	if forward {
		from, to = to, from
	}
	if len(*from) == 0 || a.dialogOpen() {
		return
	}
	last := len(*from) - 1
	page := (*from)[last]
	*from = (*from)[:last]
	*to = rememberPage(*to, a.page)
	a.changePage(page)
}

func (a *workspace) changePage(page int) {
	if a.lastTask.page == page {
		a.lastTask = taskReceipt{}
	}
	if a.storage.kind == "preview" || a.storage.kind == "check" {
		a.cancelStorage()
	}
	a.settings.resetRestore()
	a.settings.jumpToPrivacy, a.settings.jumpToBackup = false, false
	a.settings.fileResult = nil
	a.settings.showCheck = false
	a.settings.picker = backupPicker{}
	a.library.exportOpen = false
	a.library.datePicker = historyDatePicker{}
	a.library.removal = observationPicker{}
	a.library.retentionOpen = false
	a.library.resetRetention()
	a.editor = nil
	a.network.revokeTransfer()
	a.tools.revokeEcho()
	if a.page >= 5 && a.page <= 9 {
		a.advanced.forms[a.page-5].clearSignIn()
	}
	a.sessions.revoke()
	if page == sessionPage || a.page == sessionPage {
		a.sessions.tab = 0
		a.sessions.discard, a.sessions.jumpToEvidence = nil, false
		a.sessions.archive.discard()
	}
	if a.page == analysisPage || page == analysisPage {
		a.analysis.discardEvidence()
		a.analysis.anchor = 0
	}
	a.page = page
	a.trail.reveal = true
}

func (a *workspace) dialogOpen() bool {
	return a.commands.open || a.shortcutsOpen || a.editor != nil || a.settings.fileResult != nil || a.settings.confirm || a.settings.showCheck ||
		a.settings.picker.open || a.sessions.archive.confirm || a.sessions.discard != nil || a.library.exportOpen || a.library.datePicker.open || a.library.retentionOpen || a.library.removal.open
}

func (a *workspace) shortcuts(c *ui.Context) {
	// Do not consume keys needed by native text fields or popup controls.
	if a.dialogOpen() {
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) && !c.ShortcutRepeated() {
		a.openCommands()
		return
	}
	if c.Shortcut(0, ui.KeyF1) && !c.ShortcutRepeated() {
		a.shortcutsOpen = true
		return
	}
	if c.FocusTakesText() {
		return
	}
	if c.Shortcut(0, ui.KeyF4) && !c.ShortcutRepeated() {
		a.jumpResults()
		return
	}
	for _, forward := range []bool{false, true} {
		mods, key, _ := pageShortcut(forward)
		mouse := ui.KeyBack
		if forward {
			mouse = ui.KeyForward
		}
		if (c.Shortcut(mods, key) || c.Shortcut(0, mouse)) && !c.ShortcutRepeated() {
			a.revisit(forward)
			return
		}
	}
	if c.Shortcut(0, ui.KeyF6) {
		a.navigate(1)
	}
	if c.Shortcut(0, ui.KeyF7) {
		a.navigate(10)
	}
	if c.Shortcut(0, ui.KeyF8) {
		a.navigate(14)
	}
}

func pageShortcut(forward bool) (ui.Modifiers, ui.Key, string) {
	if runtime.GOOS == "darwin" {
		if forward {
			return ui.Cmd, ui.KeyBracketRight, "⌘]"
		}
		return ui.Cmd, ui.KeyBracketLeft, "⌘["
	}
	if forward {
		return ui.Alt, ui.KeyRight, "Alt+→"
	}
	return ui.Alt, ui.KeyLeft, "Alt+←"
}
