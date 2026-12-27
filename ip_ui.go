package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"netscope/internal/network"
)

type addressRead struct {
	rows   []network.Address
	failed bool
}
type localAddressView struct {
	local                    []network.Address
	localLoaded, localFailed bool
	pending                  chan addressRead
	ignoreReply              bool
	offset                   ui.ScrollState
}

// Interface enumeration may wait on the OS. Use one read at a time and
// deliver only on the UI thread, separately from provider observations.
// The buffered reply never blocks the worker if the window closes.
func (s *localAddressView) refresh(read func() ([]network.Address, error)) {
	if s.pending != nil {
		return
	}
	replies := make(chan addressRead, 1)
	s.pending, s.localFailed = replies, false
	go func() {
		rows, err := read()
		replies <- addressRead{rows: rows, failed: err != nil}
	}()
}

func (s *localAddressView) collectAddresses() bool {
	select {
	case reply := <-s.pending:
		if s.ignoreReply {
			*s = localAddressView{}
			return true
		}
		s.pending, s.localFailed = nil, reply.failed
		if !reply.failed {
			s.local, s.localLoaded, s.offset = reply.rows, true, ui.ScrollState{}
		}
		return true
	default:
		return false
	}
}

func (a *workspace) localInterfaces(c *ui.Context) {
	s := &a.network.localAddressView
	t := c.Theme()
	ui.Column(c.Key("interfaces")).Gap(9).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
			ui.Text(c, a.tr("Local interfaces")).FontSize(16).Bold().Grow(1)
			if (s.localLoaded || s.pending != nil) && !s.ignoreReply && ui.Button(c, a.tr("Hide addresses")).Clicked() {
				// Keep the single in-flight read until it returns, but never
				// show its addresses after the user chose to hide them.
				*s = localAddressView{pending: s.pending, ignoreReply: s.pending != nil}
			}
			if ui.Button(c, a.tr("Refresh local addresses")).Disabled(s.pending != nil || a.closing).Clicked() {
				s.refresh(network.LocalAddresses)
			}
		})
		switch {
		case s.pending != nil:
			if s.ignoreReply {
				ui.Text(c, a.tr("Addresses hidden. Refresh will be available when the current read finishes.")).FontSize(12).TextColor(t.TextMuted)
			} else {
				ui.Text(c, a.tr("Reading local addresses…")).FontSize(12).TextColor(t.Accent)
			}
			if !a.nativePulse {
				c.After(80 * time.Millisecond)
			}
		case s.localFailed:
			message := "Local interface enumeration failed"
			if len(s.local) > 0 {
				message = "Refresh failed. Showing the previous local addresses."
			}
			ui.Text(c, a.tr(message)).FontSize(12).TextColor(t.Warning)
		case !s.localLoaded:
			ui.Text(c, a.tr("Inspect active local interfaces without network requests.")).FontSize(12).TextColor(t.TextMuted)
		case len(s.local) == 0:
			ui.Text(c, a.tr("No active local addresses found.")).FontSize(12).TextColor(t.TextMuted)
		}
		if len(s.local) == 0 {
			return
		}
		rows := ui.Scroll(c.Key("local-addresses")).TrackScroll(&s.offset).KeepScrollbars(true).Height(float32(min(6, len(s.local)) * 40)).Background(t.Surface).Radius(cardRadius)
		if a.network.ip == nil {
			a.readers[13].mark(rows)
		}
		rows.Children(func() {
			for i, v := range s.local {
				ui.Row(c.Key(fmt.Sprintf("local-%d", i))).Height(40).Padding(0, 14, 0, 10).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, v.Interface).Width(106).SingleLine().Bold().Tooltip(v.Interface).FontSize(12)
					ui.Text(c, v.IP).Grow(1).MinWidth(0).FontSize(12).SingleLine().Tooltip(v.IP)
					ui.Text(c, v.Family).FontSize(11).TextColor(t.TextMuted)
					if ui.Button(c, a.tr("Copy")).Tooltip(a.tr("Copy address")).Clicked() {
						a.copyText(c, v.IP)
					}
				})
			}
		})
	})
}

func (a *workspace) ipView(c *ui.Context) {
	s := &a.network
	t := c.Theme()
	reader := &a.readers[13]
	ui.Scroll(c.Key("ip-scroll")).TrackScroll(&reader.scroll).Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		a.localInterfaces(c)
		ui.Column(c).Padding(14).Gap(8).Border(1, t.Border).Background(t.Surface).Radius(cardRadius).Children(func() {
			ui.Text(c, a.tr("External IP / ASN provider")).FontSize(16).Bold()
			if ui.TextInput(c.Key("ip-endpoint"), &s.ipEndpoint).Label(a.tr("IP information endpoint")).Placeholder(a.tr("https://your-ip-info-provider/path")).MaxLength(2048).Disabled(a.anyBusy()).Changed() {
				s.ipEdited, s.message[2] = s.ip != nil, ""
			}
			ui.Text(c, a.tr("Explicit request only. Prefer HTTPS. The provider sees your connection; response may be a plain IP or JSON with ip, asn and org.")).FontSize(11).TextColor(t.TextMuted)
			a.networkActions(c, 13, "Query provider")
			a.networkNotice(c, 13)
		})
		if v := s.ip; v != nil {
			title := a.tr(v.State)
			if v.Provider != "" {
				title += " · " + v.Provider
			}
			if a.resultHeading(c, 13, title, s.ipEdited, s.busy && s.page == 13, nil) {
				s.ip, s.ipEdited, s.message[2] = nil, false, ""
				return
			}
			if v.IP != "" {
				ui.Text(c, v.IP).FontSize(16).Bold()
			}
			if v.ASN != "" || v.Organization != "" {
				asn, org := v.ASN, v.Organization
				if asn == "" {
					asn = "—"
				}
				if org == "" {
					org = "—"
				}
				ui.Textf(c, a.tr("ASN %s · Organization %s"), asn, org).FontSize(12)
			}
			if v.Detail != "" {
				ui.Text(c, a.tr(v.Detail)).FontSize(12).TextColor(t.TextMuted)
			}
		}
	})
}
