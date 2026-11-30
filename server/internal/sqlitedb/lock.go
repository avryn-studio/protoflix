package sqlitedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

// LockFile is the name of the instance lock inside the data directory.
const LockFile = "protoflix.lock"

// ErrInstanceLocked means another protoflix process (a running server, or a
// migration or restore in progress) already owns the data directory.
var ErrInstanceLocked = errors.New("another protoflix process is using this data directory (stop the server before migrating or restoring)")

// InstanceLock is an exclusive, crash-safe lock on a data directory.
//
// It is a tiny SQLite database held in EXCLUSIVE locking mode: SQLite's own
// file locking is portable (Linux, Windows, macOS) and the operating system
// releases it when the process dies, so a crash never leaves a stale lock.
type InstanceLock struct {
	db   *sql.DB
	conn *sql.Conn
}

// AcquireInstanceLock takes the lock on dataDir or fails immediately with
// ErrInstanceLocked.
func AcquireInstanceLock(ctx context.Context, dataDir string) (*InstanceLock, error) {
	path := filepath.Join(dataDir, LockFile)
	// busy_timeout 0: fail fast instead of waiting for the other process.
	db, err := sql.Open(DriverName, path+"?_busy_timeout=0&_journal_mode=DELETE&_pragma=locking_mode(EXCLUSIVE)")
	if err != nil {
		return nil, fmt.Errorf("instance lock: %w", err)
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		return nil, lockError(err)
	}
	// A write in EXCLUSIVE locking mode takes the exclusive file lock and
	// keeps it until the connection closes.
	_, err = conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS holder (pid INTEGER, since INTEGER);
		DELETE FROM holder;
		INSERT INTO holder VALUES (?, ?)`, osGetpid(), time.Now().UnixMilli())
	if err != nil {
		conn.Close()
		db.Close()
		return nil, lockError(err)
	}
	return &InstanceLock{db: db, conn: conn}, nil
}

func lockError(err error) error {
	if isBusy(err) {
		return ErrInstanceLocked
	}
	return fmt.Errorf("instance lock: %w", err)
}

// Release frees the lock. Safe to call more than once.
func (l *InstanceLock) Release() error {
	if l == nil || l.db == nil {
		return nil
	}
	err := errors.Join(l.conn.Close(), l.db.Close())
	l.db, l.conn = nil, nil
	return err
}
