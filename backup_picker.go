package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"netscope/internal/journal"
)

const backupPageSize = 5

type backupPicker struct {
	open    bool
	query   string
	page    int
	matches []journal.BackupInfo
}

func (s *settingsState) selectedBackup() journal.BackupInfo {
	for _, item := range s.backups {
		if item.Name == s.selected {
			return item
		}
	}
	return journal.BackupInfo{}
}

func (s *settingsState) openBackupPicker() {
	s.resetRestore()
	s.picker = backupPicker{open: true, matches: s.backups}
	for i, item := range s.backups {
		if item.Name == s.selected {
			s.picker.page = i / backupPageSize
			break
		}
	}
}

func (s *settingsState) filterBackups() {
	p := &s.picker
	p.page = 0
	q := strings.ToLower(strings.TrimSpace(p.query))
	if q == "" {
		p.matches = s.backups
		return
	}
	p.matches = nil
	for _, b := range s.backups {
		if strings.Contains(strings.ToLower(b.Name), q) || strings.Contains(b.Modified.Local().Format("2006-01-02"), q) {
			p.matches = append(p.matches, b)
		}
	}
}

func (a *workspace) backupDetails(b journal.BackupInfo) string {
	var size string
	switch {
	case b.Bytes == 0:
		size = a.tr("Empty file")
	case !b.CanPreview():
		size = a.tr("Over 128 MiB")
	case b.Bytes < 1<<10:
		size = fmt.Sprintf("%d B", b.Bytes)
	case b.Bytes < 1<<20:
		size = fmt.Sprintf("%.1f KiB", float64(b.Bytes)/1024)
	default:
		size = fmt.Sprintf("%.1f MiB", float64(b.Bytes)/(1<<20))
	}
	details := fmt.Sprintf(a.tr("Modified %s · %s"), b.Modified.Local().Format("2006-01-02 15:04:05"), size)
	if b.IsSafetyCopy() {
		return a.tr("Safety backup") + " · " + details
	}
	if b.IsImported() {
		return a.tr("Imported copy") + " · " + details
	}
	return details
}

func (a *workspace) backupControls(c *ui.Context) {
	s, t := &a.settings, c.Theme()
	dir := filepath.Join(a.library.store.Dir, "backups")
	current := s.selectedBackup()
	locked := a.storageLocked()
	ui.Row(c).Gap(8).Wrap().Children(func() {
		if ui.Button(c, a.tr("Create backup")).Disabled(locked || s.confirm).Clicked() {
			a.startBackup()
		}
		if ui.Button(c, a.tr("Import backup…")).Disabled(locked || s.confirm).Tooltip(a.tr("Validate a JSON file and save a local copy without restoring.")).Clicked() {
			a.chooseBackupFile()
		}
		if ui.Button(c, a.tr("Refresh backups")).Disabled(locked).Clicked() {
			s.resetRestore()
			a.refreshBackups()
		}
		if len(s.backups) > 0 {
			if ui.Button(c, a.tr("Browse backups")).Disabled(locked).Clicked() {
				s.openBackupPicker()
			}
			if ui.PrimaryButton(c, a.tr("Preview restore")).Disabled(locked || s.confirm || !current.CanPreview() || a.settingsChanged()).Clicked() {
				a.reviewBackup()
			}
		}
	})
	if s.loadingBackups {
		ui.Text(c, a.tr("Loading backups…")).FontSize(11).TextColor(t.TextMuted)
		return
	}
	if s.backupListError {
		ui.Text(c, a.tr("Could not list backup files. Refresh to try again.")).FontSize(11).TextColor(t.Warning)
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			switch {
			case current.Name != "":
				ui.Text(c, current.Name).SingleLine().FontSize(12).Bold().Tooltip(current.Name)
				ui.Text(c, a.backupDetails(current)).FontSize(11).TextColor(t.TextMuted).SingleLine().Tooltip(a.backupDetails(current))
			case len(s.backups) == 0:
				ui.Text(c, a.tr("No backups yet")).FontSize(12).TextColor(t.TextMuted)
			default:
				ui.Text(c, a.tr("No file meets the backup size limits")).FontSize(12).TextColor(t.Warning)
			}
		})
		if ui.Button(c, a.tr("Open backup folder")).Tooltip(dir).Clicked() {
			if err := mygo.Shell.OpenPath(dir); err != nil {
				s.notice = "Could not open backup folder"
			}
		}
	})
}

func (a *workspace) backupPickerDialog(c *ui.Context) {
	s, t := &a.settings, c.Theme()
	p := &s.picker
	ui.Modal(c.Key("backup-picker"), &p.open, func() {
		ui.Column(c).Width(488).MaxWidthPercent(95).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Browse backups")).FontSize(18).Bold().Grow(1)
				ui.Textf(c, a.tr("%d of %d files"), len(p.matches), len(s.backups)).FontSize(12).TextColor(t.TextMuted)
			})
			label := a.tr("Search by filename or modified date")
			if ui.SearchField(c.Key("backup-search"), &p.query).Label(label).Placeholder(label).AutoFocus().MaxLength(255).Changed() {
				s.filterBackups()
			}
			ui.Column(c).Gap(6).Height(254).Children(func() {
				if len(p.matches) == 0 {
					ui.Text(c, a.tr("No matching backups")).FontSize(12).TextColor(t.TextMuted)
				}
				start := p.page * backupPageSize
				for _, item := range p.matches[start:min(start+backupPageSize, len(p.matches))] {
					ui.Row(c.Key(item.Name)).Padding(7, 10).Gap(8).AlignItems(ui.Center).Radius(7).Background(t.Background).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
							ui.Text(c, item.Name).FontSize(12).Bold().SingleLine().Tooltip(item.Name)
							ui.Text(c, a.backupDetails(item)).FontSize(11).TextColor(t.TextMuted)
						})
						label := "Select file"
						if item.Name == s.selected {
							label = "Selected"
						}
						if ui.Button(c, a.tr(label)).Disabled(!item.CanPreview()).Clicked() {
							s.resetRestore()
							s.selected = item.Name
							p.open = false
						}
					})
				}
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, a.tr("Newer")).Disabled(p.page == 0).Clicked() {
					p.page--
				}
				ui.Textf(c, "%d / %d", p.page+1, max(1, (len(p.matches)+backupPageSize-1)/backupPageSize)).FontSize(12)
				if ui.Button(c, a.tr("Older")).Disabled((p.page+1)*backupPageSize >= len(p.matches)).Clicked() {
					p.page++
				}
				ui.Spacer(c)
				if ui.Button(c, a.tr("Close")).Clicked() {
					p.open = false
				}
			})
		})
	})
	if !p.open {
		s.picker = backupPicker{}
	}
}
