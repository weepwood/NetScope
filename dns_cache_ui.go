package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"netscope/internal/probe"
)

func (a *workspace) dnsCacheEvidence(c *ui.Context, rows []probe.DNSResult) {
	points := probe.CachePoints(rows)
	if len(points) == 0 {
		return
	}
	t := c.Theme()
	ui.Column(c).Padding(12).Gap(7).Radius(cardRadius).Border(1, t.Border).Background(t.Surface).Children(func() {
		ui.Text(c, a.tr("Observed minimum answer TTL")).FontSize(16).Bold()
		var peak uint32 = 1
		for _, p := range points {
			peak = max(peak, p.MinTTL)
		}
		for _, p := range points {
			ui.Row(c.Key(fmt.Sprint(p.Round))).Gap(8).Children(func() {
				ui.Textf(c, "#%d · +%.1fs", p.Round, p.Elapsed.Seconds()).Width(100).FontSize(11)
				ui.Box(c).Grow(1).Height(12).Draw(func(painter *ui.Painter, r ui.Rect) {
					painter.Fill(r, t.Border, 3)
					if p.Valid {
						r.W *= float32(p.MinTTL) / float32(peak)
						painter.Fill(r, t.Accent, 3)
					}
				})
				value := "—"
				if p.Valid {
					value = fmt.Sprintf("%ds", p.MinTTL)
				}
				ui.Text(c, value).Width(65).FontSize(12).FontFeatures("tnum")
			})
		}
		ui.Text(c, a.tr("TTL changes may reflect cache aging, refresh, or changed answers; not proof of a cache hit. Minimum includes the alias chain.")).FontSize(11).TextColor(t.TextMuted)
	})
}
