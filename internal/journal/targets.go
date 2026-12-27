package journal

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/mattn/go-sqlite3"
	"netscope/internal/probe"
)

const MaxTargets = 32

type TargetPreset struct {
	ID               int64
	Name, Origin     string
	Family, Deadline int
}

// Only an origin is persisted; URL paths, credentials, query strings and
// fragments never enter a preset. Canonicalize explicit default ports too.
func NormalizeOrigin(raw string) (string, error) {
	u, e := url.Parse(strings.TrimSpace(raw))
	if len(raw) > 512 || e != nil || u == nil || u.User != nil || u.Opaque != "" || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") || (u.Path != "" && u.Path != "/") || strings.Contains(u.Host, "%") || strings.HasSuffix(u.Host, ":") {
		return "", errors.New("enter an HTTP(S) origin without path, query or credentials")
	}
	host, e := probe.Host(strings.ToLower(u.Hostname()))
	if e != nil {
		return "", errors.New("invalid preset host")
	}
	port := u.Port()
	if port != "" {
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return "", errors.New("invalid preset port")
		}
		port = strconv.Itoa(n)
	}
	if u.Scheme == "http" && port == "80" || u.Scheme == "https" && port == "443" {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return u.Scheme + "://" + host, nil
}
func validatePreset(p TargetPreset) error {
	if p.ID < 1 || p.ID > 1<<60 || p.Name != strings.TrimSpace(p.Name) || len(p.Name) < 1 || len(p.Name) > 80 || strings.IndexFunc(p.Name, unicode.IsControl) >= 0 || p.Family < 0 || p.Family > 2 || p.Deadline < 0 || p.Deadline > 2 {
		return errors.New("invalid target preset")
	}
	origin, e := NormalizeOrigin(p.Origin)
	if e != nil || origin != p.Origin {
		return errors.New("invalid canonical preset origin")
	}
	return nil
}

func readPresets(ctx context.Context, q dbQuery) ([]TargetPreset, error) {
	rows, e := q.QueryContext(ctx, "SELECT id,name,origin,family,deadline FROM target_presets ORDER BY id DESC LIMIT ?", MaxTargets+1)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []TargetPreset
	for rows.Next() {
		var p TargetPreset
		if e = rows.Scan(&p.ID, &p.Name, &p.Origin, &p.Family, &p.Deadline); e != nil {
			return nil, e
		}
		if e = validatePreset(p); e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	if len(out) > MaxTargets {
		return nil, errors.New("too many target presets")
	}
	return out, rows.Err()
}
func (s *Store) Presets(ctx context.Context) ([]TargetPreset, error) { return readPresets(ctx, s.db) }

var ErrPresetExists = errors.New("a preset with this origin, family and deadline already exists")

func presetError(err error) error {
	var dbError sqlite3.Error
	if errors.As(err, &dbError) && dbError.ExtendedCode == sqlite3.ErrConstraintUnique {
		return ErrPresetExists
	}
	return err
}

func canonicalPreset(p TargetPreset) (TargetPreset, error) {
	p.Name = strings.TrimSpace(p.Name)
	var e error
	p.Origin, e = NormalizeOrigin(p.Origin)
	if e != nil {
		return TargetPreset{}, e
	}
	return p, validatePreset(p)
}

func (s *Store) AddPreset(ctx context.Context, p TargetPreset) (int64, error) {
	p.ID = 1
	p, e := canonicalPreset(p)
	if e != nil {
		return 0, e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return 0, e
	}
	defer tx.Rollback()
	var n int
	if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM target_presets").Scan(&n); e != nil {
		return 0, e
	}
	if n >= MaxTargets {
		return 0, errors.New("target preset limit reached")
	}
	result, e := tx.ExecContext(ctx, "INSERT INTO target_presets(name,origin,family,deadline) VALUES(?,?,?,?)", p.Name, p.Origin, p.Family, p.Deadline)
	if e != nil {
		return 0, presetError(e)
	}
	id, e := result.LastInsertId()
	if e != nil {
		return 0, e
	}
	return id, tx.Commit()
}
