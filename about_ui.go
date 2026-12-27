package main

import (
	"runtime"

	"github.com/egoist/mygo/ui"
)

// Keep the copied support line independent of the workspace and the OS
// account. This identifies the running binary, even under emulation.
func buildPlatform() string {
	platform, arch := runtime.GOOS, runtime.GOARCH
	switch platform {
	case "darwin":
		platform = "macOS"
	case "windows":
		platform = "Windows"
	case "linux":
		platform = "Linux"
	}
	if arch == "amd64" {
		arch = "x64"
	}
	return platform + " · " + arch
}

func versionSummary() string {
	return "NetScope v" + appVersion + " · " + buildPlatform()
}

func (a *workspace) aboutView(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c.Key("about-scroll")).Grow(1).Padding(pageInset).Gap(sectionGap).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(14).Children(func() {
			ui.Column(c).Size(54, 54).Radius(15).Background(t.Accent).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(c, brandIcon).FontSize(32).TextColor(t.AccentText)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, "NetScope").FontSize(22).Bold()
				ui.Text(c, "v"+appVersion+" · "+buildPlatform()).FontSize(12).TextColor(t.TextMuted)
			})
			if ui.Button(c, a.tr("Copy version")).Tooltip(versionSummary()).Clicked() {
				a.copyText(c, versionSummary())
			}
		})
		card := func(key, title string, contents func()) {
			ui.Column(c.Key(key)).Padding(14).Gap(8).Border(1, t.Border).Radius(cardRadius).Background(t.Surface).Children(func() {
				ui.Text(c, title).FontSize(15).Bold()
				contents()
			})
		}
		card("about-data", a.tr("Local data and privacy"), func() {
			ui.Text(c, a.tr("History, saved sessions and settings stay on this device. Local data, backups and exports are unencrypted.")).FontSize(12)
			ui.Text(c, a.tr("No telemetry. Running a tool or enabling a monitor can send requests to the selected service.")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Wrap().Children(func() {
				if ui.Button(c, a.tr("Privacy settings")).Clicked() {
					a.openPrivacy()
				}
				if ui.Button(c, a.tr("Go to backups")).Clicked() {
					a.navigate(14)
					a.settings.jumpToBackup = true
				}
			})
		})
		card("about-use", a.tr("Reading a diagnostic"), func() {
			ui.Text(c, a.tr("Connection diagnostics check DNS, TCP, TLS for HTTPS, and response headers within 15 seconds. A response can still contain an HTTP error.")).FontSize(12)
			ui.Text(c, a.tr("Use only endpoints you are authorized to test. Avoid URLs containing sensitive path or query values.")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				if ui.Button(c, a.tr("View shortcuts")).Clicked() {
					a.shortcutsOpen = true
				}
				ui.Text(c, a.tr("F6 History · F7 Monitor · F8 Settings")).FontSize(11).TextColor(t.TextMuted)
			})
		})
	})
}
