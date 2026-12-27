package journal

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

const safetyBackupPrefix = "netscope-safety-"
const importBackupPrefix = "netscope-import-"

type BackupInfo struct {
	Name     string
	Modified time.Time
	Bytes    int64
}

func (b BackupInfo) IsSafetyCopy() bool {
	return strings.HasPrefix(b.Name, safetyBackupPrefix)
}

func (b BackupInfo) IsImported() bool {
	return strings.HasPrefix(b.Name, importBackupPrefix)
}

func (b BackupInfo) CanPreview() bool {
	return b.Bytes > 0 && b.Bytes <= maxBackupBytes
}

func isBackupName(name string) bool {
	return strings.HasPrefix(name, "netscope-") && strings.HasSuffix(name, ".json") &&
		filepath.IsLocal(name) && filepath.Base(name) == name && strings.IndexFunc(name, unicode.IsControl) == -1
}

// ListBackups inspects local file metadata only. Names, sizes and modification
// times never replace content validation at preview and restore time.
func (s *Store) ListBackups(ctx context.Context) ([]BackupInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir := filepath.Join(s.Dir, "backups")
	if err := privateDir(dir); err != nil {
		return nil, err
	}
	d, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	var list []BackupInfo
	for {
		entries, err := d.ReadDir(64)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		for _, entry := range entries {
			if e := ctx.Err(); e != nil {
				return nil, e
			}
			if !entry.Type().IsRegular() || !isBackupName(entry.Name()) {
				continue
			}
			info, e := entry.Info()
			if os.IsNotExist(e) {
				continue // disappeared between the directory read and stat
			}
			if e != nil {
				return nil, e
			}
			if info.Mode().IsRegular() {
				list = append(list, BackupInfo{Name: entry.Name(), Modified: info.ModTime(), Bytes: info.Size()})
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
	}
	slices.SortFunc(list, func(a, b BackupInfo) int {
		if order := b.Modified.Compare(a.Modified); order != 0 {
			return order
		}
		return strings.Compare(b.Name, a.Name)
	})
	return list, ctx.Err()
}

func (s *Store) Backups() ([]string, error) {
	list, err := s.ListBackups(context.Background())
	if err != nil {
		return nil, err
	}
	names := make([]string, len(list))
	for i, b := range list {
		names[i] = b.Name
	}
	return names, nil
}
