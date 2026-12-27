package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
	"netscope/internal/session"
)

const sessionsPerPage = 10

type sessionArchive struct {
	saved, matches         []journal.SavedSession
	detail                 *session.Session
	search, notice         string
	page                   int
	scroll                 ui.ScrollState
	loaded, loading, ready bool
	confirm                bool
	remove                 *journal.SavedSession // nil means the entire reviewed list
}

func (ar *sessionArchive) discard() {
	// An outstanding read must still drain. The invalidated callback cannot
	// re-populate a page the user left or re-open a confirmation.
	*ar = sessionArchive{search: ar.search, page: ar.page, loading: ar.loading}
}

func (a *workspace) openSavedSessions() {
	if a.sessions.busy || a.closing {
		return
	}
	a.navigate(sessionPage)
	s := &a.sessions
	s.tab = 1
	s.revoke()
	s.archive.discard()
	s.resetReport()
}

func (a *workspace) expireArchivedSessions(ids []string) {
	if len(ids) == 0 {
		return
	}
	ar := &a.sessions.archive
	if ar.detail != nil && slices.Contains(ids, ar.detail.ID) {
		ar.detail = nil
		a.sessions.resetReport()
	}
	s := &a.sessions
	if s.current != nil && slices.Contains(ids, s.current.ID) {
		s.forgetCurrent()
	}
	// A worker may still be inspecting a row in the original slice.
	expired := func(v journal.SavedSession) bool { return slices.Contains(ids, v.ID) }
	if slices.ContainsFunc(ar.saved, expired) {
		ar.confirm, ar.remove = false, nil
		ar.saved = slices.DeleteFunc(slices.Clone(ar.saved), expired)
		a.filterArchive()
	}
}

func (a *workspace) filterArchive() {
	ar := &a.sessions.archive
	ar.matches = nil
	ar.scroll.Y = 0
	q := strings.ToLower(strings.TrimSpace(ar.search))
	for _, v := range ar.saved {
		if q == "" || strings.Contains(strings.ToLower(strings.Join([]string{
			v.Origin, v.ID, v.State, a.tr(v.State), v.Family, a.tr(v.Family),
			v.Started.Local().Format("2006-01-02 15:04:05"),
		}, " ")), q) {
			ar.matches = append(ar.matches, v)
		}
	}
	ar.page = selectedIndex(ar.page, (len(ar.matches)+sessionsPerPage-1)/sessionsPerPage)
}

func (a *workspace) readArchive(selected *journal.SavedSession) {
	ar := &a.sessions.archive
	if ar.loading || a.page != sessionPage || a.sessions.tab != 1 || a.storageBusy() || a.closing || a.library.store == nil {
		return
	}
	ar.loaded, ar.loading = true, true
	job := journalJob{kind: "session archive", timeout: 5 * time.Second, run: func(ctx context.Context, store *journal.Store) (any, error) {
		if selected != nil {
			return store.InspectSession(ctx, *selected)
		}
		return store.SessionArchive(ctx)
	}}
	job.apply = func(v any, err error) {
		ar.loading = false
		if !ar.loaded || a.closing {
			return
		}
		if err != nil {
			if errors.Is(err, journal.ErrSessionsChanged) {
				ar.discard()
			}
			ar.notice = err.Error()
			return
		}
		if selected != nil {
			detail := v.(session.Session)
			ar.detail = &detail
			ar.notice = ""
			a.sessions.resetReport()
			return
		}
		ar.saved, ar.ready = v.([]journal.SavedSession), true
		a.filterArchive()
	}
	if err := a.library.db.submitOrError(job); err != nil {
		ar.loading = false
		ar.notice = err.Error()
	}
}

func (a *workspace) removeArchived() {
	s := &a.sessions
	ar := &s.archive
	if a.page != sessionPage || s.tab != 1 || !ar.confirm || ar.loading || a.anyBusy() || a.closing || len(ar.saved) == 0 {
		return
	}
	selected, reviewed := ar.remove, ar.saved
	ar.remove, ar.confirm = nil, false
	job := journalJob{kind: "delete saved sessions", write: true, timeout: 5 * time.Second, run: func(ctx context.Context, store *journal.Store) (any, error) {
		if selected != nil {
			return nil, store.DeleteReviewedSession(ctx, *selected)
		}
		return nil, store.ClearReviewedSessions(ctx, reviewed)
	}}
	job.apply = func(_ any, err error) {
		ar.discard()
		if err != nil {
			ar.notice = err.Error()
			return
		}
		deleted := reviewed
		ar.notice = "Saved sessions cleared"
		if selected != nil {
			deleted = []journal.SavedSession{*selected}
			ar.notice = "Saved session removed"
		}
		if s.current != nil && slices.ContainsFunc(deleted, func(v journal.SavedSession) bool { return v.ID == s.current.ID }) {
			s.forgetCurrent()
		}
	}
	if err := a.library.db.submitOrError(job); err != nil {
		ar.notice = err.Error()
	}
}

func (a *workspace) sessionArchiveView(c *ui.Context) {
	ar := &a.sessions.archive
	t := c.Theme()
	if a.library.store == nil {
		ui.Text(c, a.tr("Local database unavailable")).Padding(pageInset)
		return
	}
	if ar.detail != nil {
		ui.Scroll(c.Key("session-detail")).Grow(1).MinHeight(0).Padding(pageInset).Children(func() {
			a.sessionReport(c, *ar.detail)
		})
		return
	}
	if !ar.loaded {
		a.readArchive(nil)
	}
	locked := a.anyBusy() || a.closing || ar.loading
	ui.Column(c).Padding(12, pageInset).Gap(9).Children(func() {
		ui.Text(c, a.tr("Up to 100 sessions, shared retention period. Saved evidence includes observed IPs; local database and backups are not encrypted.")).FontSize(11).TextColor(t.TextMuted)
		if ar.loading && ar.ready {
			ui.Text(c, a.tr("Loading session details…")).FontSize(12).TextColor(t.TextMuted)
		} else if ar.notice != "" {
			ui.Text(c, a.tr(ar.notice)).FontSize(12).Bold()
		}
		if ui.SearchField(c.Key("session-search"), &ar.search).Label(a.tr("Search sessions")).Placeholder(a.tr("Search by origin, date, state or session ID")).MaxLength(256).Disabled(ar.loading && ar.ready).Changed() {
			ar.page = 0
			ar.scroll.Y = 0
			a.filterArchive()
		}
		n := (len(ar.matches) + sessionsPerPage - 1) / sessionsPerPage
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			if ui.Button(c, a.tr("Newer")).Disabled(ar.page == 0 || ar.loading).Clicked() {
				ar.page--
				ar.scroll.Y = 0
			}
			if ui.Button(c, a.tr("Older")).Disabled(ar.page+1 >= n || ar.loading).Clicked() {
				ar.page++
				ar.scroll.Y = 0
			}
			ui.Textf(c, a.tr("Page %d / %d · %d of %d sessions"), ar.page+1, max(n, 1), len(ar.matches), len(ar.saved)).FontSize(11)
			ui.Spacer(c)
			if ui.Button(c, a.tr("Clear saved sessions")).Disabled(locked || len(ar.saved) == 0).Clicked() {
				ar.confirm, ar.remove = true, nil
			}
		})
	})
	ui.Scroll(c.Key("session-archive")).TrackScroll(&ar.scroll).Grow(1).MinHeight(0).Padding(0, pageInset, pageInset, pageInset).Gap(8).Children(func() {
		switch {
		case ar.loading && !ar.ready:
			ui.Text(c, a.tr("Loading saved sessions…")).FontSize(12).TextColor(t.TextMuted)
			return
		case len(ar.saved) == 0:
			if ar.ready {
				ui.Text(c, a.tr("No saved sessions")).FontSize(12).TextColor(t.TextMuted)
			}
			return
		case len(ar.matches) == 0:
			ui.Text(c, a.tr("No matching sessions")).FontSize(12).TextColor(t.TextMuted)
			if ui.Button(c, a.tr("Clear search")).Clicked() {
				ar.search, ar.page, ar.scroll.Y = "", 0, 0
				a.filterArchive()
			}
			return
		}
		start := ar.page * sessionsPerPage
		for _, v := range ar.matches[start:min(start+sessionsPerPage, len(ar.matches))] {
			ui.Column(c.Key("saved-"+v.ID)).Padding(10).Gap(5).Background(t.Surface).Border(1, t.Border).Radius(cardRadius).Children(func() {
				ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
					ui.Text(c, v.Origin).FontSize(12).Bold().Grow(1).MinWidth(100).SingleLine().Tooltip(v.Origin)
					a.statusText(c, v.State)
					if ui.Button(c, a.tr("Inspect session")).Disabled(a.storageBusy() || ar.loading || a.library.db.WritesPending() != 0).Clicked() {
						a.readArchive(&v)
					}
					if ui.Button(c, a.tr("Remove")).Disabled(locked).Clicked() {
						ar.confirm, ar.remove = true, &v
					}
				})
				ui.Text(c, v.Started.Local().Format("2006-01-02 15:04:05")+" · "+a.tr(v.Family)+" · "+ms(v.Duration)+" · "+v.ID[:8]).Tooltip(v.ID).FontSize(11).TextColor(t.TextMuted)
			})
		}
	})
	if ar.confirm {
		a.sessionRemovalDialog(c)
	}
}

func (a *workspace) sessionRemovalDialog(c *ui.Context) {
	ar := &a.sessions.archive
	t := c.Theme()
	ui.Modal(c.Key("session-removal"), &ar.confirm, func() {
		ui.Column(c).Width(440).MaxWidthPercent(95).Gap(12).Children(func() {
			label := "Confirm clear sessions"
			if row := ar.remove; row == nil {
				ui.Text(c, a.tr("Clear saved sessions")).FontSize(17).Bold()
				ui.Textf(c, a.tr("Delete all %d saved sessions?"), len(ar.saved)).FontSize(14).Bold()
				if len(ar.matches) != len(ar.saved) {
					ui.Textf(c, a.tr("The search matches %d. Sessions outside the search will also be deleted."), len(ar.matches)).FontSize(12).TextColor(t.Warning)
				}
			} else {
				label = "Confirm remove"
				ui.Text(c, a.tr("Remove this saved session?")).FontSize(17).Bold()
				ui.Text(c, row.Origin).FontSize(13).Bold().SingleLine().Tooltip(row.Origin)
				ui.Text(c, row.Started.Local().Format("2006-01-02 15:04:05 MST")+" · "+row.ID[:8]).FontSize(12)
			}
			ui.Text(c, a.tr("Observations, backups and unsaved sessions will remain.")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, a.tr("Cancel")).Clicked() {
					ar.confirm = false
				}
				if ui.Button(c, a.tr(label)).TextColor(t.Danger).Disabled(a.anyBusy() || a.closing || ar.loading).Clicked() {
					a.removeArchived()
				}
			})
		})
	})
	if !ar.confirm {
		ar.remove = nil
	}
}
