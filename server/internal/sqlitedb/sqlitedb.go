// Package sqlitedb opens and guards the embedded SQLite database (ADR 0019).
//
// Rules enforced here:
//   - WAL journal, synchronous=NORMAL, foreign keys on, busy timeout, on
//     every connection (set through the DSN, so a pooled connection can
//     never miss them);
//   - exactly one writer connection, whose transactions start with
//     BEGIN IMMEDIATE; readers use a separate pool marked query_only;
//   - the database lives on a local disk (see CheckLocalFS).
//
// Only the coordinator process opens the database (ADR 0020), and an
// InstanceLock prevents two coordinators from sharing a data directory.
package sqlitedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"go.opentelemetry.io/otel/metric"
	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// DriverName is the database/sql driver used for every connection.
const DriverName = "sqlite"

// Options tunes Open. Zero values select safe defaults.
type Options struct {
	// Readers is the size of the read-only pool. Default: max(4, GOMAXPROCS).
	Readers int
	// BusyTimeout is how long a connection waits for a lock. Default: 5s.
	BusyTimeout time.Duration
	// MeterProvider receives the writer metrics. Default: OpenTelemetry global.
	MeterProvider metric.MeterProvider
}

// DB holds the single writer and the reader pool.
type DB struct {
	path    string
	writer  *sql.DB
	reader  *sql.DB
	metrics *dbMetrics
}

// Open opens the database at path, creating it if needed, and checks that
// WAL mode is active. It does not run migrations.
func Open(ctx context.Context, path string, o Options) (*DB, error) {
	if o.Readers <= 0 {
		o.Readers = max(4, runtime.GOMAXPROCS(0))
	}
	if o.BusyTimeout <= 0 {
		o.BusyTimeout = 5 * time.Second
	}

	writer, err := sql.Open(DriverName, DSN(path, false, o.BusyTimeout))
	if err != nil {
		return nil, fmt.Errorf("open writer: %w", err)
	}
	// One writer, kept open forever: SQLite allows a single writer anyway,
	// and serialising in the pool avoids SQLITE_BUSY between our own
	// connections.
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	writer.SetConnMaxLifetime(0)
	writer.SetConnMaxIdleTime(0)

	var mode string
	if err := writer.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		writer.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if !strings.EqualFold(mode, "wal") {
		writer.Close()
		return nil, fmt.Errorf("open %s: journal_mode is %q, WAL is required (is the data directory on a local disk?)", path, mode)
	}

	// The database holds password hashes and private data: the server's only.
	for _, f := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(f, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			writer.Close()
			return nil, fmt.Errorf("open %s: %w", path, err)
		}
	}

	reader, err := sql.Open(DriverName, DSN(path, true, o.BusyTimeout))
	if err != nil {
		writer.Close()
		return nil, fmt.Errorf("open readers: %w", err)
	}
	reader.SetMaxOpenConns(o.Readers)
	reader.SetMaxIdleConns(o.Readers)
	reader.SetConnMaxIdleTime(5 * time.Minute)

	db := &DB{path: path, writer: writer, reader: reader}
	if db.metrics, err = newDBMetrics(o.MeterProvider, writer, reader); err != nil {
		db.Close()
		return nil, fmt.Errorf("database metrics: %w", err)
	}
	if err := db.Ping(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// DSN builds the connection string. Exported for tools (backup, migrations)
// that need their own short-lived connection with the same pragmas.
func DSN(path string, readOnly bool, busy time.Duration) string {
	q := url.Values{}
	q.Set("_busy_timeout", fmt.Sprint(busy.Milliseconds()))
	q.Set("_journal_mode", "WAL")
	q.Set("_synchronous", "NORMAL")
	q.Set("_foreign_keys", "1")
	q.Add("_pragma", "temp_store(MEMORY)")
	if readOnly {
		// Readers map the base (256 MiB at most): the first read of a cold base goes through the
		// system's cache instead of copies, 8.3 s → 2.9 s to count a grid of 50,000 films on a laptop
		// disk (audit V1, 13.1, engine/ffmpeg/README.md). Warm, it changes nothing; PRAGMA optimize
		// brought nothing and cost 7.8 s, so it is not run.
		q.Add("_pragma", "mmap_size(268435456)")
		q.Set("_query_only", "1")
		q.Set("_txlock", "deferred")
	} else {
		// Take the write lock when the transaction starts, not at its first
		// write: a deferred transaction that upgrades later can fail with
		// SQLITE_BUSY without honouring busy_timeout.
		q.Set("_txlock", "immediate")
	}
	return path + "?" + q.Encode()
}

// Path returns the database file path.
func (db *DB) Path() string { return db.path }

// Reader returns the read-only pool. Use it for every query that does not
// write; it never contends with the writer under WAL.
func (db *DB) Reader() *sql.DB { return db.reader }

// Writer returns the single-connection writer pool. Prefer WithTx.
//
// Never call Writer (or WithTx) while already inside a WithTx callback:
// the only connection is busy and the call would wait forever.
func (db *DB) Writer() *sql.DB { return db.writer }

// WithTx runs fn in a write transaction (BEGIN IMMEDIATE) and commits it if
// fn returns nil. Keep fn short: no network, FFmpeg or media file I/O while
// the transaction is open — every other writer is waiting.
func (db *DB) WithTx(ctx context.Context, fn func(tx *sql.Tx) error) (err error) {
	asked := time.Now()
	tx, err := db.writer.BeginTx(ctx, nil)
	begun := time.Now()
	db.metrics.wait.Record(ctx, begun.Sub(asked).Seconds())
	if err != nil {
		db.metrics.outcome(ctx, "begin_failed")
		return fmt.Errorf("begin: %w", err)
	}
	outcome := "rolled_back"
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			db.metrics.hold.Record(ctx, time.Since(begun).Seconds())
			db.metrics.outcome(ctx, "rolled_back")
			panic(p)
		}
		if err != nil && outcome == "rolled_back" {
			_ = tx.Rollback()
		}
		db.metrics.hold.Record(ctx, time.Since(begun).Seconds())
		db.metrics.outcome(ctx, outcome)
	}()
	if err = fn(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		outcome = "commit_failed"
		return fmt.Errorf("commit: %w", err)
	}
	outcome = "committed"
	return nil
}

// Ping checks both pools with a trivial query.
func (db *DB) Ping(ctx context.Context) error {
	var one int
	if err := db.reader.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
		return fmt.Errorf("database read check: %w", err)
	}
	if err := db.writer.PingContext(ctx); err != nil {
		return fmt.Errorf("database write check: %w", err)
	}
	return nil
}

// Close checkpoints the WAL (best effort) and closes both pools.
func (db *DB) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// TRUNCATE leaves an empty -wal file, so a later copy of the data
	// directory taken while stopped is self-contained.
	db.metrics.close()
	_, cerr := db.writer.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return errors.Join(cerr, db.reader.Close(), db.writer.Close())
}

// SQLiteVersion returns the version of the embedded SQLite library.
func (db *DB) SQLiteVersion(ctx context.Context) (string, error) {
	var v string
	err := db.reader.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&v)
	return v, err
}
