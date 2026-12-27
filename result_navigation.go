package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Each tool tracks only its viewport, never a copy of the result or inputs.
type resultViewport struct {
	scroll                ui.ScrollState
	available, seen, jump bool
}

func (v *resultViewport) action() string {
	if !v.available || v.scroll.MaxY <= 1 {
		return ""
	}
	if v.scroll.Y > 1 {
		return "Back to inputs"
	}
	return "Jump to results"
}

func (v *resultViewport) toggle() {
	switch v.action() {
	case "Jump to results":
		v.jump = true
	case "Back to inputs":
		v.scroll.Y = 0
	}
}

// Mark the first rendered result rather than guessing the form height. This
// works with wrapping, different system fonts and dynamically expanded forms.
func (v *resultViewport) mark(first ui.Element) ui.Element {
	if !v.seen && v.jump {
		first.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
	}
	v.seen = true
	return first
}

func (v *resultViewport) finish(c *ui.Context) {
	if v.available != v.seen {
		v.available = v.seen
		// The header is laid out before scroll bounds are updated.
		c.After(16 * time.Millisecond)
	}
	v.jump, v.seen = false, false
}

func (a *workspace) jumpResults() {
	if a.page == sessionPage {
		s := &a.sessions
		if s.tab != 0 || s.current == nil {
			return
		}
		if s.scroll.Y > 1 {
			s.scroll.Y = 0
		} else {
			s.jumpToEvidence = true
		}
		return
	}
	a.readers[a.page].toggle()
}

// Status bar actions are explicit destinations. Ordinary Back/Forward and
// sidebar navigation retain the reader's position instead.
func (a *workspace) openActivity(page int, result bool) {
	a.navigate(page)
	switch page {
	case 1:
		a.library.scroll.Y = 0
	case 10:
		a.library.revealScheduledMonitor()
	case 14:
		a.settings.jumpToBackup = a.storage.kind != "reopen" && a.storage.kind != "check" && !a.library.reloading
		a.settings.scroll.Y = 0
	case sessionPage:
		s := &a.sessions
		if s.tab != 0 {
			s.tab = 0
			s.archive.discard()
			s.resetReport()
		}
		s.scroll.Y = 0
		s.jumpToEvidence = result && s.current != nil && s.failedSave == nil
	case 0, 3, 4, 5, 6, 7, 8, 9, 11, 12, 13:
		reader := &a.readers[page]
		reader.scroll.Y, reader.jump = 0, result
		if page == 12 && a.network.lastLab {
			reader.jump, a.network.revealLab = false, true
		}
	}
}
