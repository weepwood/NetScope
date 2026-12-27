package journal

import (
	"context"
	"database/sql"
)

const LatestLimit = 1000

// HTTPRange selects observed status codes, independently of transport state.
// The zero value keeps all observations, including those without HTTP.
type HTTPRange struct {
	First, Last int
}

// HistoryPage keeps the visible rows, totals and export boundary from one
// read transaction. ThroughID prevents later inserts from shifting a selection.
type HistoryPage struct {
	ClearReview
	lastID                                     int64
	Filter                                     Filter
	Records                                    []Record
	HasNext                                    bool
	Matched                                    int
	OK, Failed, Partial, Canceled, Unavailable int
}

func (f Filter) where() (string, []any) {
	q := " WHERE 1=1"
	var args []any
	if f.Search != "" {
		q += " AND (instr(lower(target),lower(?))>0 OR instr(lower(route),lower(?))>0 OR instr(lower(note),lower(?))>0 OR instr(lower(anomaly),lower(?))>0)"
		args = append(args, f.Search, f.Search, f.Search, f.Search)
	}
	if f.Kind != "" {
		q += " AND kind=?"
		args = append(args, f.Kind)
	}
	if f.State != "" {
		q += " AND state=?"
		args = append(args, f.State)
	}
	if f.HTTP != (HTTPRange{}) {
		if f.HTTP.First < 100 || f.HTTP.Last > 599 || f.HTTP.First > f.HTTP.Last {
			return " WHERE 0", nil
		}
		q += " AND http_status BETWEEN ? AND ?"
		args = append(args, f.HTTP.First, f.HTTP.Last)
	}
	if f.TaskID > 0 {
		q += " AND task_id=?"
		args = append(args, f.TaskID)
	}
	if !f.Since.IsZero() {
		q += " AND at_ms>=?"
		args = append(args, f.Since.UnixMilli())
	}
	if !f.Until.IsZero() {
		q += " AND at_ms<?"
		args = append(args, f.Until.UnixMilli())
	}
	if f.AnomaliesOnly {
		q += " AND anomaly<>''"
	}
	if f.ThroughID > 0 {
		q += " AND id<=?"
		args = append(args, f.ThroughID)
	}
	if f.BeforeID > 0 {
		q += " AND id<?"
		args = append(args, f.BeforeID)
	}
	return q, args
}

func selectRecords(ctx context.Context, db dbQuery, f Filter, limit int) (*sql.Rows, error) {
	where, args := f.where()
	return db.QueryContext(ctx, "SELECT "+columns+" FROM records"+where+" ORDER BY id DESC LIMIT ?", append(args, limit)...)
}

func readRecords(ctx context.Context, db dbQuery, f Filter, limit int) ([]Record, error) {
	rows, err := selectRecords(ctx, db, f, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Record
	var d recordScanner
	var r Record
	for rows.Next() {
		if err := d.scan(rows, &r); err != nil {
			return nil, err
		}
		if out == nil {
			out = make([]Record, 0, min(limit, PageSize+1))
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) History(ctx context.Context, filter Filter) (HistoryPage, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return HistoryPage{}, err
	}
	defer tx.Rollback()
	p := HistoryPage{Filter: filter}
	// The summary describes all matches, independent of the page cursor.
	filter.BeforeID = 0
	where, args := filter.where()
	err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM records), coalesce((SELECT max(id) FROM records),0),
		coalesce(max(id),0), count(*),
		count(*) FILTER (WHERE state='OK'),
		count(*) FILTER (WHERE state='Failed'),
		count(*) FILTER (WHERE state='Partial'),
		count(*) FILTER (WHERE state='Canceled'),
		count(*) FILTER (WHERE state='Unavailable'), `+revisionColumns+`
		FROM records`+where, args...).Scan(&p.Total, &p.lastID, &p.Filter.ThroughID, &p.Matched,
		&p.OK, &p.Failed, &p.Partial, &p.Canceled, &p.Unavailable, &p.revision.local, &p.revision.external)
	if err != nil {
		return HistoryPage{}, err
	}
	p.Filter.Limit = PageSize
	if p.Matched > 0 {
		p.Records, err = readRecords(ctx, tx, p.Filter, PageSize+1)
		if err != nil {
			return HistoryPage{}, err
		}
		if len(p.Records) > PageSize {
			p.HasNext = true
			p.Records = p.Records[:PageSize]
		}
	}
	return p, tx.Commit()
}

type ExportScope int

const (
	ExportLatest ExportScope = iota
	ExportPage
	ExportAll
)

// ExportSelection ties a range to the read that produced the preview.
// lastID includes rows outside the active filters.
type ExportSelection struct {
	Filter
	SummaryOnly bool
	lastID      int64
	revision    dataRevision
}

// ExportFilter returns the exact range and expected number of rows. The
// default remains the latest 1000 matches. A larger export requires opt-in.
func (p HistoryPage) ExportFilter(scope ExportScope) ExportSelection {
	f := p.Filter
	switch scope {
	case ExportLatest:
		f.BeforeID = 0
		f.Limit = min(p.Matched, LatestLimit)
	case ExportPage:
		f.Limit = len(p.Records)
	case ExportAll:
		f.BeforeID = 0
		f.Limit = p.Matched
	default:
		return ExportSelection{}
	}
	return ExportSelection{Filter: f, lastID: p.lastID, revision: p.revision}
}

func (s ExportSelection) check(ctx context.Context, tx *sql.Tx) error {
	var current dataRevision
	var appended int64
	err := tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM records WHERE id>?), "+revisionColumns, s.lastID).
		Scan(&appended, &current.local, &current.external)
	if err != nil {
		return err
	}
	// Pure local appends cannot affect a range anchored to ThroughID. Any
	// other write could replace a reviewed row or backfill its position.
	if current.external != s.revision.external || current.local-s.revision.local != appended {
		return ErrHistoryChanged
	}
	return nil
}
