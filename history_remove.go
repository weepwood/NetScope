package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

// A selection exists only on one visible page. The confirmation owns a fixed
// slice of the reviewed rows; it never follows a changing query or cursor.
type observationPicker struct {
	ids    map[int64]bool
	review journal.ClearReview
	rows   []journal.Record
	scroll ui.ScrollState
	open   bool
}

func (a *workspace) mayRemoveHistory() bool {
	l := &a.library
	return a.page == 1 && !a.storageLocked() && !l.dirty && !l.refreshPending && !l.unapplied() && !l.clearPending &&
		len(l.history.Records) > 0
}

func (a *workspace) reviewRemoval(single int64) {
	if !a.mayRemoveHistory() {
		return
	}
	l := &a.library
	p := &l.removal
	if p.open {
		return
	}
	var rows []journal.Record
	for _, r := range l.history.Records {
		if single > 0 && r.ID == single || single == 0 && p.ids[r.ID] {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 || single == 0 && len(rows) != len(p.ids) {
		return
	}
	p.review, p.rows, p.open = l.history.ClearReview, rows, true
	p.scroll = ui.ScrollState{}
}

func (a *workspace) removeHistory() {
	l := &a.library
	p := &l.removal
	if !p.open || !a.mayRemoveHistory() || len(p.rows) == 0 || p.review != l.history.ClearReview {
		return
	}
	review, rows := p.review, p.rows
	l.removal = observationPicker{}
	l.clearPending = true
	job := journalJob{kind: "remove selected observations", write: true, run: func(ctx context.Context, s *journal.Store) (any, error) {
		return nil, s.RemoveReviewed(ctx, review, rows)
	}}
	job.apply = func(_ any, err error) {
		l.clearPending = false
		if errors.Is(err, journal.ErrHistoryChanged) {
			l.notice = "Local data changed. Review the selection again."
		} else if err != nil {
			l.fail(err)
			l.notice = "Could not remove observations. No changes were saved."
			return
		} else {
			l.notice = "Selected observations removed"
		}
		a.analysis.discardEvidence()
		// A trend or detail cached before the delete must not be painted
		// while the worker reloads the current page.
		l.latest, l.series = nil, nil
		l.trendIndex = 0
		l.trendWindow.reset()
		l.reloadHistory()
	}
	if err := l.db.submitOrError(job); err != nil {
		l.clearPending = false
		l.fail(err)
	}
}

func (a *workspace) removalToolbar(c *ui.Context) {
	l := &a.library
	p := &l.removal
	t := c.Theme()
	n := len(l.history.Records)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
		all := len(p.ids) == n && n > 0
		title := "Select page"
		if all {
			title = "Deselect page"
		}
		if ui.Button(c, a.tr(title)).Clicked() {
			p.ids = make(map[int64]bool, n)
			if !all {
				for _, r := range l.history.Records {
					p.ids[r.ID] = true
				}
			}
		}
		ui.Textf(c, a.tr("Selected %d / %d"), len(p.ids), n).FontSize(12).Bold()
		ui.Spacer(c)
		if ui.Button(c, a.tr("Cancel selection")).Clicked() {
			*p = observationPicker{}
		}
		if ui.Button(c, a.tr("Review removal…")).TextColor(t.Danger).Disabled(len(p.ids) == 0 || !a.mayRemoveHistory()).Clicked() {
			a.reviewRemoval(0)
		}
	})
}

func (a *workspace) removalCheck(c *ui.Context, r journal.Record) {
	p := &a.library.removal
	selected := p.ids[r.ID]
	label := fmt.Sprintf(a.tr("Select observation #%d"), r.ID)
	if ui.Checkbox(c.Key("pick"), &selected, "").Label(label).Tooltip(label).Changed() {
		if selected {
			p.ids[r.ID] = true
		} else {
			delete(p.ids, r.ID)
		}
	}
}

const (
	reviewRows      = 4
	reviewRowHeight = 54
	reviewGap       = 6
	reviewStride    = reviewRowHeight + reviewGap
	reviewHeight    = reviewRows*reviewStride - reviewGap
)

func (a *workspace) removalSummary(c *ui.Context, p *observationPicker) {
	n := len(p.rows)
	ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Textf(c, a.tr("Remove %d · Keep %d"), n, p.review.Total-n).FontSize(13).TextColor(c.Theme().Danger).Bold().Grow(1)
		if n <= reviewRows {
			return
		}
		// Align button jumps with whole rows, even after a partial wheel
		// scroll. The last group may overlap the preceding one.
		y := max(0, min(int(p.scroll.Y+0.5), (n-reviewRows)*reviewStride))
		// Include only rows intersecting the viewport, not the gaps.
		first := (y+reviewGap)/reviewStride + 1
		last := (y + reviewHeight + reviewStride - 1) / reviewStride
		step := func(label string, icon *ui.SVG, to int) {
			b := ui.Button(c.Key(label), "").Label(a.tr(label)).Tooltip(a.tr(label)).Size(30, 28).Padding(0).Disabled(y == to*reviewStride)
			b.Children(func() { ui.Icon(c, icon).FontSize(16) })
			if b.Clicked() {
				p.scroll.Y = float32(to * reviewStride)
			}
		}
		const groupHeight = reviewRows * reviewStride
		step("Previous selection group", backIcon, max(0, (y-1)/groupHeight*reviewRows))
		ui.Textf(c, "%d–%d / %d", first, last, n).FontSize(12).FontFeatures("tnum")
		step("Next selection group", nextIcon, min(n-reviewRows, (y/groupHeight+1)*reviewRows))
	})
}

func (a *workspace) removalDialog(c *ui.Context) {
	p := &a.library.removal
	t := c.Theme()
	ui.Modal(c.Key("remove-review"), &p.open, func() {
		ui.Column(c).Width(448).MaxWidthPercent(94).Gap(12).Children(func() {
			ui.Text(c, a.tr("Remove selected observations?")).FontSize(17).Bold()
			a.removalSummary(c, p)
			height := min(reviewHeight, len(p.rows)*reviewStride-reviewGap)
			ui.Scroll(c.Key("remove-observations")).TrackScroll(&p.scroll).KeepScrollbars(true).Height(float32(height)).Gap(reviewGap).Children(func() {
				for _, r := range p.rows {
					ui.Column(c.Key(fmt.Sprint(r.ID))).Height(reviewRowHeight).Padding(8, 14, 8, 8).Gap(4).Background(t.Background).Radius(6).Children(func() {
						kind := a.tr(r.Kind)
						if r.HTTPStatus > 0 {
							if r.Kind != "HTTP" {
								kind += " · HTTP"
							}
							kind += fmt.Sprintf(" %d", r.HTTPStatus)
						}
						ui.Text(c, kind+" · "+r.Target).FontSize(12).Bold().SingleLine().Tooltip(r.Target)
						detail := fmt.Sprintf("#%d · %s · %s", r.ID, a.tr(r.State), a.observationStamp(r, "2006-01-02 15:04:05"))
						ui.Text(c, detail).FontSize(11).SingleLine().TextColor(t.TextMuted).Tooltip(detail)
					})
				}
			})
			ui.Text(c, a.tr("This cannot be undone. Trends will update. Sessions, monitors, presets and files are kept.")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, a.tr("Cancel")).Clicked() {
					p.open = false
				}
				confirm := a.tr("Confirm removal")
				if len(p.rows) > reviewRows {
					confirm = fmt.Sprintf(a.tr("Remove all %d selected"), len(p.rows))
				}
				if ui.Button(c, confirm).TextColor(t.Danger).Disabled(!a.mayRemoveHistory() || p.review != a.library.history.ClearReview).Clicked() {
					a.removeHistory()
				}
			})
		})
	})
	if !p.open {
		p.review, p.rows = journal.ClearReview{}, nil
	}
}
