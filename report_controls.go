package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// A missing measurement has no label or dangling separator.
func observationLine(parts ...string) string {
	fields := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			fields = append(fields, part)
		}
	}
	return strings.Join(fields, " · ")
}

// The warning belongs to the result, so a keyboard jump to the result
// cannot scroll past the fact that the form was edited. No raw input is
// retained for comparison. Only the current page's presentation can close.
func (a *workspace) resultHeading(c *ui.Context, page int, title string, edited, running bool, copyReport func() string) (closed bool) {
	reader := &a.readers[page]
	if edited {
		reader.mark(ui.Text(c, a.tr(earlierReport))).FontSize(12).Bold().TextColor(c.Theme().Warning)
	}
	reader.mark(ui.Row(c.Key("result-heading"))).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).Grow(1).MinWidth(0).FontSize(16).Bold().SingleLine().Tooltip(title)
		if copyReport != nil && ui.Button(c, a.tr("Copy selected report")).Clicked() {
			a.copyText(c, copyReport())
		}
		if !running && ui.Button(c, a.tr("Close report")).Tooltip(a.tr("Hide this report without deleting any history.")).Clicked() {
			reader.scroll.Y = 0
			reader.seen = false
			closed = true
		}
	})
	return closed
}

func (v *advancedResult) inputsChanged() {
	v.edited = len(v.reports) > 0
	v.message, v.invalid = "", false
}

func (s *toolState) probeInputsChanged(submitted bool) {
	s.probeEdited = len(s.samples) > 0 || s.hold != nil
	if !submitted {
		s.message = ""
	}
}

func (s *toolState) dnsInputsChanged(submitted bool) {
	s.dnsEdited = len(s.records) > 0
	if !submitted {
		s.dnsMessage = ""
	}
}

func (a *workspace) protocolGuide(c *ui.Context, page int, f *advancedForm, invalid bool) {
	title, body := "HTTP exchange", "Compare phase durations, connection reuse and the returned status. A response can still indicate an application error."
	switch page {
	case 6:
		title, body = "Handshake and certificate", "Review the negotiated protocol, verification result and certificate validity. No web page is downloaded."
	case 7:
		title, body = "Connection routes", "The direct and proxy results are listed separately when comparison is selected. Timings describe this observation only."
	case 8:
		title, body = "Event timeline", "A read may contain part of an event or several events. Compare read times with complete events. Content is not kept."
	case 9:
		title, body = "Message timeline", "Review the HTTP upgrade, message timing and how the connection closed. Sent and received text is excluded from reports."
	}
	if invalid {
		title = "Check your input"
	} else if strings.TrimSpace(f.target) == "" {
		title = "Enter a target to begin"
	} else if f.needsProxy(page) && strings.TrimSpace(f.proxy) == "" {
		title = "Proxy address required"
	}
	t := c.Theme()
	ui.Column(c).Padding(16).Gap(6).Border(1, t.Border).Radius(cardRadius).Children(func() {
		ui.Text(c, a.tr(title)).FontSize(16).Bold()
		ui.Text(c, a.tr(body)).FontSize(12).TextColor(t.TextMuted)
	})
}
