package main

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

var retentionDays = []int{7, 30, 90}

func (l *libraryState) openRetention() {
	l.retentionOpen = true
	l.resetRetention()
}

func (l *libraryState) resetRetention() {
	l.confirmClear = false
	l.clearReview = journal.ClearReview{}
	l.confirmRetention = 0
	l.retentionImpact = journal.RetentionImpact{}
	for i, days := range retentionDays {
		if l.days == days {
			l.retentionChoice = i
		}
	}
}

func (a *workspace) retentionDialog(c *ui.Context) {
	l := &a.library
	t := c.Theme()
	locked := a.storageLocked() || l.dirty
	ui.Modal(c.Key("history-retention"), &l.retentionOpen, func() {
		ui.Column(c).Width(452).MaxWidthPercent(95).Gap(12).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Data retention")).FontSize(18).Bold()
				ui.Spacer(c)
				ui.Textf(c, a.tr("Current %d days"), l.days).FontSize(11).TextColor(t.TextMuted)
			})
			ui.Text(c, a.tr("Observations and saved sessions share this setting. Backup and export files are kept separately.")).FontSize(12).TextColor(t.TextMuted)
			if l.scheduler.EnabledCount() > 0 || a.anyBusy() {
				ui.Text(c, a.tr("Pause monitors and wait for active tasks to finish before changing local data.")).FontSize(12).TextColor(t.Warning)
			}
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if ui.Segmented(c.Key("retention"), &l.retentionChoice, a.tr("7 days"), a.tr("30 days"), a.tr("90 days")).Label(a.tr("Retention")).Disabled(locked || l.confirmClear).Changed() {
					l.confirmRetention = 0
					l.retentionImpact = journal.RetentionImpact{}
				}
				days := retentionDays[l.retentionChoice]
				if l.confirmRetention == 0 && ui.Button(c, a.tr("Apply retention")).Disabled(locked || l.confirmClear || days == l.days).Clicked() {
					if days < l.days {
						a.previewRetention(days)
					} else {
						a.changeRetention(days)
					}
				}
			})
			if l.confirmRetention > 0 {
				if l.retentionImpact.Days != l.confirmRetention {
					ui.Text(c, a.tr("Checking expired data…")).FontSize(12).TextColor(t.TextMuted)
				} else {
					ui.Textf(c, a.tr("Expired observations %d · Expired sessions %d"), l.retentionImpact.Records, l.retentionImpact.Sessions).FontSize(12).Bold().TextColor(t.Warning)
					ui.Row(c).Gap(8).Children(func() {
						if ui.Button(c, a.tr("Cancel")).Clicked() {
							l.resetRetention()
						}
						if ui.Button(c, a.tr("Confirm shorter retention")).TextColor(t.Danger).Disabled(locked).Clicked() {
							a.changeRetention(l.confirmRetention)
						}
					})
				}
			}
			ui.Divider(c)
			if l.confirmClear {
				ui.Textf(c, a.tr("Delete all %d observations, including those outside the current filters?"), l.clearReview.Total).FontSize(13).Bold()
				ui.Text(c, a.tr("Sessions, monitors, presets, backups and exports will remain.")).FontSize(12).TextColor(t.TextMuted)
			}
			ui.Row(c).Gap(8).Children(func() {
				if l.confirmClear {
					if ui.Button(c, a.tr("Cancel clear")).Clicked() {
						l.confirmClear = false
					}
					if ui.Button(c, a.tr("Confirm clear")).TextColor(t.Danger).Disabled(locked || l.clearPending).Clicked() {
						a.clearReviewed()
					}
				} else if ui.Button(c, a.tr("Clear all records")).TextColor(t.Danger).Disabled(locked || l.confirmRetention != 0 || l.history.Total == 0).Clicked() {
					l.confirmClear = true
					l.clearReview = l.history.ClearReview
				}
				ui.Spacer(c)
				if ui.Button(c, a.tr("Close")).Clicked() {
					l.retentionOpen = false
				}
			})
		})
	})
	if !l.retentionOpen {
		l.resetRetention()
	}
}

func (a *workspace) previewRetention(days int) {
	l := &a.library
	l.confirmRetention = days
	at := time.Now()
	job := journalJob{kind: "preview retention", run: func(ctx context.Context, s *journal.Store) (any, error) {
		return s.PreviewRetention(ctx, days, at)
	}}
	job.apply = func(v any, err error) {
		if !l.retentionOpen || l.confirmRetention != days {
			return
		}
		if err != nil {
			a.finishDataChange(err, "")
			return
		}
		l.retentionImpact = v.(journal.RetentionImpact)
	}
	if err := l.db.submitOrError(job); err != nil {
		a.finishDataChange(err, "")
	}
}

func (a *workspace) changeRetention(days int) {
	l := &a.library
	preview := l.retentionImpact
	shorter := days < l.days
	if a.storageLocked() || l.retentionPending || days == l.days || (shorter && (l.confirmRetention != days || preview.Days != days)) {
		return
	}
	l.retentionPending = true
	at := time.Now()
	job := journalJob{kind: "set history retention", write: true, run: func(ctx context.Context, s *journal.Store) (any, error) {
		if shorter {
			return nil, s.ApplyRetention(ctx, preview)
		}
		return nil, s.SetRetention(ctx, days, at)
	}}
	job.apply = func(_ any, err error) {
		l.retentionPending = false
		if err == nil {
			l.days = days
			a.sessions.loaded = false
			a.sessions.saved = nil
		}
		a.finishDataChange(err, "Retention updated; expired records removed")
	}
	if err := l.db.submitOrError(job); err != nil {
		l.retentionPending = false
		a.finishDataChange(err, "")
	}
}

func (a *workspace) clearReviewed() {
	l := &a.library
	if !l.confirmClear || a.storageLocked() || l.dirty || l.clearPending {
		return
	}
	l.clearPending = true
	review := l.clearReview
	job := journalJob{kind: "clear observations", write: true, run: func(ctx context.Context, s *journal.Store) (any, error) {
		return nil, s.ClearReviewed(ctx, review)
	}}
	job.apply = func(_ any, err error) {
		l.clearPending = false
		a.finishDataChange(err, "All saved observations cleared")
	}
	if err := l.db.submitOrError(job); err != nil {
		l.clearPending = false
		a.finishDataChange(err, "")
	}
}

func (a *workspace) finishDataChange(err error, notice string) {
	l := &a.library
	l.retentionOpen = false
	l.resetRetention()
	if errors.Is(err, journal.ErrHistoryChanged) {
		l.notice = "Local data changed. Review the selection again."
	} else if err != nil {
		l.fail(err)
		return
	} else {
		l.notice = notice
	}
	a.analysis.loaded = false
	a.analysis.records = nil
	a.analysis.recent = nil
	l.applyFilters()
}
