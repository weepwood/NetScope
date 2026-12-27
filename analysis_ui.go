package main

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
	"netscope/internal/probe"
)

const analysisPage = 15

type analysisState struct {
	refreshed                        time.Time
	loaded, loading, saving          bool
	presetNotice, presetQuery        string
	presets                          []journal.TargetPreset
	records                          []journal.Record
	recent                           []string
	name, origin, host, kind, notice string
	family, deadline, tab            int
	selected, baseline, candidate    int64
	offset, visible, matched         int
	index                            *evidenceIndex
	anchor, reveal                   int64
	scroll                           ui.ScrollState
}

func recordHost(kind, raw string) string {
	raw = strings.TrimSpace(raw)
	if kind == "IP Inspector" {
		return ""
	}
	if kind == "TCP" {
		if i := strings.LastIndex(raw, " port "); i >= 0 {
			if n, e := strconv.Atoi(raw[i+6:]); e != nil || n < 1 || n > 65535 {
				return ""
			}
			raw = raw[:i]
		}
	}
	if strings.Contains(raw, "://") {
		u, e := url.Parse(raw)
		if e != nil || u.User != nil || u.Hostname() == "" {
			return ""
		}
		switch u.Scheme {
		case "http", "https", "ws", "wss":
		default:
			return ""
		}
		raw = u.Hostname()
	} else if h, _, e := net.SplitHostPort(raw); e == nil {
		raw = h
	}
	h, e := probe.Host(raw)
	if e != nil {
		return ""
	}
	return strings.TrimSuffix(strings.ToLower(h), ".")
}
func recentOrigin(r journal.Record) string {
	// Only previously recorded HTTP(S) origins; do not invent schemes/ports for DNS/ICMP.
	if !strings.HasPrefix(r.Target, "http://") && !strings.HasPrefix(r.Target, "https://") {
		return ""
	}
	t := safeTarget(r.Target)
	if t.host == "" {
		return ""
	}
	v, e := journal.NormalizeOrigin(t.origin)
	if e != nil {
		return ""
	}
	return v
}
func (a *workspace) openAnalysis(kind, target string) {
	a.openAnalysisAt(kind, target, 0)
}

func (a *workspace) openAnalysisAt(kind, target string, id int64) {
	a.navigate(analysisPage)
	s := &a.analysis
	s.host = recordHost(kind, target)
	s.baseline, s.candidate, s.selected = 0, 0, 0
	s.tab, s.offset, s.kind, s.anchor = 1, 0, "", id
	a.loadEvidencePage()
}

// Carry IDs only across pages. The evidence reader rechecks membership in
// the current host snapshot before displaying either side of a comparison.
func (s *analysisState) previousBaseline(r journal.Record) int64 {
	host := recordHost(r.Kind, r.Target)
	if s.baseline > 0 && s.baseline != r.ID && host != "" && recordHost("", s.host) == host {
		return s.baseline
	}
	return 0
}

func (a *workspace) compareFromHistory(r journal.Record) {
	host := recordHost(r.Kind, r.Target)
	if host == "" || r.ID <= 0 || a.storageBusy() || a.closing || a.library.store == nil {
		return
	}
	s := &a.analysis
	baseline := s.previousBaseline(r)
	a.navigate(analysisPage)
	s.host, s.kind, s.offset, s.anchor, s.selected = host, r.Kind, 0, r.ID, 0
	s.tab, s.baseline, s.candidate = 1, r.ID, 0
	if baseline != 0 {
		s.tab, s.baseline, s.candidate = 2, baseline, r.ID
	}
	a.loadEvidencePage()
}

func (a *workspace) locateComparedRecord(r journal.Record) {
	if a.closing || a.storageBusy() || a.analysis.loading {
		return
	}
	s := &a.analysis
	s.tab, s.anchor, s.selected = 1, r.ID, 0
	if s.kind != r.Kind {
		s.kind = ""
	}
	a.loadEvidencePage()
}

func (s *analysisState) clearComparison() {
	s.baseline, s.candidate = 0, 0
	clear(s.records[s.visible:])
	s.records = s.records[:s.visible]
}

func (a *workspace) savePreset() {
	s := &a.analysis
	if a.anyBusy() || a.closing || a.library.store == nil || s.saving {
		return
	}
	p := journal.TargetPreset{Name: s.name, Origin: s.origin, Family: s.family, Deadline: s.deadline}
	s.saving = true
	job := journalJob{kind: "save target preset", write: true, run: func(ctx context.Context, store *journal.Store) (any, error) { return store.AddPreset(ctx, p) }}
	job.apply = func(_ any, e error) {
		s.saving = false
		if e != nil {
			s.presetNotice = e.Error()
			return
		}
		s.name, s.origin, s.presetQuery = "", "", ""
		s.loaded = false
		s.presetNotice = "Target saved"
		a.refreshAnalysis()
	}
	if e := a.library.db.submitOrError(job); e != nil {
		s.saving = false
		s.presetNotice = e.Error()
	}
}

func (a *workspace) applyPreset(p journal.TargetPreset, page int) {
	if a.anyBusy() || a.closing || p.Family < 0 || p.Family > 2 || p.Deadline < 0 || p.Deadline > 2 {
		return
	}
	t := safeTarget(p.Origin)
	if t.host == "" {
		return
	}
	switch page {
	case 0:
		a.family = p.Family
	case 3:
		if a.tools.family != p.Family {
			a.tools.probeInputsChanged(false)
		}
		a.tools.family = p.Family
	case 5, 6:
	default:
		return
	}
	a.setDirectTarget(t, page, p.Deadline)
	a.navigate(page)
}
func (a *workspace) analysisView(c *ui.Context) {
	s := &a.analysis
	t := c.Theme()
	if !s.loaded && !a.storageBusy() {
		a.refreshAnalysis()
	}
	ui.Row(c).Padding(12, pageInset).Gap(8).Wrap().BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		if ui.Segmented(c.Key("analysis-tab"), &s.tab, a.tr("Targets"), a.tr("Related evidence"), a.tr("A/B comparison")).Label(a.tr("Analysis view")).Changed() {
			s.scroll.Y = 0
		}
		ui.Spacer(c)
		if s.scroll.Y > 100 && ui.Button(c, a.tr("Top")).Tooltip(a.tr("Back to top")).Clicked() {
			s.scroll.Y = 0
		}
		if ui.Button(c, a.tr("Refresh")).Tooltip(a.tr("Refresh evidence")).Disabled(a.storageBusy() || s.loading || a.library.store == nil).Clicked() {
			a.refreshAnalysis()
		}
	})
	ui.Scroll(c.Key("analysis-scroll")).TrackScroll(&s.scroll).Grow(1).MinHeight(0).Padding(12, pageInset, pageInset, pageInset).Gap(sectionGap).Children(func() {
		if s.loading && s.tab != 1 {
			ui.Text(c, a.tr("Loading saved observations…")).FontSize(12).TextColor(t.TextMuted)
			return
		}
		if !s.refreshed.IsZero() {
			ui.Textf(c, a.tr("Evidence snapshot: %s"), s.refreshed.Local().Format("2006-01-02 15:04:05")).FontSize(10).TextColor(t.TextMuted)
		}
		if s.notice != "" {
			ui.Text(c, a.tr(s.notice)).FontSize(11).TextColor(t.TextMuted)
		}
		if a.library.store == nil {
			ui.Text(c, a.tr("Local database unavailable")).FontSize(12)
			return
		}
		switch s.tab {
		case 0:
			a.targetsView(c)
		case 1:
			a.relatedView(c)
		case 2:
			a.historyCompare(c)
		}
	})
}
func (a *workspace) targetsView(c *ui.Context) {
	s := &a.analysis
	t := c.Theme()
	locked := a.anyBusy() || a.closing || s.loading
	ui.Column(c).Padding(14).Gap(9).Radius(cardRadius).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Text(c, a.tr("Saved targets")).FontSize(16).Bold()
		ui.Text(c, a.tr("Explicit presets are saved locally. No path, query, credentials or proxy settings.")).FontSize(11).TextColor(t.TextMuted)
		ui.TextInput(c.Key("preset-name"), &s.name).Label(a.tr("Preset name")).Placeholder(a.tr("Preset name")).MaxLength(80).Disabled(locked)
		ui.TextInput(c.Key("preset-origin"), &s.origin).Label(a.tr("Origin")).Placeholder("https://host:443").MaxLength(300).Disabled(locked)
		ui.Row(c).Gap(8).Wrap().Children(func() {
			ui.Text(c, a.tr("Address family")).FontSize(11)
			ui.Segmented(c.Key("preset-family"), &s.family, a.tr("Auto"), "IPv4", "IPv6").Label(a.tr("Address family")).Disabled(locked)
			ui.Text(c, a.tr("Deadline")).FontSize(11)
			ui.Segmented(c.Key("preset-deadline"), &s.deadline, "10 s", "20 s", "60 s").Label(a.tr("Protocol deadline")).Disabled(locked)
			ui.Spacer(c)
			if ui.PrimaryButton(c, a.tr("Save target")).Disabled(locked || len(s.presets) >= journal.MaxTargets).Clicked() {
				a.savePreset()
			}
		})
		ui.Text(c, a.tr("Family applies to diagnostics and probes; deadline applies to HTTP/TLS. HTTP/TLS presets reset proxy and request options. Applying never starts a request.")).FontSize(11).TextColor(t.TextMuted)
	})
	if s.presetNotice != "" {
		ui.Text(c, a.tr(s.presetNotice)).FontSize(12).TextColor(t.TextMuted)
	}
	if len(s.presets) > 0 {
		ui.SearchField(c.Key("preset-search"), &s.presetQuery).Label(a.tr("Search saved targets")).Placeholder(a.tr("Search by name or origin")).MaxLength(300)
	}
	query := strings.ToLower(strings.TrimSpace(s.presetQuery))
	matches := 0
	for _, p := range s.presets {
		if query != "" && !strings.Contains(strings.ToLower(p.Name+" "+p.Origin), query) {
			continue
		}
		matches++
		ui.Column(c.Key(fmt.Sprintf("preset-%d", p.ID))).Padding(12).Gap(7).Background(t.Surface).Border(1, t.Border).Radius(cardRadius).Children(func() {
			ui.Text(c, p.Name).Bold()
			ui.Text(c, p.Origin).FontSize(12).TextColor(t.TextMuted)
			ui.Text(c, a.tr([]string{"Auto", "IPv4", "IPv6"}[p.Family])+" · "+[]string{"10 s", "20 s", "60 s"}[p.Deadline]).FontSize(11).TextColor(t.TextMuted)
			ui.Row(c).Gap(6).Wrap().Children(func() {
				for _, page := range []int{0, 3, 5, 6} {
					if ui.Button(c, a.tr(pages[page].label)).Disabled(locked).Clicked() {
						a.applyPreset(p, page)
					}
				}
				ui.Spacer(c)
				if ui.Button(c, a.tr("Edit")).Disabled(locked).Clicked() {
					a.editPreset(p, false)
				}
				if ui.Button(c, a.tr("Remove")).Disabled(locked).Clicked() {
					a.editPreset(p, true)
				}
			})
		})
	}
	if matches == 0 && query != "" {
		ui.Text(c, a.tr("No matching saved targets")).FontSize(12).TextColor(t.TextMuted)
	}
	ui.Text(c, a.tr("Recent origins")).FontSize(16).Bold()
	ui.Text(c, a.tr("Derived from the latest 1000 saved observations, not a separate activity log.")).FontSize(11).TextColor(t.TextMuted)
	if len(s.recent) == 0 {
		ui.Text(c, a.tr("No saved origins")).FontSize(12).TextColor(t.TextMuted)
	}
	for i, v := range s.recent {
		ui.Row(c.Key(fmt.Sprintf("recent-%d", i))).Gap(8).Children(func() {
			ui.Text(c, v).Grow(1).MinWidth(0).SingleLine().Tooltip(v)
			if ui.Button(c, a.tr("Use as preset")).Disabled(locked).Clicked() {
				s.origin = v
				s.name = ""
				s.scroll.Y = 0
				s.presetNotice = ""
			}
			if ui.Button(c, a.tr("Related evidence")).Clicked() {
				a.openAnalysis("", v)
			}
		})
	}
}
func (a *workspace) relatedView(c *ui.Context) {
	s := &a.analysis
	t := c.Theme()
	ui.Text(c, a.tr("Match by exact normalized hostname, across tools. This is not a causal link or a single session.")).FontSize(11).TextColor(t.TextMuted)
	if ui.SearchField(c.Key("related-host"), &s.host).Label(a.tr("Related host")).Placeholder(a.tr("Hostname or origin")).MaxLength(300).Changed() {
		s.offset, s.selected, s.anchor = 0, 0, 0
		s.baseline, s.candidate = 0, 0
		a.loadEvidencePage()
	}
	opts := append([]string{"All kinds"}, kinds[1:]...)
	for i := range opts {
		opts[i] = a.tr(opts[i])
	}
	option := a.tr("All kinds")
	if s.kind != "" {
		option = a.tr(s.kind)
	}
	if ui.Select(c.Key("related-kind"), &option, opts).Label(a.tr("Record kind")).Changed() {
		for i, v := range opts {
			if v == option {
				s.kind = kinds[i]
				break
			}
		}
		s.offset, s.selected, s.anchor = 0, 0, 0
		a.loadEvidencePage()
	}
	if s.loading {
		ui.Text(c, a.tr("Loading saved observations…")).FontSize(12).TextColor(t.TextMuted)
		return
	}
	if s.index == nil {
		return
	}
	if strings.TrimSpace(s.host) == "" {
		ui.Text(c, a.tr("Enter a hostname or choose a saved observation in History.")).FontSize(12).TextColor(t.TextMuted)
		ui.Row(c).Children(func() {
			if ui.Button(c, a.tr("Review history")).Clicked() {
				a.navigate(1)
			}
		})
		return
	}
	ui.Textf(c, a.tr("%d matches · %d saved observations"), s.matched, s.index.total).FontSize(12).Bold()
	ui.Row(c).Gap(8).Children(func() {
		ui.Textf(c, "A: %s   B: %s", selectionID(s.baseline), selectionID(s.candidate)).FontSize(11).TextColor(t.TextMuted).Grow(1)
		if ui.Button(c, a.tr("Clear selection")).Disabled(s.baseline == 0 && s.candidate == 0).Clicked() {
			s.clearComparison()
		}
	})
	if s.matched == 0 {
		ui.Text(c, a.tr("No matching observations")).TextColor(t.TextMuted)
		if s.kind != "" && len(s.index.byHost[hostAndKind{host: recordHost("", s.host)}]) > 0 {
			if ui.Button(c, a.tr("Show all kinds")).Disabled(a.storageBusy()).Clicked() {
				s.kind, s.offset, s.selected, s.anchor = "", 0, 0, 0
				a.loadEvidencePage()
			}
		}
		return
	}
	ui.Row(c).Gap(8).Children(func() {
		locked := a.storageBusy() || s.loading
		if ui.Button(c, a.tr("Newer")).Disabled(locked || s.offset == 0).Clicked() {
			s.offset -= evidencePageSize
			s.selected = 0
			a.loadEvidencePage()
		}
		if ui.Button(c, a.tr("Older")).Disabled(locked || s.offset+evidencePageSize >= s.matched).Clicked() {
			s.offset += evidencePageSize
			s.selected = 0
			a.loadEvidencePage()
		}
		if !s.loading {
			ui.Textf(c, "%d–%d / %d", s.offset+1, s.offset+s.visible, s.matched).FontSize(11)
		}
		ui.Spacer(c)
		if ui.Button(c, a.tr("A/B comparison")).Disabled(s.loading).Clicked() {
			s.tab = 2
			s.scroll.Y = 0
		}
	})
	if s.loading {
		return
	}
	ui.Column(c).Gap(0).Border(1, t.Border).Radius(cardRadius).Background(t.Surface).Children(func() {
		for _, r := range s.records[:s.visible] {
			row := ui.Column(c.Key(fmt.Sprintf("related-%d", r.ID))).Padding(9).Gap(5)
			if s.reveal == r.ID {
				row.ScrollIntoView()
				s.reveal = 0
			}
			row.Children(func() {
				ui.Row(c).Gap(7).Wrap().Children(func() {
					ui.Text(c, a.tr(r.Kind)+" · "+r.Target).Grow(1).MinWidth(0).SingleLine().Tooltip(r.Target).FontSize(12).Bold()
					a.observationStatus(c, r)
					if ui.Button(c, "A").Tooltip(a.tr("Set baseline")).Disabled(s.baseline == r.ID).Clicked() {
						s.baseline = r.ID
						if s.candidate == r.ID {
							s.candidate = 0
						}
					}
					if ui.Button(c, "B").Tooltip(a.tr("Set candidate")).Disabled(s.candidate == r.ID).Clicked() {
						s.candidate = r.ID
						if s.baseline == r.ID {
							s.baseline = 0
						}
					}
					label := "Details"
					if s.selected == r.ID {
						label = "Hide"
					}
					if ui.Button(c, a.tr(label)).Clicked() {
						if s.selected == r.ID {
							s.selected = 0
						} else {
							s.selected = r.ID
						}
					}
				})
				ui.Text(c, selectionID(r.ID)+" · "+a.observationStamp(r, "2006-01-02 15:04:05")+" · "+recordTime(r)).FontSize(11).TextColor(t.TextMuted)
				if s.selected == r.ID {
					a.detailPanel(c, fmt.Sprintf("related-detail-%d", r.ID), func() {
						a.recordFacts(c, r)
						if r.Note != "" {
							ui.Text(c, r.Note).FontSize(12)
						}
						if r.Anomaly != "" {
							ui.Text(c, a.tr(r.Anomaly)).FontSize(11)
						}
						if ui.Button(c, a.tr("Copy summary")).Clicked() {
							a.copyText(c, recordSummary(r))
						}
					})
				}
			})
			ui.Divider(c)
		}
	})
}
func (a *workspace) recordFacts(c *ui.Context, r journal.Record) {
	var parts []string
	if r.HTTPStatus > 0 {
		parts = append(parts, fmt.Sprintf(a.tr("HTTP status %d"), r.HTTPStatus))
	}
	if r.Attempts > 0 {
		parts = append(parts, fmt.Sprintf(a.tr("%d/%d successes"), r.Success, r.Attempts))
	}
	if len(parts) > 0 {
		ui.Text(c, strings.Join(parts, " · ")).FontSize(11)
	}
}

func recordTime(r journal.Record) string {
	if r.LatencyMS == nil {
		return "—"
	}
	return fmt.Sprintf("%.2f ms", *r.LatencyMS)
}
func recordSummary(r journal.Record) string {
	lines := []string{
		fmt.Sprintf("#%d %s | %s | %s | %s | %s", r.ID, r.At.Format(time.RFC3339Nano), r.Kind, r.Target, r.Route, r.State),
		"Duration: " + recordTime(r),
	}
	if r.HTTPStatus > 0 {
		lines = append(lines, fmt.Sprintf("HTTP status: %d", r.HTTPStatus))
	}
	if r.Attempts > 0 {
		lines = append(lines, fmt.Sprintf("successes: %d/%d", r.Success, r.Attempts))
	}
	if r.Note != "" {
		lines = append(lines, r.Note)
	}
	if r.Anomaly != "" {
		lines = append(lines, r.Anomaly)
	}
	return strings.Join(lines, "\n")
}
func comparableRecords(a, b journal.Record) bool {
	return comparisonLimit(a, b) == ""
}

func comparisonLimit(a, b journal.Record) string {
	switch {
	case a.ID <= 0 || b.ID <= 0 || a.ID == b.ID:
		return "Choose two different saved observations."
	case a.Kind != b.Kind:
		return "These tools measure different operations."
	case a.Target != b.Target || a.Route != b.Route || a.TaskID != b.TaskID:
		return "Target, route and monitor must match."
	case a.State != "OK" || b.State != "OK" || a.LatencyMS == nil || b.LatencyMS == nil:
		return "Both observations need a successful outcome and a measured duration."
	}
	// DNS qtype, transfer payload, route and stream observation duration differ.
	// Only compare like metrics whose configuration is available in summaries.
	switch a.Kind {
	case "Diagnostics", "TCP", "ICMP", "Monitor TCP", "Monitor HTTP":
		return ""
	}
	return "These summaries lack the settings needed to compare durations."
}
func (a *workspace) historyCompare(c *ui.Context) {
	s := &a.analysis
	t := c.Theme()
	ui.Row(c).Gap(8).Wrap().Children(func() {
		if ui.Button(c, a.tr("Choose observations")).Clicked() {
			s.tab, s.scroll.Y = 1, 0
		}
		ui.Spacer(c)
		if ui.Button(c, a.tr("Swap A/B")).Disabled(s.baseline == 0 || s.candidate == 0).Clicked() {
			s.baseline, s.candidate = s.candidate, s.baseline
		}
		if ui.Button(c, a.tr("Clear selection")).Disabled(s.baseline == 0 && s.candidate == 0).Clicked() {
			s.clearComparison()
		}
	})
	var x, y *journal.Record
	for i := range s.records {
		r := &s.records[i]
		if r.ID == s.baseline {
			x = r
		}
		if r.ID == s.candidate {
			y = r
		}
	}
	ui.Text(c, a.tr("Choose A and B in related evidence. Saved observations are summaries, not full session configurations.")).FontSize(11).TextColor(t.TextMuted)
	ui.Row(c).Gap(8).Wrap().Children(func() {
		for i, r := range []*journal.Record{x, y} {
			ui.Column(c.Key(fmt.Sprintf("compare-%d", i))).Grow(1).MinWidth(160).Padding(12).Gap(7).Radius(cardRadius).Border(1, t.Border).Background(t.Surface).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, []string{"A · " + a.tr("Baseline"), "B · " + a.tr("Candidate")}[i]).Bold().Grow(1)
					if r != nil && ui.Button(c, []string{a.tr("Locate A"), a.tr("Locate B")}[i]).Disabled(a.storageBusy() || s.loading).Clicked() {
						a.locateComparedRecord(*r)
					}
				})
				if r == nil {
					ui.Text(c, a.tr("Not selected")).TextColor(t.TextMuted)
					return
				}
				ui.Text(c, a.tr(r.Kind)+" · "+r.Target).FontSize(12)
				ui.Text(c, selectionID(r.ID)+" · "+a.observationStamp(*r, "2006-01-02 15:04:05")).FontSize(11).TextColor(t.TextMuted)
				a.statusText(c, r.State)
				ui.Text(c, recordTime(*r)).FontSize(20).Bold()
				a.recordFacts(c, *r)
				ui.Text(c, r.Note).FontSize(11).TextColor(t.TextMuted)
			})
		}
	})
	if x != nil && y != nil {
		if reason := comparisonLimit(*x, *y); reason == "" {
			ui.Textf(c, a.tr("Observed duration difference B − A: %+.2f ms"), *y.LatencyMS-*x.LatencyMS).FontSize(16).Bold()
		} else {
			ui.Text(c, a.tr("No comparable duration delta for these observations.")).FontSize(12).TextColor(t.Warning)
			ui.Text(c, a.tr(reason)).FontSize(12).TextColor(t.TextMuted)
		}
		ui.Text(c, a.tr("Different times and hidden configuration may affect results; differences do not establish a cause.")).FontSize(11).TextColor(t.TextMuted)
		if ui.Button(c, a.tr("Copy comparison")).Clicked() {
			a.copyText(c, historyComparisonText(*x, *y))
		}
	}
}

func httpStatusText(n int) string {
	if n <= 0 {
		return "—"
	}
	return fmt.Sprint(n)
}

func selectionID(id int64) string {
	if id == 0 {
		return "—"
	}
	return fmt.Sprintf("#%d", id)
}

// Include comparison limitations in copied evidence, not only in the UI.
func historyComparisonText(a, b journal.Record) string {
	out := "A · Baseline\n" + recordSummary(a) + "\nB · Candidate\n" + recordSummary(b)
	if comparableRecords(a, b) {
		out += fmt.Sprintf("\nObserved duration difference B − A: %+.2f ms", *b.LatencyMS-*a.LatencyMS)
	} else {
		out += "\nNo comparable duration delta for these observations. " + comparisonLimit(a, b)
	}
	return out + "\nDifferent times and hidden configuration may affect results; differences do not establish a cause."
}
