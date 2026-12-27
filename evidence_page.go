package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"netscope/internal/journal"
)

const evidencePageSize = 20

type hostAndKind struct{ host, kind string }

// Immutable after construction. Retain only normalized host keys and IDs,
// never all notes, routes or full target URLs.
type evidenceIndex struct {
	byHost  map[hostAndKind][]int64
	presets []journal.TargetPreset
	recent  []string
	total   int
	at      time.Time
}

// A run of samples often repeats the same endpoint. Keep just the previous
// target on the worker during this scan, out of the published index.
func (index *evidenceIndex) visitor() func(int64, string, string) {
	var prevKind, prevTarget, host string
	return func(id int64, kind, target string) {
		index.total++
		if kind != prevKind || target != prevTarget {
			prevKind, prevTarget = kind, target
			if index.total <= journal.LatestLimit && len(index.recent) < 12 {
				origin := recentOrigin(journal.Record{Kind: kind, Target: target})
				if origin != "" && !slices.Contains(index.recent, origin) {
					index.recent = append(index.recent, origin)
				}
			}
			// A substring of a URL may otherwise retain its entire backing string.
			host = strings.Clone(recordHost(kind, target))
		}
		if host == "" {
			return
		}
		for _, key := range []hostAndKind{{host: host}, {host: host, kind: kind}} {
			index.byHost[key] = append(index.byHost[key], id)
		}
	}
}

func indexEvidence(ctx context.Context, store *journal.Store) (*evidenceIndex, error) {
	presets, err := store.Presets(ctx)
	if err != nil {
		return nil, err
	}
	index := &evidenceIndex{byHost: make(map[hostAndKind][]int64), presets: presets, at: time.Now()}
	if err := store.VisitTargets(ctx, index.visitor()); err != nil {
		return nil, err
	}
	return index, nil
}

type evidenceRequest struct {
	key                         hostAndKind
	offset                      int
	anchor, baseline, candidate int64
}

func (s *analysisState) request() evidenceRequest {
	return evidenceRequest{key: hostAndKind{recordHost("", s.host), s.kind}, offset: s.offset, anchor: s.anchor, baseline: s.baseline, candidate: s.candidate}
}

type evidencePage struct {
	index                  *evidenceIndex
	total, offset, visible int
	records                []journal.Record
}

func readEvidencePage(ctx context.Context, store *journal.Store, index *evidenceIndex, q evidenceRequest) (evidencePage, error) {
	var err error
	if index == nil {
		index, err = indexEvidence(ctx, store)
		if err != nil {
			return evidencePage{}, err
		}
	}
	ids := index.byHost[q.key]
	if q.anchor != 0 {
		if i := slices.Index(ids, q.anchor); i >= 0 {
			q.offset = i / evidencePageSize * evidencePageSize
		}
	}
	last := max(0, len(ids)-1) / evidencePageSize * evidencePageSize
	offset := max(0, min(q.offset, last))
	chosen := slices.Clone(ids[offset:min(offset+evidencePageSize, len(ids))])
	v := evidencePage{index: index, total: len(ids), offset: offset, visible: len(chosen)}
	all := index.byHost[hostAndKind{host: q.key.host}]
	for _, id := range []int64{q.baseline, q.candidate} {
		if id > 0 && !slices.Contains(chosen, id) && slices.Contains(all, id) {
			chosen = append(chosen, id)
		}
	}
	v.records, err = store.RecordsByID(ctx, chosen)
	if err != nil {
		return evidencePage{}, err
	}
	// A restore can reuse numeric IDs for a different host or protocol.
	// Never show unrelated observations under a previously selected host.
	for i, r := range v.records {
		if recordHost(r.Kind, r.Target) != q.key.host || (i < v.visible && q.key.kind != "" && q.key.kind != r.Kind) {
			return evidencePage{}, journal.ErrHistoryChanged
		}
	}
	return v, nil
}

func (s *analysisState) discardEvidence() {
	s.index = nil
	s.records = nil
	s.recent = nil
	s.presets = nil
	s.matched, s.visible = 0, 0
	s.reveal, s.scroll.Y = 0, 0
	s.loaded = false
	s.refreshed = time.Time{}
}

func (a *workspace) refreshAnalysis() {
	s := &a.analysis
	s.discardEvidence()
	s.offset = 0
	a.loadEvidencePage()
}

func (a *workspace) loadEvidencePage() {
	s := &a.analysis
	if a.page != analysisPage || a.library.store == nil || a.storageBusy() || a.closing || s.loading {
		return
	}
	s.loaded, s.loading = true, true
	s.reveal, s.scroll.Y = 0, 0
	s.records = nil
	s.visible, s.matched = 0, 0
	q, index := s.request(), s.index
	job := journalJob{kind: "load analysis", timeout: 6 * time.Second, run: func(ctx context.Context, store *journal.Store) (any, error) {
		v, err := readEvidencePage(ctx, store, index, q)
		if errors.Is(err, journal.ErrHistoryChanged) && index != nil {
			return readEvidencePage(ctx, store, nil, q)
		}
		return v, err
	}}
	job.apply = func(value any, err error) {
		s.loading = false
		if a.page != analysisPage || a.closing {
			return
		}
		if !s.loaded {
			// Navigation back to this page or a write invalidated the snapshot.
			a.loadEvidencePage()
			return
		}
		var v evidencePage
		if err == nil {
			v = value.(evidencePage)
			s.index = v.index
			s.presets, s.recent, s.refreshed = v.index.presets, v.index.recent, v.index.at
		}
		if s.request() != q {
			// A newer host or kind was selected while the worker was reading.
			a.loadEvidencePage()
			return
		}
		if err != nil {
			s.discardEvidence()
			s.loaded = true // Retry explicitly instead of polling on every frame.
			s.notice = err.Error()
			return
		}
		s.records, s.matched, s.offset, s.visible = v.records, v.total, v.offset, v.visible
		clearMissing := func(id *int64) {
			for _, r := range v.records {
				if r.ID == *id {
					return
				}
			}
			*id = 0
		}
		clearMissing(&s.baseline)
		clearMissing(&s.candidate)
		if s.anchor != 0 {
			s.selected = s.anchor
			s.anchor = 0
		}
		clearMissing(&s.selected)
		if q.anchor != 0 {
			s.reveal = s.selected
		}
		s.notice = ""
		if q.anchor != 0 && s.selected == 0 {
			s.notice = "The original observation is no longer available."
		}
	}
	if err := a.library.db.submitOrError(job); err != nil {
		s.loading = false
		s.discardEvidence()
		s.loaded = true
		s.notice = err.Error()
	}
}
