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
	refreshed                             time.Time
	loaded, loading, saving               bool
	deleting                              map[int64]bool
	presets                               []journal.TargetPreset
	records                               []journal.Record
	recent                                []string
	name, origin, host, kind, notice      string
	family, deadline, tab                 int
	selected, baseline, candidate, remove int64
	offset                                int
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
func (a *workspace) refreshAnalysis() {
	s := &a.analysis
	if a.library.store == nil || a.storageBusy() || s.loading {
		return
	}
	s.loaded = true
	s.loading = true
	s.records = nil
	s.presets = nil
	s.recent = nil
	s.refreshed = time.Time{}
	job := journalJob{kind: "load analysis", timeout: 6 * time.Second, run: func(ctx context.Context, store *journal.Store) (any, error) {
		presets, e := store.Presets(ctx)
		if e != nil {
			return nil, e
		}
		rows, e := store.Query(ctx, journal.Filter{Limit: 1000})
		if e != nil {
			return nil, e
		}
		return struct {
			presets []journal.TargetPreset
			rows    []journal.Record
		}{presets, rows}, nil
	}}
	job.apply = func(value any, e error) {
		s.loading = false
		if !s.loaded {
			return // Navigation or a later write invalidated this read.
		}
		if e != nil {
			s.notice = e.Error()
			return
		}
		snapshot, ok := value.(struct {
			presets []journal.TargetPreset
			rows    []journal.Record
		})
		if !ok {
			s.notice = "Invalid analysis snapshot"
			return
		}
		rows := snapshot.rows
		s.refreshed = time.Now()
		s.presets = snapshot.presets
		s.records = rows
		s.recent = nil
		seen := map[string]bool{}
		for _, r := range rows {
			v := recentOrigin(r)
			if v != "" && !seen[v] && len(s.recent) < 12 {
				s.recent = append(s.recent, v)
				seen[v] = true
			}
		}
		exists := func(id int64) bool {
			for _, r := range rows {
				if r.ID == id {
					return true
				}
			}
			return false
		}
		if !exists(s.baseline) {
			s.baseline = 0
		}
		if !exists(s.candidate) {
			s.candidate = 0
		}
		if !exists(s.selected) {
			s.selected = 0
		}
		s.offset = 0
		s.notice = ""
	}
	if e := a.library.db.submitOrError(job); e != nil {
		s.loading = false
		s.loaded = false
		s.notice = e.Error()
	}
}

func (a *workspace) openAnalysis(kind, target string) {
	a.navigate(analysisPage)
	a.analysis.host = recordHost(kind, target)
	a.analysis.baseline = 0
	a.analysis.candidate = 0
	a.analysis.selected = 0
	a.analysis.tab = 1
	a.analysis.offset = 0
	a.analysis.kind = ""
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
			s.notice = e.Error()
			return
		}
		s.name = ""
		s.loaded = false
		s.notice = "Target saved"
		a.refreshAnalysis()
	}
	if e := a.library.db.submitOrError(job); e != nil {
		s.saving = false
		s.notice = e.Error()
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
		a.target = t.origin
		a.family = p.Family
	case 3:
		a.tools.holdEchoAuthorized = false
		a.tools.holdEcho = false
		a.tools.host = t.host
		a.tools.port = t.port
		a.tools.family = p.Family
	case 5, 6:
		// Presets represent a direct target, not an implicit authorization to reuse
		// a proxy, its credentials, or an earlier comparison configuration.
		f := a.advanced.form(page)
		*f = advancedForm{initialized: true, target: t.origin, deadline: p.Deadline}
		if page == 6 {
			f.target = net.JoinHostPort(t.host, t.port)
		}
	default:
		return
	}
	a.navigate(page)
}
func (a *workspace) analysisView(c *ui.Context) {
	s := &a.analysis
	t := c.Theme()
	if !s.loaded && !a.storageBusy() {
		a.refreshAnalysis()
	}
	ui.Scroll(c.Key("analysis-scroll")).Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		ui.Row(c).Gap(8).Wrap().Children(func() {
			ui.Segmented(c.Key("analysis-tab"), &s.tab, a.tr("Targets"), a.tr("Related evidence"), a.tr("A/B comparison")).Label(a.tr("Analysis view"))
			ui.Spacer(c)
			if ui.Button(c, a.tr("Refresh evidence")).Disabled(a.storageBusy() || s.loading || a.library.store == nil).Clicked() {
				a.refreshAnalysis()
			}
		})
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
	for _, p := range s.presets {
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
				label := "Remove"
				if s.remove == p.ID {
					label = "Confirm remove"
				}
				if ui.Button(c, a.tr(label)).Disabled(locked).Clicked() {
					if s.remove != p.ID {
						s.remove = p.ID
					} else {
						if s.deleting == nil {
							s.deleting = map[int64]bool{}
						}
						if !s.deleting[p.ID] {
							s.deleting[p.ID] = true
							id := p.ID
							job := journalJob{kind: "delete target preset", write: true, run: func(ctx context.Context, store *journal.Store) (any, error) { return nil, store.DeletePreset(ctx, id) }}
							job.apply = func(_ any, e error) {
								delete(s.deleting, id)
								s.remove = 0
								if e != nil {
									s.notice = e.Error()
									return
								}
								s.loaded = false
								a.refreshAnalysis()
							}
							if e := a.library.db.submitOrError(job); e != nil {
								delete(s.deleting, id)
								s.remove = 0
								s.notice = e.Error()
							}
						}
					}
				}
			})
		})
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
			}
			if ui.Button(c, a.tr("Related evidence")).Clicked() {
				s.host = recordHost("", v)
				s.baseline = 0
				s.candidate = 0
				s.selected = 0
				s.tab = 1
				s.offset = 0
				s.kind = ""
			}
		})
	}
}
func relatedRecords(rows []journal.Record, host, kind string) []journal.Record {
	h := recordHost("", host)
	if h == "" {
		return nil
	}
	var out []journal.Record
	for _, r := range rows {
		if (kind == "" || r.Kind == kind) && recordHost(r.Kind, r.Target) == h {
			out = append(out, r)
		}
	}
	return out
}
func (a *workspace) relatedView(c *ui.Context) {
	s := &a.analysis
	t := c.Theme()
	ui.Text(c, a.tr("Match by exact normalized hostname, across tools. This is not a causal link or a single session.")).FontSize(11).TextColor(t.TextMuted)
	if ui.SearchField(c.Key("related-host"), &s.host).Label(a.tr("Related host")).Placeholder(a.tr("Hostname or origin")).MaxLength(300).Changed() {
		s.offset = 0
		s.selected = 0
		s.baseline = 0
		s.candidate = 0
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
		s.offset = 0
	}
	rows := relatedRecords(s.records, s.host, s.kind)
	ui.Textf(c, a.tr("%d matching observations in latest 1000"), len(rows)).FontSize(12).Bold()
	ui.Row(c).Gap(8).Children(func() {
		ui.Textf(c, "A: %s   B: %s", selectionID(s.baseline), selectionID(s.candidate)).FontSize(11).TextColor(t.TextMuted).Grow(1)
		if ui.Button(c, a.tr("Clear selection")).Disabled(s.baseline == 0 && s.candidate == 0).Clicked() {
			s.baseline = 0
			s.candidate = 0
		}
	})
	if len(rows) == 0 {
		ui.Text(c, a.tr("No matching observations")).TextColor(t.TextMuted)
		return
	}
	s.offset = max(0, min(s.offset, ((len(rows)-1)/20)*20))
	ui.Row(c).Gap(8).Children(func() {
		if ui.Button(c, a.tr("Newer")).Disabled(s.offset == 0).Clicked() {
			s.offset -= 20
		}
		if ui.Button(c, a.tr("Older")).Disabled(s.offset+20 >= len(rows)).Clicked() {
			s.offset += 20
		}
		ui.Textf(c, "%d–%d / %d", s.offset+1, min(s.offset+20, len(rows)), len(rows)).FontSize(11)
		ui.Spacer(c)
		if ui.Button(c, a.tr("A/B comparison")).Clicked() {
			s.tab = 2
		}
	})
	ui.Column(c).Gap(0).Border(1, t.Border).Radius(cardRadius).Background(t.Surface).Children(func() {
		for _, r := range rows[s.offset:min(s.offset+20, len(rows))] {
			ui.Column(c.Key(fmt.Sprintf("related-%d", r.ID))).Padding(9).Gap(5).Children(func() {
				ui.Row(c).Gap(7).Wrap().Children(func() {
					ui.Text(c, a.tr(r.Kind)+" · "+r.Target).Grow(1).MinWidth(0).SingleLine().Tooltip(r.Target).FontSize(12).Bold()
					a.statusText(c, r.State)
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
					if ui.Button(c, a.tr("Details")).Clicked() {
						if s.selected == r.ID {
							s.selected = 0
						} else {
							s.selected = r.ID
						}
					}
				})
				ui.Text(c, r.At.Local().Format("2006-01-02 15:04:05")+" · "+r.Route+" · "+recordTime(r)).FontSize(11).TextColor(t.TextMuted)
				if s.selected == r.ID {
					a.detailPanel(c, fmt.Sprintf("related-detail-%d", r.ID), func() {
						ui.Text(c, r.Note).FontSize(12)
						ui.Text(c, r.Anomaly).FontSize(11)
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
func recordTime(r journal.Record) string {
	if r.LatencyMS == nil {
		return "—"
	}
	return fmt.Sprintf("%.2f ms", *r.LatencyMS)
}
func recordSummary(r journal.Record) string {
	return fmt.Sprintf("#%d %s | %s | %s | %s | %s\nDuration: %s; HTTP status: %s; successes: %d/%d\n%s\n%s", r.ID, r.At.Format(time.RFC3339Nano), r.Kind, r.Target, r.Route, r.State, recordTime(r), httpStatusText(r.HTTPStatus), r.Success, r.Attempts, r.Note, r.Anomaly)
}
func comparableRecords(a, b journal.Record) bool {
	if a.ID <= 0 || b.ID <= 0 || a.ID == b.ID || a.Kind != b.Kind || a.Target != b.Target || a.Route != b.Route || a.TaskID != b.TaskID || a.State != "OK" || b.State != "OK" || a.LatencyMS == nil || b.LatencyMS == nil {
		return false
	}
	// DNS qtype, transfer payload, route and stream observation duration differ.
	// Only compare like metrics whose configuration is available in summaries.
	switch a.Kind {
	case "Diagnostics", "TCP", "ICMP", "Monitor TCP", "Monitor HTTP":
		return true
	}
	return false
}
func (a *workspace) historyCompare(c *ui.Context) {
	s := &a.analysis
	t := c.Theme()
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
				ui.Text(c, []string{"A · " + a.tr("Baseline"), "B · " + a.tr("Candidate")}[i]).Bold()
				if r == nil {
					ui.Text(c, a.tr("Not selected")).TextColor(t.TextMuted)
					return
				}
				ui.Text(c, r.Kind+" · "+r.Target).FontSize(12)
				ui.Text(c, r.At.Local().Format("2006-01-02 15:04:05")+" · "+r.Route).FontSize(11).TextColor(t.TextMuted)
				a.statusText(c, r.State)
				ui.Text(c, recordTime(*r)).FontSize(20).Bold()
				ui.Textf(c, a.tr("HTTP status %s · %d/%d successes"), httpStatusText(r.HTTPStatus), r.Success, r.Attempts).FontSize(11)
				ui.Text(c, r.Note).FontSize(11).TextColor(t.TextMuted)
			})
		}
	})
	if x != nil && y != nil {
		if comparableRecords(*x, *y) {
			ui.Textf(c, a.tr("Observed duration difference B − A: %+.2f ms"), *y.LatencyMS-*x.LatencyMS).FontSize(16).Bold()
		} else {
			ui.Text(c, a.tr("No comparable duration delta for these observations.")).FontSize(12).TextColor(t.Warning)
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
		out += "\nNo comparable duration delta for these observations."
	}
	return out + "\nDifferent times and hidden configuration may affect results; differences do not establish a cause."
}
