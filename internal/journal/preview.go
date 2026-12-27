package journal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"
)

var ErrBackupChanged = errors.New("backup or restore impact changed, review it again")

type DataCounts struct {
	Records, Tasks, Presets, Sessions int
}

// BackupPreview deliberately contains no record text, origins or session evidence.
// The unexported digest binds the confirmation to the validated file contents.
type BackupPreview struct {
	Name                       string
	Schema                     int
	Created                    time.Time
	Retention                  int
	SaveHistory                bool
	Current, Restored, Expired DataCounts
	digest                     [sha256.Size]byte
}

func (s *Store) PreviewBackup(ctx context.Context, name string) (BackupPreview, error) {
	b, err := s.readBackup(ctx, name)
	if err != nil {
		return BackupPreview{}, err
	}
	return b.preview(ctx, s.db, name, time.Now())
}

func (s *Store) RestorePreview(ctx context.Context, preview BackupPreview) (string, error) {
	return s.restore(ctx, preview.Name, &preview)
}

type rowQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (b verifiedBackup) preview(ctx context.Context, q rowQuery, name string, now time.Time) (BackupPreview, error) {
	p := BackupPreview{
		Name: name, Schema: b.Schema, Created: b.Created.UTC(), Retention: b.Retention,
		SaveHistory: b.Preferences.SaveHistory, digest: b.digest,
		Restored: DataCounts{Records: len(b.Records), Tasks: len(b.Tasks), Presets: len(b.Presets), Sessions: len(b.Sessions)},
	}
	cutoff := now.AddDate(0, 0, -b.Retention).UnixMilli()
	var expiredLocalSessions int
	err := q.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM records),
		(SELECT count(*) FROM tasks), (SELECT count(*) FROM target_presets),
		(SELECT count(*) FROM sessions), (SELECT count(*) FROM sessions WHERE at_ms < ?)`, cutoff).
		Scan(&p.Current.Records, &p.Current.Tasks, &p.Current.Presets, &p.Current.Sessions, &expiredLocalSessions)
	if err != nil {
		return BackupPreview{}, err
	}
	for _, r := range b.Records {
		if r.At.UnixMilli() < cutoff {
			p.Expired.Records++
		}
	}
	if b.Schema < 2 {
		p.Restored.Presets = p.Current.Presets
	}
	if b.Schema < 3 {
		p.Restored.Sessions = p.Current.Sessions
		p.Expired.Sessions = expiredLocalSessions
	} else {
		for _, v := range b.Sessions {
			if v.Started.UnixMilli() < cutoff {
				p.Expired.Sessions++
			}
		}
	}
	p.Restored.Records -= p.Expired.Records
	p.Restored.Sessions -= p.Expired.Sessions
	return p, nil
}
