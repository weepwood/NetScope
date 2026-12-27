package journal

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/mattn/go-sqlite3"
)

// Only lock contention indicates that another process may own this profile.
// A missing directory, permission failure or invalid lock file needs feedback.
var ErrInstanceBusy = errors.New("NetScope data directory is locked or unavailable; close the other instance")

func instanceError(err error) error {
	var e sqlite3.Error
	if errors.As(err, &e) && (e.Code == sqlite3.ErrBusy || e.Code == sqlite3.ErrLocked) {
		return ErrInstanceBusy
	}
	return err
}

// A separate SQLite lock database holds an exclusive transaction for this process.
// SQLite releases the lock on process exit, including abnormal exit. Never remove it
// while another instance might hold the inode. It contains no history.
type Instance struct {
	db   *sql.DB
	conn *sql.Conn
}

func DataDir() (string, error) {
	base, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(base, "NetScope"), nil
}
func privateDir(dir string) error {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	info, e := os.Lstat(dir)
	if e != nil {
		return e
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("data directory is not a real directory")
	}
	return os.Chmod(dir, 0700)
}
func privateFile(path string) error {
	if info, e := os.Lstat(path); e == nil && !info.Mode().IsRegular() {
		return errors.New("file is not a regular file")
	} else if e != nil && !os.IsNotExist(e) {
		return e
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Chmod(path, 0600)
}
func AcquireInstance(dir string) (*Instance, error) {
	if e := privateDir(dir); e != nil {
		return nil, e
	}
	path := filepath.Join(dir, "instance.sqlite3")
	if e := privateFile(path); e != nil {
		return nil, e
	}
	db, e := sql.Open("sqlite3", sqliteURI(path, "rwc")+"&_busy_timeout=100")
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, e := db.Conn(ctx)
	if e != nil {
		db.Close()
		return nil, instanceError(e)
	}
	if _, e = conn.ExecContext(ctx, "BEGIN EXCLUSIVE"); e != nil {
		conn.Close()
		db.Close()
		return nil, instanceError(e)
	}
	return &Instance{db, conn}, nil
}
func (i *Instance) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, e := i.conn.ExecContext(ctx, "ROLLBACK")
	i.conn.Close()
	closeErr := i.db.Close()
	if e != nil {
		return e
	}
	return closeErr
}
