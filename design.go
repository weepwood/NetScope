package main

import "github.com/egoist/mygo/ui"

const (
	pageInset  = 22
	sectionGap = 14
	cardInset  = 14
	cardRadius = 9
)

// Use native typography, focus, accessibility and interaction semantics.
// Only the app's semantic surfaces and status colors are normalized.
func workspaceTheme(base *ui.Theme, mode int) *ui.Theme {
	switch mode {
	case 1:
		base = ui.LightTheme()
	case 2:
		base = ui.DarkTheme()
	}
	t := *base
	if t.Dark {
		// Brand cyan on dark surfaces, with deep-navy foreground for contrast.
		t.Accent = ui.Hex("#35B8F6")
		t.AccentText = ui.Hex("#07162F")
		t.Background = ui.Hex("#181A1F")
		t.Surface = ui.Hex("#22252B")
		t.SurfaceHover = ui.Hex("#2D313A")
		t.SurfacePressed = ui.Hex("#383F4C")
		t.Border = ui.Hex("#373C46")
		t.TextMuted = ui.Hex("#ABB2BF")
		t.Success = ui.Hex("#66C69A")
		t.Warning = ui.Hex("#E6B66A")
		t.Danger = ui.Hex("#F18B8B")
	} else {
		// A darker signal-blue variant keeps white button/icon foregrounds legible.
		t.Accent = ui.Hex("#0D6FD0")
		t.AccentText = ui.Hex("#FFFFFF")
		t.Background = ui.Hex("#FAFAFB")
		t.Surface = ui.Hex("#F2F3F5")
		t.SurfaceHover = ui.Hex("#E8EBEF")
		t.SurfacePressed = ui.Hex("#DEE4ED")
		t.Border = ui.Hex("#DCE0E5")
		t.TextMuted = ui.Hex("#5F6875")
		t.Success = ui.Hex("#176A47")
		t.Warning = ui.Hex("#915700")
		t.Danger = ui.Hex("#B52936")
	}
	return &t
}
func statusColor(t *ui.Theme, state string) ui.Color {
	switch state {
	case "OK", "Complete", "Verified", "Recovered":
		return t.Success
	case "Failed", "Timeout", "NXDOMAIN", "SERVFAIL", "REFUSED", "No reply":
		return t.Danger
	case "Partial", "Limited", "Alias only", "No data", "Incomplete", "Slow response":
		return t.Warning
	case "Running", "Enabled", "Pending":
		return t.Accent
	default:
		return t.TextMuted
	}
}
