package main

import (
	"testing"
	"time"

	"netscope/internal/journal"
)

func runHourlyRetention(t *testing.T, a *workspace, at time.Time) {
	t.Helper()
	a.library.nextPrune = at.Add(-time.Second)
	a.service(at)
	waitDB(t, a)
	if a.library.problem != "" || !a.library.nextPrune.After(at) {
		t.Fatal("maintenance did not run", a.library.problem)
	}
}

func TestHourlyRetentionKeepsAnalysisWhenOnlySessionsExpire(t *testing.T) {
	a := libraryWorkspace(t)
	now := time.Now()
	old := archivedFixture(1)
	old.Started = now.AddDate(0, 0, -28)
	if err := a.library.store.SaveSession(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	r := journal.Record{Kind: "HTTP", Target: "https://active.test", State: "OK", At: now}
	rows, err := a.library.store.Insert(t.Context(), []journal.Record{r})
	if err != nil {
		t.Fatal(err)
	}
	a.openAnalysisAt(r.Kind, r.Target, rows[0].ID)
	waitDB(t, a)
	s := &a.analysis
	index := s.index
	s.baseline, s.scroll.Y = rows[0].ID, 80
	for _, at := range []time.Time{now, now.AddDate(0, 0, 4)} {
		runHourlyRetention(t, a, at)
		if index == nil || s.index != index || len(s.records) != 1 || s.selected != rows[0].ID || s.baseline != s.selected || s.scroll.Y != 80 {
			t.Fatal("maintenance interrupted a current comparison")
		}
	}
	if saved, err := a.library.store.Sessions(t.Context()); err != nil || len(saved) != 0 {
		t.Fatal("expired session retained", err)
	}
	runHourlyRetention(t, a, now.AddDate(0, 0, 31))
	if s.index != nil || len(s.records) != 0 {
		t.Fatal("analysis retained expired observations")
	}
}

func TestHourlyRetentionKeepsUnexpiredSessionOpen(t *testing.T) {
	a, _ := archiveUI(t, 1)
	ar := &a.sessions.archive
	now := time.Now()
	old := archivedFixture(2)
	old.Started = now.AddDate(0, 0, -26)
	if err := a.library.store.SaveSession(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	if _, err := a.library.store.Insert(t.Context(), []journal.Record{{Kind: "DNS", Target: "old.test", State: "OK", At: now.AddDate(0, 0, -28)}}); err != nil {
		t.Fatal(err)
	}
	a.readArchive(nil)
	waitDB(t, a)
	if len(ar.saved) != 2 {
		t.Fatal("missing test sessions")
	}
	a.readArchive(&ar.saved[0])
	waitDB(t, a)
	detail := ar.detail
	a.sessions.current = &old
	a.sessions.stage = 1
	for _, days := range []int{0, 3, 5} {
		runHourlyRetention(t, a, now.AddDate(0, 0, days))
		if detail == nil || ar.detail != detail {
			t.Fatalf("current session closed at day %d", days)
		}
	}
	if len(ar.saved) != 1 || ar.saved[0].ID != detail.ID || a.sessions.current != nil || a.sessions.stage != 1 {
		t.Fatal("expired session still listed")
	}
	if rows, err := a.library.store.History(t.Context(), journal.Filter{}); err != nil || rows.Total != 0 {
		t.Fatal("expired records still listed", err)
	}
	runHourlyRetention(t, a, now.AddDate(0, 0, 31))
	if ar.detail != nil || len(ar.saved) != 0 {
		t.Fatal("expired session was left open")
	}
}

func TestHourlyRetentionRevokesObsoleteArchiveConfirmation(t *testing.T) {
	a, _ := archiveUI(t, 2)
	ar := &a.sessions.archive
	ar.confirm, ar.remove = true, &ar.saved[0]
	runHourlyRetention(t, a, time.Now().AddDate(0, 0, 31))
	if ar.confirm || ar.remove != nil || len(ar.matches) != 0 {
		t.Fatal("obsolete confirmation retained")
	}
}

func TestShorteningRetentionDismissesOnlyAnExpiredSavedResult(t *testing.T) {
	for _, saved := range []bool{true, false} {
		a := libraryWorkspace(t)
		l := &a.library
		old := archivedFixture(40)
		old.Started = time.Now().AddDate(0, 0, -10)
		if saved {
			if err := l.store.SaveSession(t.Context(), old); err != nil {
				t.Fatal(err)
			}
		}
		a.sessions.current = &old
		a.navigate(1)
		l.openRetention()
		a.previewRetention(7)
		waitDB(t, a)
		a.changeRetention(7)
		waitDB(t, a)
		if l.days != 7 || l.problem != "" || (a.sessions.current == nil) != saved {
			t.Fatal("retention did not follow saved session IDs", saved, l.days, l.problem)
		}
	}
}

func TestSavingObservationExpiresOnlyOldSession(t *testing.T) {
	a, _ := archiveUI(t, 1)
	l, ar := &a.library, &a.sessions.archive
	now := time.Now()
	old := archivedFixture(23)
	old.Started = now.AddDate(0, 0, -8)
	if err := l.store.SaveSession(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	// The session was still inside the seven-day window at the last cleanup.
	if _, err := l.store.SetRetention(t.Context(), 7, now.AddDate(0, 0, -2)); err != nil {
		t.Fatal(err)
	}
	a.readArchive(nil)
	waitDB(t, a)
	if len(ar.saved) != 2 || ar.saved[1].ID != old.ID {
		t.Fatal("test session already expired")
	}
	a.readArchive(&ar.saved[1])
	waitDB(t, a)
	if ar.detail == nil {
		t.Fatal("test report did not open")
	}
	if err := l.save([]journal.Record{{Kind: "DNS", Target: "local.test", State: "OK"}}); err != nil {
		t.Fatal(err)
	}
	waitDB(t, a)
	a.service(now)
	if got, err := l.store.Sessions(t.Context()); err != nil || len(got) != 1 || len(ar.saved) != 1 || got[0].ID != ar.saved[0].ID || ar.detail != nil {
		t.Fatal("expired report survived the observation write", len(got), len(ar.saved), err)
	}
}
