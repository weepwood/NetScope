package main

import (
	"context"
	"fmt"
	"testing"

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
