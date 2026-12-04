package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"netscope/internal/protocol"
	"time"
)

func (a *workspace) quicEvidence(c *ui.Context, q protocol.QUICStats) {
	t := c.Theme()
	ui.Column(c).Padding(12).Gap(8).Radius(cardRadius).Border(1, t.Border).Background(t.Surface).Children(func() {
		ui.Text(c, a.tr("QUIC transport evidence")).FontSize(16).Bold()
		ui.Text(c, q.Version).FontSize(11).TextColor(t.TextMuted)
		for _, row := range [][][2]string{
			{{"Smoothed RTT", quicRTT(q.SmoothedRTT)}, {"Minimum RTT", quicRTT(q.MinRTT)}, {"Latest RTT", quicRTT(q.LatestRTT)}},
			{{"RTT variation", ms(q.MeanDeviation)}, {"Congestion window", fmt.Sprintf("%d B", q.CongestionWindow)}},
			{{"QUIC bytes sent", fmt.Sprint(q.BytesSent)}, {"QUIC bytes received", fmt.Sprint(q.BytesReceived)}},
			{{"Packets sent", fmt.Sprint(q.PacketsSent)}, {"Packets received", fmt.Sprint(q.PacketsReceived)}, {"Declared lost packets", fmt.Sprint(q.PacketsLost)}},
		} {
			ui.Row(c).Gap(12).Wrap().Children(func() {
				for _, m := range row {
					ui.Column(c.Key(m[0])).Grow(1).MinWidth(110).Gap(4).Children(func() {
						ui.Text(c, a.tr(m[0])).FontSize(11).TextColor(t.TextMuted)
						ui.Text(c, m[1]).FontSize(15).Bold().FontFeatures("tnum")
					})
				}
			})
		}
		ui.Text(c, a.tr("Snapshot before teardown. QUIC loss declarations can be revised; not IP packet loss or physical link traffic.")).FontSize(11).TextColor(t.TextMuted)
	})
}

func quicRTT(d time.Duration) string {
	if d <= 0 {
		return "—"
	}
	return ms(d)
}
