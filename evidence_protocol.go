package main

import (
	"fmt"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/protocol"
)

type eventMetrics struct {
	Count, Gaps, Long, Burst int
	First, Median, Max, Tail time.Duration
	Bytes                    int64
}

func summarizeEvents(events []protocol.Event, total, threshold time.Duration) eventMetrics {
	m := eventMetrics{Count: len(events)}
	if len(events) == 0 {
		return m
	}
	m.First = events[0].At
	m.Tail = max(0, total-events[len(events)-1].At)
	var gaps []time.Duration
	for i, e := range events {
		m.Bytes += int64(e.Bytes)
		if i == 0 {
			continue
		}
		gap := e.At - events[i-1].At
		if gap < 0 {
			continue
		}
		gaps = append(gaps, gap)
		if gap >= threshold {
			m.Long++
		}
		if gap <= 20*time.Millisecond {
			m.Burst++
		}
	}
	m.Gaps = len(gaps)
	if len(gaps) > 0 {
		sort.Slice(gaps, func(i, j int) bool { return gaps[i] < gaps[j] })
		lo, hi := gaps[(len(gaps)-1)/2], gaps[len(gaps)/2]
		m.Median = lo + (hi-lo)/2
		m.Max = gaps[len(gaps)-1]
	}
	return m
}
func pairReports(reports []protocol.Report, selected protocol.Report, otherRoute bool) (protocol.Report, bool) {
	var found protocol.Report
	count := 0
	for _, r := range reports {
		if r.Mode != selected.Mode || r.Target != selected.Target || r.Request != selected.Request {
			continue
		}
		if otherRoute {
			if (r.Route == "Direct") == (selected.Route == "Direct") {
				continue
			}
		} else if r.Route != selected.Route {
			continue
		}
		found = r
		count++
	}
	return found, count == 1
}

type evidenceValue struct {
	text     string
	duration time.Duration
	valid    bool
}

func durationEvidence(d time.Duration, ok bool) evidenceValue {
	if !ok {
		return evidenceValue{text: "—"}
	}
	return evidenceValue{ms(d), d, true}
}
func spanEvidence(r protocol.Report, name string) evidenceValue {
	var match []protocol.Span
	for _, v := range r.Spans {
		if v.Name == name {
			match = append(match, v)
		}
	}
	if len(match) == 0 {
		return evidenceValue{text: "—"}
	}
	if len(match) > 1 {
		return evidenceValue{text: fmt.Sprintf("%d intervals", len(match))}
	}
	v := match[0]
	if v.State != "OK" {
		return evidenceValue{text: v.State}
	}
	if v.End <= v.Start {
		return evidenceValue{text: "Point event"}
	}
	return durationEvidence(v.End-v.Start, true)
}
func (a *workspace) protocolComparisons(c *ui.Context, v *advancedResult) {
	r := v.reports[v.selected]
	other, hasOther := pairReports(v.reports, r, true)
	previous, hasPrevious := pairReports(v.previous, r, false)
	if !hasOther && !hasPrevious {
		return
	}
	if ui.Button(c, a.tr(map[bool]string{true: "Hide comparison", false: "Compare evidence"}[v.compareOpen])).Clicked() {
		v.compareOpen = !v.compareOpen
	}
	if !v.compareOpen {
		return
	}
	if hasOther {
		direct, proxy := r, other
		if direct.Route != "Direct" {
			direct, proxy = proxy, direct
		}
		a.protocolPair(c, "route-compare", "Direct / proxy evidence", direct, proxy, true)
	}
	if hasPrevious {
		a.protocolPair(c, "previous-compare", "Previous run / current run", previous, r, false)
	}
}
func (a *workspace) protocolPair(c *ui.Context, key, title string, x, y protocol.Report, routes bool) {
	t := c.Theme()
	ui.Column(c.Key(key)).Padding(12).Gap(8).Border(1, t.Border).Radius(cardRadius).Background(t.Surface).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			ui.Text(c, a.tr(title)).FontSize(15).Bold().Grow(1)
			if ui.Button(c, a.tr("Copy comparison")).Clicked() {
				note := "Previous run matches origin, route and request number only. Paths and other settings may differ."
				if routes {
					note = "Route tests are sequential. Proxy DNS and tunnel internals are not directly measured; stage durations are not additive."
				}
				a.copyText(c, "A\n"+x.Text()+"\nB\n"+y.Text()+"\n"+note)
			}
		})
		ui.Text(c, x.Target+" · "+fmt.Sprintf(a.tr("Request %d"), x.Request)).FontSize(11).TextColor(t.TextMuted)
		for i, r := range []protocol.Report{x, y} {
			ui.Row(c).Gap(6).Wrap().Children(func() {
				ui.Text(c, []string{"A", "B"}[i]+" · "+a.tr(r.Route)).FontSize(12).Bold().Grow(1).MinWidth(100)
				a.statusText(c, r.State)
				ui.Text(c, fmt.Sprintf("HTTP %s · %s", httpStatusText(r.Status), r.HTTPVersion)).FontSize(11)
				if !r.Started.IsZero() {
					ui.Text(c, r.Started.Local().Format("15:04:05")).FontSize(11).TextColor(t.TextMuted)
				}
			})
		}
		ui.Row(c).Gap(6).Children(func() {
			ui.Text(c, a.tr("Metric")).Grow(1).FontSize(10).TextColor(t.TextMuted)
			for _, label := range []string{"A", "B", "B − A"} {
				ui.Text(c, label).Width(88).FontSize(10).TextColor(t.TextMuted)
			}
		})
		row := func(name string, aa, bb evidenceValue, allowDelta bool) {
			ui.Row(c).Gap(6).Children(func() {
				ui.Text(c, a.tr(name)).Grow(1).MinWidth(0).FontSize(11)
				ui.Text(c, a.tr(aa.text)).Width(88).FontSize(11).FontFeatures("tnum")
				ui.Text(c, a.tr(bb.text)).Width(88).FontSize(11).FontFeatures("tnum")
				delta := "—"
				if allowDelta && aa.valid && bb.valid {
					delta = fmt.Sprintf("%+.2f ms", float64(bb.duration-aa.duration)/float64(time.Millisecond))
				}
				ui.Text(c, delta).Width(88).FontSize(11).FontFeatures("tnum")
			})
		}
		// Only matching observations are compared; partial/failed total is a stop
		// time, not a completed transfer duration.
		completed := x.State == "Complete" && y.State == "Complete"
		row("Total", durationEvidence(x.Total, true), durationEvidence(y.Total, true), completed && x.Mode != protocol.SSE && x.Mode != protocol.WS)
		row("First response byte", durationEvidence(x.FirstByte, x.HasFirstByte), durationEvidence(y.FirstByte, y.HasFirstByte), true)
		row("Response headers", durationEvidence(x.Headers, x.HasHeaders), durationEvidence(y.Headers, y.HasHeaders), true)
		for _, name := range []string{"Client DNS", "TCP connect", "TLS handshake", "Acquire connection", "SOCKS5 connection", "Proxy CONNECT response"} {
			xx, yy := spanEvidence(x, name), spanEvidence(y, name)
			if xx.text == "—" && yy.text == "—" {
				continue
			}
			// These intervals may refer to different peers, overlap or contain multiple attempts.
			row(name, xx, yy, false)
		}
		if x.ProxyCONNECT > 0 || y.ProxyCONNECT > 0 {
			row("Proxy CONNECT", evidenceValue{text: httpStatusText(x.ProxyCONNECT)}, evidenceValue{text: httpStatusText(y.ProxyCONNECT)}, false)
		}
		row("First event", durationEvidence(firstEvent(x), len(x.Events) > 0), durationEvidence(firstEvent(y), len(y.Events) > 0), true)
		row("First body read", durationEvidence(x.Reads.First, x.Reads.Count > 0), durationEvidence(y.Reads.First, y.Reads.Count > 0), true)
		row("Maximum read gap", durationEvidence(x.Reads.MaxGap, x.Reads.Count > 1), durationEvidence(y.Reads.MaxGap, y.Reads.Count > 1), true)
		ui.Text(c, a.tr("A DNS: ")+a.tr(x.DNSPosition)).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, a.tr("B DNS: ")+a.tr(y.DNSPosition)).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, a.tr("Peer A / B: ")+x.Remote+" / "+y.Remote).FontSize(11).TextColor(t.TextMuted)
		if routes {
			ui.Text(c, a.tr("Route tests are sequential. Proxy DNS and tunnel internals are not directly measured; stage durations are not additive.")).FontSize(11).TextColor(t.TextMuted)
		} else {
			ui.Text(c, a.tr("Previous run matches origin, route and request number only. Paths and other settings may differ.")).FontSize(11).TextColor(t.TextMuted)
		}
	})
}
func firstEvent(r protocol.Report) time.Duration {
	if len(r.Events) > 0 {
		return r.Events[0].At
	}
	return 0
}

type timelineSample struct {
	at     time.Duration
	bytes  int
	index  int64
	gap    time.Duration
	hasGap bool
}

func (a *workspace) streamAnalysis(c *ui.Context, v *advancedResult, r protocol.Report) {
	t := c.Theme()
	if r.Mode == protocol.SSE || r.Mode == protocol.WS {
		ui.Column(c.Key("event-analysis")).Padding(12).Gap(8).Radius(cardRadius).Border(1, t.Border).Background(t.Surface).Children(func() {
			ui.Text(c, a.tr("Event cadence")).FontSize(16).Bold()
			if len(r.Events) == 0 {
				ui.Text(c, a.tr("No complete events observed")).FontSize(12).TextColor(t.TextMuted)
				return
			}
			ui.Row(c).Gap(8).Wrap().Children(func() {
				ui.Text(c, a.tr("Long gap threshold")).FontSize(11)
				ui.Segmented(c.Key("long-gap"), &v.streamThreshold, "1 s", "3 s", "5 s").Label(a.tr("Long gap threshold"))
			})
			m := summarizeEvents(r.Events, r.Total, []time.Duration{time.Second, 3 * time.Second, 5 * time.Second}[selectedIndex(v.streamThreshold, 3)])
			ui.Textf(c, a.tr("%d events · %d payload bytes · first %s · final quiet interval %s"), m.Count, m.Bytes, ms(m.First), ms(m.Tail)).FontSize(12).Bold()
			if m.Gaps > 0 {
				ui.Textf(c, a.tr("Median gap %s · max %s · %d long gaps · %d rapid gaps (≤20 ms)"), ms(m.Median), ms(m.Max), m.Long, m.Burst).FontSize(12)
			} else {
				ui.Text(c, a.tr("At least two complete events are needed for gap statistics.")).FontSize(11).TextColor(t.TextMuted)
			}
			data := make([]timelineSample, 0, len(r.Events))
			for i, e := range r.Events {
				p := timelineSample{at: e.At, index: int64(e.Index), bytes: e.Bytes}
				if i > 0 {
					p.hasGap = true
					p.gap = e.At - r.Events[i-1].At
				}
				data = append(data, p)
			}
			a.timelineChart(c, "event-timeline", data, r.Total, &v.eventWindow, &v.eventIndex, &v.eventMetric)
			ui.Text(c, a.tr("Complete event arrival at the client; comments, incomplete events and server write times are not measured. Rapid gaps may reflect buffering, not proof of it.")).FontSize(11).TextColor(t.TextMuted)
		})
	}
	if r.HasBody && (r.Mode == protocol.HTTP || r.Mode == protocol.SSE) {
		reads := r.Reads
		ui.Column(c.Key("read-analysis")).Padding(12).Gap(8).Radius(cardRadius).Border(1, t.Border).Background(t.Surface).Children(func() {
			ui.Text(c, a.tr("Application body reads")).FontSize(16).Bold()
			if reads.Count == 0 {
				ui.Text(c, a.tr("No nonempty body reads observed")).FontSize(12).TextColor(t.TextMuted)
				return
			}
			ui.Textf(c, a.tr("%d reads · first %s · last %s · final quiet interval %s"), reads.Count, ms(reads.First), ms(reads.Last), ms(reads.Tail)).FontSize(12).Bold()
			if reads.Count > 1 {
				ui.Textf(c, a.tr("Maximum read gap: %s"), ms(reads.MaxGap)).FontSize(12)
			}
			if reads.Count > int64(len(reads.Samples)) {
				ui.Textf(c, a.tr("Showing first %d reads; aggregate covers all %d."), len(reads.Samples), reads.Count).FontSize(11).TextColor(t.TextMuted)
			}
			var data []timelineSample
			for i, e := range reads.Samples {
				p := timelineSample{at: e.At, index: e.Index, bytes: e.Bytes}
				if i > 0 {
					p.hasGap = true
					p.gap = e.At - reads.Samples[i-1].At
				}
				data = append(data, p)
			}
			a.timelineChart(c, "read-timeline", data, r.Total, &v.readWindow, &v.readIndex, &v.readMetric)
			ui.Text(c, a.tr("Read returns include client buffering; they are not TCP packets, server writes or complete SSE events. No payload is retained.")).FontSize(11).TextColor(t.TextMuted)
		})
	}
}
func (a *workspace) timelineChart(c *ui.Context, key string, data []timelineSample, total time.Duration, window *chartWindow, index, metric *int) {
	if len(data) == 0 {
		return
	}
	t := c.Theme()
	total = max(total, time.Microsecond)
	ui.Segmented(c.Key(key+"-metric"), metric, a.tr("Bytes"), a.tr("Gap")).Label(a.tr("Chart metric"))
	a.chartWindowControls(c, key+"-window", window)
	var visible []timelineSample
	var xs []float64
	maxValue := 1.0
	isGap := *metric == 1
	value := func(p timelineSample) (float64, bool) {
		if isGap {
			return float64(p.gap) / float64(time.Millisecond), p.hasGap
		}
		return float64(p.bytes), true
	}
	for _, p := range data {
		v, valid := value(p)
		if !valid {
			continue
		}
		maxValue = max(maxValue, v)
		if x, ok := window.project(float64(p.at) / float64(total)); ok {
			visible = append(visible, p)
			xs = append(xs, x)
		}
	}
	*index = selectedIndex(*index, len(visible))
	chart := ui.Box(c.Key(key)).Height(120)
	if i, ok := chartPointer(chart, 70, 8, xs); ok {
		*index = i
	}
	selected := *index
	chart.Draw(func(p *ui.Painter, r ui.Rect) {
		x, y, w, h := r.X+70, r.Y+9, r.W-78, r.H-20
		if w <= 0 || h <= 0 {
			return
		}
		for i := 0; i <= 2; i++ {
			yy := y + h*float32(i)/2
			p.Line(x, yy, x+w, yy, 1, t.Border)
			if i != 1 {
				label := fmt.Sprintf("%.0f B", maxValue*float64(2-i)/2)
				if isGap {
					label = fmt.Sprintf("%.1f ms", maxValue*float64(2-i)/2)
				}
				p.Text(r.X, yy-5, label, 10, t.TextMuted)
			}
		}
		for i, v := range visible {
			xx := x + w*float32(xs[i])
			n, _ := value(v)
			yy := y + h*(1-float32(n/maxValue))
			p.Line(xx, y+h, xx, yy, 1.5, t.Accent)
			radius := float32(2.5)
			if i == selected {
				radius = 4.5
				p.Line(xx, y, xx, y+h, 1, t.TextMuted)
			}
			p.FillPath((&ui.Path{}).Circle(xx, yy, radius), t.Accent)
		}
	})
	lo, hi := window.bounds()
	ui.Row(c).Children(func() {
		ui.Text(c, ms(time.Duration(float64(total)*lo))).FontSize(10).TextColor(t.TextMuted)
		ui.Spacer(c)
		ui.Text(c, ms(time.Duration(float64(total)*hi))).FontSize(10).TextColor(t.TextMuted)
	})
	if len(visible) == 0 {
		ui.Text(c, a.tr("No samples in this range")).FontSize(11).TextColor(t.TextMuted)
		return
	}
	a.chartStepper(c, key+"-step", index, len(visible))
	p := visible[*index]
	gap := "—"
	if p.hasGap {
		gap = ms(p.gap)
	}
	ui.Textf(c, a.tr("#%d · %s since request start · %d B · gap %s"), p.index, ms(p.at), p.bytes, gap).FontSize(12).Bold()
}
