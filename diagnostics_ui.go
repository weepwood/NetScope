package main

import (
	"fmt"
	"net"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/diagnostic"
)

const earlierReport = "Inputs changed. The report below is from the previous run."
const historicalReport = "Viewing a saved result. The inputs above have not been changed."

func (a *workspace) diagnosticInputsChanged() {
	a.message = ""
	if a.report != nil && a.reportNote != historicalReport {
		a.reportNote = earlierReport
	}
}

// This preview uses only the entered text. It never resolves a name or
// starts a connection, and it does not retain an extra copy of the URL.
func stageLabels(raw string) [4]string {
	labels := [4]string{"Name resolution", "Open connection", "Certificate check", "Response headers"}
	if t, err := diagnostic.Parse(raw); err == nil {
		if net.ParseIP(t.Host) != nil {
			labels[0] = "Skipped for IPs"
		}
		if t.URL.Scheme == "http" {
			labels[2] = "Skipped for HTTP"
		}
	}
	return labels
}

func (a *workspace) diagnosticGuide(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Gap(16).Padding(18).Border(1, t.Border).Radius(cardRadius).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
			ui.Text(c, a.tr("Ready to diagnose")).FontSize(17).Bold().Grow(1)
			ui.Text(c, a.tr("Direct connection · No redirects")).FontSize(11).TextColor(t.TextMuted)
		})
		labels := stageLabels(a.target)
		stagePages := [4]int{4, 3, 6, 5}
		ui.Row(c).Gap(8).Children(func() {
			for i, stage := range []string{"DNS", "TCP", "TLS", "HTTP"} {
				color := t.Accent
				if labels[i] == "Skipped for IPs" || labels[i] == "Skipped for HTTP" {
					color = t.TextMuted
				}
				ui.Column(c.Key(stage)).Grow(1).Basis(0).MinWidth(0).Gap(6).Children(func() {
					ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
						icon := pages[stagePages[i]].icon
						ui.Row(c).Size(30, 30).Radius(9).Background(color.Alpha(.10)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
							ui.Icon(c, navIcons[icon]).FontSize(17).TextColor(color)
						})
						if i < 3 {
							ui.Box(c).Grow(1).Height(1).Background(t.Border)
						}
					})
					ui.Text(c, stage).FontSize(14).Bold()
					ui.Text(c, a.tr(labels[i])).FontSize(12).TextColor(t.TextMuted)
				})
			}
		})
		ui.Divider(c)
		ui.Text(c, a.tr("Use an authorized host or URL. Reports omit paths and queries.")).FontSize(12).TextColor(t.TextMuted)
	})
	ui.Row(c).Gap(10).AlignItems(ui.Stretch).Children(func() {
		a.homeLink(c, 1, "Review history", "Previous results")
		if a.library.store != nil {
			a.homeLink(c, analysisPage, "Saved targets", "Reuse a preset")
		}
		a.homeLink(c, 14, "Local data", "Backups and recovery")
	})
}

func (a *workspace) homeLink(c *ui.Context, page int, label, detail string) {
	t := c.Theme()
	key := a.tr(label)
	item := ui.Button(c.Key(label), "").Label(key).Grow(1).Basis(0).MinWidth(0).Padding(14).Gap(10).AlignItems(ui.Center).Tooltip(a.tr(detail))
	item.Children(func() {
		ui.Icon(c, navIcons[pages[page].icon]).FontSize(19).TextColor(t.Accent)
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, key).FontSize(13).Bold()
			ui.Text(c, a.tr(detail)).FontSize(11).TextColor(t.TextMuted)
		})
	})
	if item.Clicked() {
		a.navigate(page)
		if page == analysisPage {
			a.analysis.tab = 0
			a.analysis.scroll.Y = 0
		}
		if page == 14 {
			a.settings.jumpToBackup = true
		}
	}
}

func measuredDuration(d time.Duration) string {
	switch {
	case d < 0:
		return "—"
	case d == 0:
		return "0 ms"
	case d < time.Microsecond:
		return "<1 µs"
	case d < time.Millisecond:
		return d.Round(time.Microsecond).String()
	case d < time.Second:
		return fmt.Sprintf("%.2f ms", float64(d)/float64(time.Millisecond))
	default:
		return d.Round(time.Millisecond).String()
	}
}

func (a *workspace) diagnosticSummary(r diagnostic.Report) (string, string) {
	for _, step := range r.Steps {
		switch step.State {
		case "Failed":
			return fmt.Sprintf(a.tr("Stopped at %s. See the stage details below."), step.Name), "Failed"
		case "Timeout":
			return fmt.Sprintf(a.tr("%s timed out. Later stages did not run."), step.Name), "Timeout"
		case "Canceled":
			return fmt.Sprintf(a.tr("Canceled during %s."), step.Name), "Canceled"
		}
	}
	switch {
	case r.StatusCode >= 400:
		return fmt.Sprintf(a.tr("Connected. The server returned HTTP %d, an error response."), r.StatusCode), "Partial"
	case r.StatusCode >= 300:
		return fmt.Sprintf(a.tr("Received HTTP %d. Redirects are not followed."), r.StatusCode), "Complete"
	case r.StatusCode > 0:
		return fmt.Sprintf(a.tr("Received HTTP %d. Only response headers were checked."), r.StatusCode), "Complete"
	default:
		return a.tr("No HTTP response was recorded."), "Incomplete"
	}
}

func diagnosticStageState(s diagnostic.Step, code int) (string, string) {
	if s.Name == "HTTP" && s.State == "OK" && code > 0 {
		if code >= 400 {
			return "Received", "Partial"
		}
		return "Received", "OK"
	}
	return s.State, s.State
}

func (a *workspace) diagnosticStageDetail(s diagnostic.Step, code int) string {
	if s.Name == "HTTP" && s.State == "OK" && code > 0 {
		return fmt.Sprintf(a.tr("HTTP %d · Headers received, body not read."), code)
	}
	return a.tr(s.Detail)
}

func (a *workspace) reportHeader(c *ui.Context, r diagnostic.Report) {
	t := c.Theme()
	if a.reportNote != "" {
		a.readers[0].mark(ui.Text(c, a.tr(a.reportNote))).FontSize(12).Bold().TextColor(t.Warning)
	}
	a.readers[0].mark(ui.Row(c)).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, r.Target).FontSize(14).Bold().SingleLine().Tooltip(r.Target)
			family := a.tr(string(r.Family))
			if r.ConnectedFamily != "" {
				family += fmt.Sprintf(a.tr(" · connected %s"), r.ConnectedFamily)
			}
			ui.Text(c, family+" · "+r.Started.Local().Format("2006-01-02 15:04:05")).FontSize(11).TextColor(t.TextMuted)
		})
		if a.library.store != nil && ui.Button(c, a.tr("Related evidence")).Clicked() {
			a.openAnalysis("Diagnostics", r.Target)
		}
		if ui.Button(c, a.tr("Close report")).Tooltip(a.tr("Hide this report without deleting any history.")).Clicked() {
			a.report = nil
			a.reportNote = ""
			a.readers[0] = resultViewport{}
		}
	})
	if a.report == nil {
		return
	}
	line, state := a.diagnosticSummary(r)
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Box(c).Size(7, 7).Radius(4).Background(statusColor(t, state))
		ui.Text(c, line).Grow(1).MinWidth(0).FontSize(13).Bold()
	})
}

func (a *workspace) stageTiming(c *ui.Context, step diagnostic.Step, total time.Duration) {
	t := c.Theme()
	ui.Column(c).Gap(5).Width(98).Children(func() {
		if step.State == "Skipped" {
			ui.Text(c, "—").TextColor(t.TextMuted)
			return
		}
		ui.Text(c, measuredDuration(step.Duration)).FontSize(12).FontFeatures("tnum")
		if total <= 0 || step.Duration <= 0 {
			return
		}
		ratio := min(1, float64(step.Duration)/float64(total))
		ui.Row(c).Size(92, 4).Radius(2).Background(t.Border).Tooltip(fmt.Sprintf(a.tr("%.1f%% of total time"), ratio*100)).Children(func() {
			color := t.Accent
			if step.State != "OK" {
				color = statusColor(t, step.State)
			}
			ui.Box(c).Size(max(1, float32(ratio*92)), 4).Radius(2).Background(color)
		})
	})
}
