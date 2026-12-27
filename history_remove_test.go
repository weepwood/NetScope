package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

func TestPickReviewCancelAndRemoveHistory(t *testing.T) {
	a := historyFixture(t, 65)
	l := &a.library
	first, second := l.history.Records[0], l.history.Records[1]
	tt := ui.NewTester(a.view, 800, 560)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
	}
	click("Select…")
	click("Select page")
	if len(l.removal.ids) != journal.PageSize {
		t.Fatal(l.removal)
	}
	click("Deselect page")
	for _, r := range []journal.Record{first, second} {
		click(fmt.Sprintf("Select observation #%d", r.ID))
	}
	click("Review removal…")
	if !l.removal.open || !tt.HasText("Remove 2 · Keep 63") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyF8)
	if a.page != 1 {
		t.Fatal("shortcut dismissed removal")
	}
	captureAdvanced(t, tt, "p14-remove-en")
	click("Cancel")
	if l.removal.open || len(l.removal.ids) != 2 || l.history.Total != 65 || l.db.WritesPending() != 0 {
		t.Fatal("cancel changed data")
	}
	click("Review removal…")
	click("Confirm removal")
	waitDB(t, a)
	if l.history.Total != 63 || l.removal.ids != nil || l.clearPending || l.history.Records[0].ID != second.ID-1 {
		t.Fatal(l.history.Total, l.problem)
	}
	tt.Frame()
	click("Details")
	tt.Advance(300 * time.Millisecond)
	captureAdvanced(t, tt, "p15-history-details")
	captureChinese(t, a, tt, "history-details", "Set as A")
	click("Remove…")
	if !tt.HasText("Remove 1 · Keep 62") {
		t.Fatal(tt.Texts())
	}
	click("Confirm removal")
	waitDB(t, a)
	if l.history.Total != 62 || l.selectedRecord != 0 || l.problem != "" {
		t.Fatal(l.history.Total, l.problem)
	}
}

func TestRemovalReviewScrollAndReopen(t *testing.T) {
	a := historyFixture(t, 65)
	l := &a.library
	tt := ui.NewTester(a.view, 800, 560)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	click("Select…")
	click("Select page")
	click("Review removal…")
	p := &l.removal
	check := func(want string, position float32) {
		t.Helper()
		if !tt.HasText(want) || p.scroll.Y != position || !tt.HasText("Remove 50 · Keep 15") {
			t.Fatalf("expected %s at %v, got %v of %v: %v", want, position, p.scroll.Y, p.scroll.MaxY, tt.Texts())
		}
		b, ok := tt.Find("Remove all 50 selected")
		if !ok || b.Y < 0 || b.Y+b.H > 560 || len(p.rows) != 50 || l.db.WritesPending() != 0 {
			t.Fatal("review changed selection, queued a write or hid confirmation", b)
		}
	}
	check("1–4 / 50", 0)
	tt.Scroll(400, 280, 0, 25)
	tt.Frame()
	check("1–5 / 50", 25)
	click("Next selection group")
	check("5–8 / 50", 4*reviewStride)
	click("Previous selection group")
	check("1–4 / 50", 0)
	tt.Scroll(400, 280, 0, 1e5)
	tt.Frame()
	check("47–50 / 50", 46*reviewStride)
	captureAdvanced(t, tt, "p14-remove-last-en")
	click("Previous selection group")
	check("45–48 / 50", 44*reviewStride)
	click("Next selection group")
	check("47–50 / 50", p.scroll.MaxY)
	click("Cancel")
	click("Review removal…")
	check("1–4 / 50", 0)
	click("Cancel")
	click("Cancel selection")
	if l.removal.ids != nil || l.history.Total != 65 || l.db.Pending() != 0 {
		t.Fatal("cancel affected history")
	}
}

func TestHistoryRemovalRejectsChangedDataAndAbandonedSelection(t *testing.T) {
	a := historyFixture(t, 53)
	l := &a.library
	pick := func() {
		l.removal.ids = map[int64]bool{l.history.Records[0].ID: true}
		a.reviewRemoval(0)
		if !l.removal.open {
			t.Fatal("missing preview")
		}
	}
	pick()
	a.navigate(0)
	a.navigate(1)
	a.removeHistory()
	if l.removal.ids != nil || l.db.Pending() != 0 {
		t.Fatal("selection survived navigation")
	}
	pick()
	ctx := context.Background()
	r := l.history.Records[0]
	if _, err := l.store.Insert(ctx, []journal.Record{r}); err != nil {
		t.Fatal(err)
	}
	a.removeHistory()
	waitDB(t, a)
	if l.history.Total != 54 || l.notice != "Local data changed. Review the selection again." || l.clearPending {
		t.Fatal(l.history.Total, l.notice, l.problem)
	}
	l.movePage(true)
	waitDB(t, a)
	if len(l.history.Records) != 4 {
		t.Fatal(l.history.Total)
	}
	a.prefs.Language = 1
	pick()
	tt := ui.NewTester(a.view, 800, 560)
	tt.SetDark(true)
	captureAdvanced(t, tt, "p14-remove-zh")
	a.removeHistory()
	waitDB(t, a)
	if l.history.Total != 53 || len(l.history.Records) != 3 || len(l.cursors) != 1 {
		t.Fatal("lost position after removal")
	}
	pick()
	if err := l.save([]journal.Record{r}); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	refreshDB(t, a)
	if l.removal.open || l.removal.ids != nil || l.history.Total != 54 {
		t.Fatal("obsolete selection survived refresh")
	}
}
