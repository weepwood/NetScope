package journal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"netscope/internal/session"
)

const maxBackupBytes = 128 << 20

type Snapshot struct {
	Schema      int
	Created     time.Time
	Retention   int
	Preferences Preferences
	Tasks       []Task
	Records     []Record
	Presets     []TargetPreset
	Sessions    []session.Session
}

func validateTask(t Task) error {
	if t.ID < 1 || t.ID > 1<<60 || len(t.Name) == 0 || len(t.Name) > 80 || strings.ContainsAny(t.Name, "\r\n\x00") || len(t.Target) == 0 || len(t.Target) > 1024 || strings.ContainsAny(t.Target, "\r\n\x00") || t.Kind != "TCP" && t.Kind != "HTTP" || t.IntervalSec < 30 || t.IntervalSec > 3600 || t.SlowMS < 100 || t.SlowMS > 10000 {
		return errors.New("invalid monitor definition in backup")
	}
	return validateTaskTarget(t)
}
func validateTaskTarget(t Task) error {
	if t.Kind == "TCP" {
		host, port, e := net.SplitHostPort(t.Target)
		if e != nil || host == "" || strings.ContainsAny(host, " /?#@\t") {
			return errors.New("invalid TCP target")
		}
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return errors.New("invalid TCP port")
		}
	} else {
		u, e := url.Parse(t.Target)
		if e != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(t.Target, "#\r\n\x00") || strings.Contains(u.Host, "%") || strings.HasSuffix(u.Host, ":") {
			return errors.New("invalid HTTP monitor target")
		}
		if p := u.Port(); p != "" {
			n, e := strconv.Atoi(p)
			if e != nil || n < 1 || n > 65535 {
				return errors.New("invalid HTTP port")
			}
		}
	}
	return nil
}
func (b Snapshot) validate() error {
	if (b.Schema < 1 || b.Schema > 4) || !validRetention(b.Retention) || len(b.Tasks) > MaxTasks || len(b.Records) > MaxRecords || b.Created.IsZero() {
		return errors.New("unsupported or invalid backup")
	}
	if e := b.Preferences.Validate(); e != nil {
		return e
	}
	tasks := map[int64]bool{}
	records := map[int64]bool{}
	for _, t := range b.Tasks {
		if e := validateTask(t); e != nil {
			return e
		}
		if tasks[t.ID] {
			return errors.New("duplicate task ID")
		}
		tasks[t.ID] = true
	}
	for _, r := range b.Records {
		if r.ID < 1 || r.ID > 1<<60 || r.TaskID > 1<<60 || r.At.IsZero() || records[r.ID] {
			return errors.New("invalid or duplicate record ID")
		}
		if e := validateRecord(r); e != nil {
			return e
		}
		records[r.ID] = true
	}
	if len(b.Presets) > MaxTargets || b.Schema == 1 && len(b.Presets) > 0 {
		return errors.New("invalid preset list")
	}
	ids := map[int64]bool{}
	keys := map[string]bool{}
	for _, p := range b.Presets {
		if e := validatePreset(p); e != nil {
			return e
		}
		key := fmt.Sprintf("%s|%d|%d", p.Origin, p.Family, p.Deadline)
		if ids[p.ID] || keys[key] {
			return errors.New("duplicate target preset")
		}
		ids[p.ID] = true
		keys[key] = true
	}

	if len(b.Sessions) > session.MaxSessions || b.Schema < 3 && len(b.Sessions) > 0 {
		return errors.New("invalid session list")
	}
	sessionIDs := map[string]bool{}
	for _, v := range b.Sessions {
		if b.Schema < 4 && (v.Plan.SkipTCP || v.Plan.NativeRoute || v.Plan.HTTP3 || v.Plan.TCPCount != 0) {
			return errors.New("extended session requires backup schema 4")
		}
		if _, e := encodeSession(v); e != nil {
			return e
		}
		if sessionIDs[v.ID] {
			return errors.New("duplicate session ID")
		}
		sessionIDs[v.ID] = true
	}

	return nil
}
func (s *Store) snapshot(ctx context.Context) (Snapshot, error) {
	// The application owns an instance lock. A read transaction ensures the
	// snapshot is internally consistent even if another database client writes.
	b := Snapshot{Schema: 4, Created: time.Now(), Preferences: DefaultPreferences()}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return b, e
	}
	defer tx.Rollback()
	if e = tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='retention_days'").Scan(&b.Retention); e != nil {
		return b, e
	}
	rows, e := tx.QueryContext(ctx, "SELECT key,value FROM settings WHERE key IN ('language','theme','probe_count','deadline','save_history')")
	if e != nil {
		return b, e
	}
	for rows.Next() {
		var k string
		var v int
		if e = rows.Scan(&k, &v); e != nil {
			rows.Close()
			return b, e
		}
		switch k {
		case "language":
			b.Preferences.Language = v
		case "theme":
			b.Preferences.Theme = v
		case "probe_count":
			b.Preferences.ProbeCount = v
		case "deadline":
			b.Preferences.Deadline = v
		case "save_history":
			if v != 0 && v != 1 {
				rows.Close()
				return b, errors.New("invalid preference")
			}
			b.Preferences.SaveHistory = v == 1
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return b, e
	}
	rows, e = tx.QueryContext(ctx, "SELECT id,name,kind,target,interval_sec,slow_ms FROM tasks ORDER BY id LIMIT ?", MaxTasks+1)
	if e != nil {
		return b, e
	}
	for rows.Next() {
		var t Task
		if e = rows.Scan(&t.ID, &t.Name, &t.Kind, &t.Target, &t.IntervalSec, &t.SlowMS); e != nil {
			rows.Close()
			return b, e
		}
		b.Tasks = append(b.Tasks, t)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return b, e
	}
	rows, e = tx.QueryContext(ctx, "SELECT "+columns+" FROM records ORDER BY id LIMIT ?", MaxRecords+1)
	if e != nil {
		return b, e
	}
	for rows.Next() {
		r, e := scan(rows)
		if e != nil {
			rows.Close()
			return b, e
		}
		b.Records = append(b.Records, r)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return b, e
	}
	b.Presets, e = readPresets(ctx, tx)
	if e != nil {
		return b, e
	}
	b.Sessions, e = readSessions(ctx, tx)
	if e != nil {
		return b, e
	}
	if e = b.validate(); e != nil {
		return b, e
	}
	return b, tx.Commit()
}
func (s *Store) Backup(ctx context.Context) (string, error) {
	b, e := s.snapshot(ctx)
	if e != nil {
		return "", e
	}
	dir := filepath.Join(s.Dir, "backups")
	if e = privateDir(dir); e != nil {
		return "", e
	}
	f, e := os.CreateTemp(dir, "netscope-"+time.Now().Format("20060102-150405")+"-*.tmp")
	if e != nil {
		return "", e
	}
	path := f.Name()
	defer os.Remove(path)
	enc := json.NewEncoder(&backupWriter{ctx: ctx, w: f, left: maxBackupBytes})
	if e = enc.Encode(b); e != nil {
		f.Close()
		return "", e
	}
	info, e := f.Stat()
	if e != nil || info.Size() > maxBackupBytes {
		f.Close()
		return "", errors.New("backup exceeds size limit")
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return "", e
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	final := strings.TrimSuffix(path, ".tmp") + ".json"
	// The random temporary filename makes a collision unlikely; Link prevents overwrite.
	if e = ctx.Err(); e != nil {
		return "", e
	}
	if e = os.Link(path, final); e != nil {
		return "", e
	}
	return final, nil
}
func (s *Store) Backups() ([]string, error) {
	dir := filepath.Join(s.Dir, "backups")
	if e := privateDir(dir); e != nil {
		return nil, e
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return nil, e
	}
	var names []string
	for _, v := range entries {
		if v.Type().IsRegular() && strings.HasPrefix(v.Name(), "netscope-") && strings.HasSuffix(v.Name(), ".json") {
			names = append(names, v.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	if len(names) > 50 {
		names = names[:50]
	}
	return names, nil
}
func (s *Store) loadBackup(name string) (Snapshot, error) {
	b, err := s.readBackup(context.Background(), name)
	return b.Snapshot, err
}

type verifiedBackup struct {
	Snapshot
	digest [sha256.Size]byte
}

func (s *Store) readBackup(ctx context.Context, name string) (verifiedBackup, error) {
	var b verifiedBackup
	if err := ctx.Err(); err != nil {
		return b, err
	}
	if name == "" || filepath.Base(name) != name || !strings.HasPrefix(name, "netscope-") || !strings.HasSuffix(name, ".json") {
		return b, errors.New("invalid backup selection")
	}
	dir := filepath.Join(s.Dir, "backups")
	if e := privateDir(dir); e != nil {
		return b, e
	}
	path := filepath.Join(dir, name)
	i, e := os.Lstat(path)
	if e != nil {
		return b, e
	}
	if !i.Mode().IsRegular() || i.Size() > maxBackupBytes {
		return b, errors.New("invalid backup file")
	}
	f, e := os.Open(path)
	if e != nil {
		return b, e
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil {
		return b, e
	}
	if !os.SameFile(i, opened) || !opened.Mode().IsRegular() || opened.Size() > maxBackupBytes {
		return b, errors.New("backup file changed while opening")
	}
	// Identify exactly the bytes validated below, including trailing whitespace.
	h := sha256.New()
	reader := &io.LimitedReader{R: &contextReader{ctx: ctx, r: f}, N: maxBackupBytes + 1}
	d := json.NewDecoder(io.TeeReader(reader, h))
	d.DisallowUnknownFields()
	if e = decodeSnapshot(d, &b.Snapshot); e != nil {
		return b, e
	}
	if _, e = d.Token(); e != io.EOF {
		if ctx.Err() != nil {
			return b, ctx.Err()
		}
		return b, errors.New("unexpected trailing backup data")
	}
	if reader.N <= 0 || maxBackupBytes+1-reader.N != opened.Size() {
		return b, errors.New("backup size changed while reading")
	}
	if e := b.validate(); e != nil {
		return b, e
	}
	copy(b.digest[:], h.Sum(nil))
	return b, ctx.Err()
}

// Restore replaces known tables transactionally after validating a logical backup.
// A new pre-restore backup is mandatory. No arbitrary SQL or file replacement.
func (s *Store) Restore(ctx context.Context, name string) (string, error) {
	return s.restore(ctx, name, nil)
}

func (s *Store) restore(ctx context.Context, name string, preview *BackupPreview) (string, error) {
	b, e := s.readBackup(ctx, name)
	if e != nil {
		return "", e
	}
	if preview != nil && b.digest != preview.digest {
		return "", ErrBackupChanged
	}
	safety, e := s.Backup(ctx)
	if e != nil {
		return "", fmt.Errorf("pre-restore backup failed: %w", e)
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return safety, e
	}
	defer tx.Rollback()
	now := time.Now()
	if preview != nil {
		fresh, err := b.preview(ctx, tx, name, now)
		if err != nil {
			return safety, err
		}
		if fresh != *preview {
			return safety, ErrBackupChanged
		}
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM records; DELETE FROM tasks;"); e != nil {
		return safety, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE settings SET value=? WHERE key='retention_days'", b.Retention); e != nil {
		return safety, e
	}
	if e = writePrefs(ctx, tx, b.Preferences); e != nil {
		return safety, e
	}
	var maxTaskID int64
	for _, t := range b.Tasks {
		if _, e = tx.ExecContext(ctx, "INSERT INTO tasks(id,name,kind,target,interval_sec,slow_ms) VALUES(?,?,?,?,?,?)", t.ID, t.Name, t.Kind, t.Target, t.IntervalSec, t.SlowMS); e != nil {
			return safety, e
		}
		maxTaskID = max(maxTaskID, t.ID)
	}
	for _, r := range b.Records {
		if _, e = tx.ExecContext(ctx, "INSERT INTO records(id,at_ms,kind,target,route,state,task_id,latency_ms,http_status,attempts,success,note,anomaly) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", r.ID, r.At.UnixMilli(), r.Kind, r.Target, r.Route, r.State, r.TaskID, r.LatencyMS, r.HTTPStatus, r.Attempts, r.Success, r.Note, r.Anomaly); e != nil {
			return safety, e
		}
		maxTaskID = max(maxTaskID, r.TaskID)
	}
	// Preserve a monotonic task sequence, including orphaned observations.
	if _, e = tx.ExecContext(ctx, "INSERT INTO sqlite_sequence(name,seq) SELECT 'tasks',? WHERE NOT EXISTS(SELECT 1 FROM sqlite_sequence WHERE name='tasks')", maxTaskID); e != nil {
		return safety, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE sqlite_sequence SET seq=max(seq,?) WHERE name='tasks'", maxTaskID); e != nil {
		return safety, e
	}
	// A v1 backup predates presets: retain current explicitly saved targets.
	if b.Schema >= 2 {
		if _, e = tx.ExecContext(ctx, "DELETE FROM target_presets"); e != nil {
			return safety, e
		}
		for _, p := range b.Presets {
			if _, e = tx.ExecContext(ctx, "INSERT INTO target_presets(id,name,origin,family,deadline) VALUES(?,?,?,?,?)", p.ID, p.Name, p.Origin, p.Family, p.Deadline); e != nil {
				return safety, e
			}
		}
	}

	// Older backups predate sessions; preserve existing independently saved evidence.
	if b.Schema >= 3 {
		if _, e = tx.ExecContext(ctx, "DELETE FROM sessions"); e != nil {
			return safety, e
		}
		for _, v := range b.Sessions {
			if e = insertSession(ctx, tx, v); e != nil {
				return safety, e
			}
		}
	}
	if e = prune(ctx, tx, now); e != nil {
		return safety, e
	}

	return safety, tx.Commit()
}

type backupWriter struct {
	ctx  context.Context
	w    io.Writer
	left int64
}

func (w *backupWriter) Write(p []byte) (int, error) {
	if e := w.ctx.Err(); e != nil {
		return 0, e
	}
	if int64(len(p)) > w.left {
		return 0, errors.New("backup exceeds size limit")
	}
	n, e := w.w.Write(p)
	w.left -= int64(n)
	return n, e
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r *contextReader) Read(p []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.r.Read(p)
}
func decodeArray[T any](d *json.Decoder, limit int) ([]T, error) {
	t, e := d.Token()
	if e != nil {
		return nil, e
	}
	if t == nil {
		return nil, nil
	}
	if t != json.Delim('[') {
		return nil, errors.New("invalid backup array")
	}
	var out []T
	for d.More() {
		if len(out) >= limit {
			return nil, errors.New("backup array exceeds limit")
		}
		var v T
		if e = d.Decode(&v); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	t, e = d.Token()
	if e != nil || t != json.Delim(']') {
		return nil, errors.New("invalid backup array ending")
	}
	return out, nil
}
func decodeSnapshot(d *json.Decoder, b *Snapshot) error {
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return errors.New("invalid backup object")
	}
	seen := map[string]bool{}
	for d.More() {
		tok, e := d.Token()
		if e != nil {
			return e
		}
		key, ok := tok.(string)
		if !ok || seen[key] {
			return errors.New("duplicate or invalid backup field")
		}
		seen[key] = true
		switch key {
		case "Schema":
			e = d.Decode(&b.Schema)
		case "Created":
			e = d.Decode(&b.Created)
		case "Retention":
			e = d.Decode(&b.Retention)
		case "Preferences":
			var p struct {
				Language, Theme, ProbeCount, Deadline *int
				SaveHistory                           *bool
			}
			e = d.Decode(&p)
			if e == nil {
				if p.Language == nil || p.Theme == nil || p.ProbeCount == nil || p.Deadline == nil || p.SaveHistory == nil {
					return errors.New("missing preference field")
				}
				b.Preferences = Preferences{*p.Language, *p.Theme, *p.ProbeCount, *p.Deadline, *p.SaveHistory}
			}
		case "Tasks":
			b.Tasks, e = decodeArray[Task](d, MaxTasks)
		case "Records":
			b.Records, e = decodeArray[Record](d, MaxRecords)
		case "Presets":
			b.Presets, e = decodeArray[TargetPreset](d, MaxTargets)
		case "Sessions":
			b.Sessions, e = decodeArray[session.Session](d, session.MaxSessions)
		default:
			return errors.New("unknown backup field")
		}
		if e != nil {
			return e
		}
	}
	t, e = d.Token()
	if e != nil || t != json.Delim('}') || b.Schema < 1 || b.Schema > 4 || len(seen) != min(b.Schema, 3)+5 || !seen["Schema"] || !seen["Created"] || !seen["Retention"] || !seen["Preferences"] || !seen["Tasks"] || !seen["Records"] || seen["Presets"] != (b.Schema >= 2) || seen["Sessions"] != (b.Schema >= 3) {
		return errors.New("missing or invalid backup fields")
	}
	return nil
}
