package journal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

const MaxRecords = 10000
const MaxTasks = 16
const PageSize = 50

type Record struct {
	ID                            int64
	At                            time.Time
	Kind, Target, Route, State    string
	TaskID                        int64
	LatencyMS                     *float64
	HTTPStatus, Attempts, Success int
	Note, Anomaly                 string
}
type Task struct {
	ID                  int64
	Name, Kind, Target  string
	IntervalSec, SlowMS int
}
type Filter struct {
	Search, Kind, State string
	TaskID              int64
	BeforeID, ThroughID int64
	Since               time.Time
	AnomaliesOnly       bool
	Limit               int
}

// dbQuery is shared by pooled reads and consistent transaction snapshots.
type dbQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type Store struct {
	db  *sql.DB
	Dir string
}

func OpenDefault() (*Store, error) {
	dir, e := DataDir()
	if e != nil {
		return nil, e
	}
	return Open(dir)
}
func Open(dir string) (*Store, error) {
	return OpenContext(context.Background(), dir)
}

func OpenContext(parent context.Context, dir string) (*Store, error) {
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if e := privateDir(dir); e != nil {
		return nil, e
	}
	path := filepath.Join(dir, "history.sqlite3")
	if e := privateFile(path); e != nil {
		return nil, e
	}

	// Use one connection and rollback journal; no background database writer.
	db, e := sql.Open("sqlite3", sqliteURI(path, "rwc")+"&_busy_timeout=750&_foreign_keys=on&_secure_delete=on")
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	s := &Store{db: db, Dir: dir}
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	if _, e = db.ExecContext(ctx, "PRAGMA busy_timeout=750; PRAGMA foreign_keys=ON; PRAGMA secure_delete=ON;"); e != nil {
		db.Close()
		return nil, e
	}
	if e = s.migrate(ctx); e != nil {
		db.Close()
		return nil, e
	}
	if e = s.Prune(ctx, time.Now()); e != nil {
		db.Close()
		return nil, e
	}
	return s, nil
}
func (s *Store) Close() error { return s.db.Close() }
func (s *Store) migrate(ctx context.Context) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var version int
	if e = tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); e != nil {
		return e
	}
	if version > 4 {
		return fmt.Errorf("database schema %d is newer than supported", version)
	}
	if version == 0 {
		_, e = tx.ExecContext(ctx, `
CREATE TABLE settings(key TEXT PRIMARY KEY,value INTEGER NOT NULL);
INSERT INTO settings VALUES('retention_days',30);
CREATE TABLE tasks(id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT NOT NULL,kind TEXT NOT NULL,target TEXT NOT NULL,interval_sec INTEGER NOT NULL CHECK(interval_sec BETWEEN 30 AND 3600),slow_ms INTEGER NOT NULL CHECK(slow_ms BETWEEN 100 AND 10000));
CREATE TABLE records(id INTEGER PRIMARY KEY AUTOINCREMENT,at_ms INTEGER NOT NULL,kind TEXT NOT NULL,target TEXT NOT NULL,route TEXT NOT NULL,state TEXT NOT NULL,task_id INTEGER NOT NULL DEFAULT 0,latency_ms REAL,http_status INTEGER NOT NULL,attempts INTEGER NOT NULL,success INTEGER NOT NULL,note TEXT NOT NULL,anomaly TEXT NOT NULL);
CREATE INDEX records_task_id ON records(task_id,id DESC);
CREATE INDEX records_at ON records(at_ms);
CREATE INDEX records_kind_id ON records(kind,id DESC);
PRAGMA user_version=1;
`)
		if e != nil {
			return e
		}
	}
	if version < 2 {
		if _, e = tx.ExecContext(ctx, `CREATE TABLE target_presets(id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT NOT NULL,origin TEXT NOT NULL,family INTEGER NOT NULL CHECK(family BETWEEN 0 AND 2),deadline INTEGER NOT NULL CHECK(deadline BETWEEN 0 AND 2),UNIQUE(origin,family,deadline)); PRAGMA user_version=2;`); e != nil {
			return e
		}
	}

	if version < 3 {
		if _, e = tx.ExecContext(ctx, `CREATE TABLE sessions(id TEXT PRIMARY KEY,at_ms INTEGER NOT NULL,evidence TEXT NOT NULL); CREATE INDEX sessions_at ON sessions(at_ms DESC,id DESC); PRAGMA user_version=3;`); e != nil {
			return e
		}
	}

	// v4 gates the expanded session evidence vocabulary; table layout is unchanged.
	if version < 4 {
		if _, e = tx.ExecContext(ctx, "PRAGMA user_version=4"); e != nil {
			return e
		}
	}
	return tx.Commit()
}
func (s *Store) Retention(ctx context.Context) (int, error) {
	return retentionDays(ctx, s.db)
}
func retentionDays(ctx context.Context, q dbQuery) (int, error) {
	var n int
	e := q.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='retention_days'").Scan(&n)
	if e == nil && !validRetention(n) {
		e = errors.New("invalid stored retention; no records deleted")
	}
	return n, e
}
func validRetention(n int) bool { return n == 7 || n == 30 || n == 90 }

// PruneResult identifies the views affected by a committed cleanup. The session
// IDs allow readers to stay in a still-valid report when another one expires.
type PruneResult struct {
	Records    int64
	SessionIDs []string
}

func prune(ctx context.Context, tx *sql.Tx, now time.Time) (PruneResult, error) {
	days, err := retentionDays(ctx, tx)
	if err != nil {
		return PruneResult{}, err
	}
	cutoff := now.AddDate(0, 0, -days).UnixMilli()
	expired, err := tx.ExecContext(ctx, "DELETE FROM records WHERE at_ms < ?", cutoff)
	if err != nil {
		return PruneResult{}, err
	}
	overflow, err := tx.ExecContext(ctx, "DELETE FROM records WHERE id < (SELECT id FROM records ORDER BY id DESC LIMIT 1 OFFSET ?)", MaxRecords-1)
	if err != nil {
		return PruneResult{}, err
	}
	n, err := expired.RowsAffected()
	if err != nil {
		return PruneResult{}, err
	}
	m, err := overflow.RowsAffected()
	if err != nil {
		return PruneResult{}, err
	}
	ids, err := pruneSessions(ctx, tx, cutoff)
	return PruneResult{Records: n + m, SessionIDs: ids}, err
}
func (s *Store) Prune(ctx context.Context, now time.Time) error {
	_, err := s.PruneWithResult(ctx, now)
	return err
}
func (s *Store) PruneWithResult(ctx context.Context, now time.Time) (PruneResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PruneResult{}, err
	}
	defer tx.Rollback()
	return pruneAndCommit(ctx, tx, now)
}

func pruneAndCommit(ctx context.Context, tx *sql.Tx, now time.Time) (PruneResult, error) {
	v, err := prune(ctx, tx, now)
	if err != nil {
		return PruneResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return PruneResult{}, err
	}
	return v, nil
}
func (s *Store) AddTask(ctx context.Context, t Task) (int64, error) {
	check := t
	check.ID = 1
	if e := validateTask(check); e != nil {
		return 0, e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return 0, e
	}
	defer tx.Rollback()
	var n int
	if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM tasks").Scan(&n); e != nil {
		return 0, e
	}
	if n >= MaxTasks {
		return 0, errors.New("monitor limit reached")
	}
	result, e := tx.ExecContext(ctx, "INSERT INTO tasks(name,kind,target,interval_sec,slow_ms) VALUES(?,?,?,?,?)", t.Name, t.Kind, t.Target, t.IntervalSec, t.SlowMS)
	if e != nil {
		return 0, e
	}
	id, e := result.LastInsertId()
	if e != nil {
		return 0, e
	}
	return id, tx.Commit()
}
func (s *Store) Tasks(ctx context.Context) ([]Task, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT id,name,kind,target,interval_sec,slow_ms FROM tasks ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		var t Task
		if e = rows.Scan(&t.ID, &t.Name, &t.Kind, &t.Target, &t.IntervalSec, &t.SlowMS); e != nil {
			return nil, e
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func (s *Store) DeleteTask(ctx context.Context, id int64) error {
	_, e := s.db.ExecContext(ctx, "DELETE FROM tasks WHERE id=?", id)
	return e
}
func (s *Store) Clear(ctx context.Context) error {
	_, e := s.db.ExecContext(ctx, "DELETE FROM records")
	return e
}
func (s *Store) Count(ctx context.Context) (int, error) {
	var n int
	e := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM records").Scan(&n)
	return n, e
}
func validateRecord(r Record) error {
	if r.Kind == "" || len(r.Kind) > 48 || len(r.Target) > 4096 || len(r.Route) > 1024 || len(r.Note) > 4096 || len(r.Anomaly) > 256 {
		return errors.New("invalid record fields")
	}
	switch r.State {
	case "OK", "Failed", "Partial", "Canceled", "Unavailable":
	default:
		return errors.New("invalid record state")
	}
	if r.LatencyMS != nil && (math.IsNaN(*r.LatencyMS) || math.IsInf(*r.LatencyMS, 0) || *r.LatencyMS < 0) {
		return errors.New("invalid latency")
	}
	if r.Attempts < 0 || r.Success < 0 || r.Success > r.Attempts || r.TaskID < 0 || r.HTTPStatus != 0 && (r.HTTPStatus < 100 || r.HTTPStatus > 599) {
		return errors.New("invalid record counts")
	}
	return nil
}
func (s *Store) Insert(ctx context.Context, records []Record) ([]Record, error) {
	batch, err := s.InsertWithResult(ctx, records)
	return batch.Records, err
}

type InsertResult struct {
	Records []Record
	Removed PruneResult
}

func (s *Store) InsertWithResult(ctx context.Context, records []Record) (InsertResult, error) {
	if len(records) == 0 {
		return InsertResult{}, nil
	}
	if len(records) > 128 {
		return InsertResult{}, errors.New("record batch too large")
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return InsertResult{}, e
	}
	defer tx.Rollback()
	out := append([]Record(nil), records...)
	for i := range out {
		r := &out[i]
		if e = validateRecord(*r); e != nil {
			return InsertResult{}, e
		}
		if r.At.IsZero() {
			r.At = time.Now()
		}
		if r.TaskID > 0 {
			var slow int
			e = tx.QueryRowContext(ctx, "SELECT slow_ms FROM tasks WHERE id=?", r.TaskID).Scan(&slow)
			if e != nil {
				return InsertResult{}, e
			}
			if e = anomaly(ctx, tx, r, slow); e != nil {
				return InsertResult{}, e
			}
		}
		result, e := tx.ExecContext(ctx, "INSERT INTO records(at_ms,kind,target,route,state,task_id,latency_ms,http_status,attempts,success,note,anomaly) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)", r.At.UnixMilli(), r.Kind, r.Target, r.Route, r.State, r.TaskID, r.LatencyMS, r.HTTPStatus, r.Attempts, r.Success, r.Note, r.Anomaly)
		if e != nil {
			return InsertResult{}, e
		}
		r.ID, e = result.LastInsertId()
		if e != nil {
			return InsertResult{}, e
		}
	}
	removed, e := pruneAndCommit(ctx, tx, time.Now())
	if e != nil {
		return InsertResult{}, e
	}
	return InsertResult{Records: out, Removed: removed}, nil
}

// Anomaly transitions are deterministic and persisted atomically with the sample.
// A canceled/unavailable observation does not enter the availability denominator or a streak.
func anomaly(ctx context.Context, tx *sql.Tx, r *Record, slow int) error {
	rows, e := tx.QueryContext(ctx, "SELECT state FROM records WHERE task_id=? AND state IN ('OK','Failed') ORDER BY id DESC LIMIT 3", r.TaskID)
	if e != nil {
		return e
	}
	var prior []string
	for rows.Next() {
		var v string
		if e = rows.Scan(&v); e != nil {
			rows.Close()
			return e
		}
		prior = append(prior, v)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	if r.State == "Failed" && len(prior) >= 2 && prior[0] == "Failed" && prior[1] == "Failed" && (len(prior) < 3 || prior[2] != "Failed") {
		r.Anomaly = "3 consecutive failures"
	}
	if r.State == "OK" && len(prior) > 0 && prior[0] == "Failed" {
		r.Anomaly = "Recovered"
	}
	if r.State == "OK" && r.LatencyMS != nil && *r.LatencyMS >= float64(slow) {
		if r.Anomaly != "" {
			r.Anomaly += "; "
		}
		r.Anomaly += "Slow response"
	}
	return nil
}

const columns = "id,at_ms,kind,target,route,state,task_id,latency_ms,http_status,attempts,success,note,anomaly"

// One scanner belongs to a single cursor. Only the scratch SQL values are
// reused. Any non-null duration must outlive this scan independently.
type recordScanner struct {
	at      int64
	latency sql.NullFloat64
}

func (d *recordScanner) scan(rows *sql.Rows, r *Record) error {
	if err := rows.Scan(&r.ID, &d.at, &r.Kind, &r.Target, &r.Route, &r.State, &r.TaskID, &d.latency, &r.HTTPStatus, &r.Attempts, &r.Success, &r.Note, &r.Anomaly); err != nil {
		return err
	}
	r.At = time.UnixMilli(d.at)
	r.LatencyMS = nil
	if d.latency.Valid {
		ms := d.latency.Float64
		r.LatencyMS = &ms
	}
	return nil
}

func (s *Store) Query(ctx context.Context, f Filter) ([]Record, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = PageSize
	}
	return readRecords(ctx, s.db, f, min(limit, LatestLimit))
}
func (s *Store) Series(ctx context.Context, id int64, limit int) ([]Record, error) {
	r, e := s.Query(ctx, Filter{TaskID: id, Limit: limit})
	if e != nil {
		return nil, e
	}
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return r, nil
}
func MS(d time.Duration) *float64 { v := float64(d) / float64(time.Millisecond); return &v }
func State(v string) string {
	switch strings.ToLower(v) {
	case "ok", "complete":
		return "OK"
	case "canceled":
		return "Canceled"
	case "unavailable", "skipped":
		return "Unavailable"
	case "limited", "partial":
		return "Partial"
	case "timeout":
		return "Failed"
	default:
		return "Failed"
	}
}

// LatestTasks returns the most recent observation for each existing monitor.
func (s *Store) LatestTasks(ctx context.Context) (map[int64]Record, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT "+columns+" FROM records WHERE id IN (SELECT (SELECT id FROM records WHERE task_id=tasks.id ORDER BY id DESC LIMIT 1) FROM tasks)")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[int64]Record{}
	var d recordScanner
	var r Record
	for rows.Next() {
		if err := d.scan(rows, &r); err != nil {
			return nil, err
		}
		out[r.TaskID] = r
	}
	return out, rows.Err()
}
