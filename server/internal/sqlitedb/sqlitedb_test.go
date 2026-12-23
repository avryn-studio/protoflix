package sqlitedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"protoflix/server/migrations"
)

func openTemp(t *testing.T) *DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(context.Background(), path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func pragma(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	var v string
	if err := db.QueryRow("PRAGMA " + name).Scan(&v); err != nil {
		t.Fatalf("PRAGMA %s: %v", name, err)
	}
	return v
}

func TestPragmasOnEveryPool(t *testing.T) {
	db := openTemp(t)
	for name, pool := range map[string]*sql.DB{"writer": db.Writer(), "reader": db.Reader()} {
		if got := pragma(t, pool, "journal_mode"); got != "wal" {
			t.Errorf("%s journal_mode = %s", name, got)
		}
		if got := pragma(t, pool, "foreign_keys"); got != "1" {
			t.Errorf("%s foreign_keys = %s", name, got)
		}
		if got := pragma(t, pool, "busy_timeout"); got != "5000" {
			t.Errorf("%s busy_timeout = %s", name, got)
		}
		if got := pragma(t, pool, "synchronous"); got != "1" { // NORMAL
			t.Errorf("%s synchronous = %s", name, got)
		}
	}
	if got := pragma(t, db.Reader(), "query_only"); got != "1" {
		t.Errorf("reader query_only = %s", got)
	}
}

func TestReaderCannotWrite(t *testing.T) {
	db := openTemp(t)
	if _, err := db.Reader().Exec("CREATE TABLE x (a INTEGER)"); err == nil {
		t.Fatal("reader pool accepted a write")
	}
}

// Many goroutines writing at once must all succeed: the single writer
// serialises them instead of failing with SQLITE_BUSY.
func TestConcurrentWritesAreSerialised(t *testing.T) {
	db := openTemp(t)
	ctx := context.Background()
	if err := db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("CREATE TABLE counter (n INTEGER NOT NULL) STRICT; INSERT INTO counter VALUES (0)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	const writers, each = 16, 50
	var wg sync.WaitGroup
	errs := make(chan error, writers*each)
	for range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range each {
				errs <- db.WithTx(ctx, func(tx *sql.Tx) error {
					var n int
					if err := tx.QueryRow("SELECT n FROM counter").Scan(&n); err != nil {
						return err
					}
					_, err := tx.Exec("UPDATE counter SET n = ?", n+1)
					return err
				})
			}
		}()
	}
	// Readers run at the same time and must never block on the writer.
	stop := make(chan struct{})
	var rwg sync.WaitGroup
	for range 4 {
		rwg.Add(1)
		go func() {
			defer rwg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				var n int
				if err := db.Reader().QueryRow("SELECT n FROM counter").Scan(&n); err != nil {
					errs <- fmt.Errorf("reader: %w", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(stop)
	rwg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := db.Reader().QueryRow("SELECT n FROM counter").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != writers*each {
		t.Fatalf("counter = %d, want %d (lost updates)", n, writers*each)
	}
}

func TestWithTxRollsBackOnError(t *testing.T) {
	db := openTemp(t)
	ctx := context.Background()
	if _, err := db.Writer().Exec("CREATE TABLE t (a INTEGER) STRICT"); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	err := db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO t VALUES (1)"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	var n int
	_ = db.Reader().QueryRow("SELECT count(*) FROM t").Scan(&n)
	if n != 0 {
		t.Fatalf("rows after rollback = %d", n)
	}
}

func TestInstanceLockIsExclusiveAndReleased(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	l1, err := AcquireInstanceLock(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireInstanceLock(ctx, dir); !errors.Is(err, ErrInstanceLocked) {
		t.Fatalf("second lock: err = %v, want ErrInstanceLocked", err)
	}
	if err := l1.Release(); err != nil {
		t.Fatal(err)
	}
	l2, err := AcquireInstanceLock(ctx, dir)
	if err != nil {
		t.Fatalf("lock not released: %v", err)
	}
	l2.Release()
}

func TestMigrationsUpDownUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.db")
	ctx := context.Background()
	m, err := NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	cur, target, err := m.Versions(ctx)
	if err != nil || cur != 0 || target < 1 {
		t.Fatalf("Versions = %d, %d, %v", cur, target, err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if cur, _, _ = m.Versions(ctx); cur != target {
		t.Fatalf("after Up current = %d, want %d", cur, target)
	}
	if err := m.DownTo(ctx, 0); err != nil {
		t.Fatalf("down migrations must work: %v", err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatalf("re-applying after down: %v", err)
	}
	st, err := m.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range st {
		if !s.Applied {
			t.Errorf("migration %d not applied", s.Version)
		}
	}
}

// An update must not take the TV away from a server that already has it, and
// must not switch it on for one that does not (migration 31).
func TestLiveTVModulesFollowExistingSources(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		sources           string
		freebox, playlist bool
	}{
		"no source": {"", false, false},
		"box only":  {`INSERT INTO tv_sources (id, kind, state, app_token_sealed, created_at, updated_at) VALUES (randomblob(16), 'freebox', 'linked', x'00', 1, 1)`, true, false},
		"list only": {`INSERT INTO tv_sources (id, kind, url, state, created_at, updated_at) VALUES (randomblob(16), 'm3u', 'http://x', 'active', 1, 1)`, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "m.db")
			m, err := NewMigrator(path, migrations.FS, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if _, err := m.Up(ctx); err != nil {
				t.Fatal(err)
			}
			if err := m.DownTo(ctx, 29); err != nil {
				t.Fatal(err)
			}
			if tc.sources != "" {
				db, err := Open(ctx, path, Options{})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.Writer().ExecContext(ctx, tc.sources); err != nil {
					t.Fatal(err)
				}
				db.Close()
			}
			if _, err := m.Up(ctx); err != nil {
				t.Fatal(err)
			}
			db, err := Open(ctx, path, Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			on := func(id string) bool {
				var n int
				if err := db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM settings WHERE key = ? AND value = 'true'`, "module."+id+".enabled").Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n == 1
			}
			if on("livetv.freebox") != tc.freebox || on("livetv.iptv") != tc.playlist {
				t.Errorf("freebox %v, iptv %v", on("livetv.freebox"), on("livetv.iptv"))
			}
		})
	}
}

func TestStrictSchemaRejectsBadValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.db")
	ctx := context.Background()
	m, err := NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := Open(ctx, path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	bad := map[string]string{
		"invalid json":   `INSERT INTO settings (key, value, updated_at) VALUES ('k', '{nope', 0)`,
		"text in int":    `INSERT INTO settings (key, value, updated_at) VALUES ('k', '1', 'yesterday')`,
		"short id":       `INSERT INTO server_instance VALUES (1, x'01', 0, 0, 'v')`,
		"second row":     `INSERT INTO server_instance VALUES (2, zeroblob(16), 0, 0, 'v')`,
		"empty key":      `INSERT INTO settings (key, value, updated_at) VALUES ('', '1', 0)`,
		"bad updated_by": `INSERT INTO settings (key, value, updated_at, updated_by) VALUES ('k', '1', 0, x'00')`,
	}
	for name, q := range bad {
		if _, err := db.Writer().ExecContext(ctx, q); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestFailedMigrationLeavesNoPartialChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.db")
	ctx := context.Background()
	fsys := fstest.MapFS{
		"00001_ok.sql":     {Data: []byte("-- +goose Up\nCREATE TABLE a (x INTEGER) STRICT;\n-- +goose Down\nDROP TABLE a;\n")},
		"00002_broken.sql": {Data: []byte("-- +goose Up\nCREATE TABLE b (x INTEGER) STRICT;\nINSERT INTO nope VALUES (1);\n")},
	}
	m, err := NewMigrator(path, fsys, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	_, err = m.Up(ctx)
	if err == nil || !strings.Contains(err.Error(), "migration 2 failed") {
		t.Fatalf("err = %v", err)
	}
	if cur, _, _ := m.Versions(ctx); cur != 1 {
		t.Fatalf("current = %d, want 1", cur)
	}
	var n int
	_ = m.db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name = 'b'").Scan(&n)
	if n != 0 {
		t.Fatal("table b exists: failed migration was not rolled back")
	}
}

func TestBackupVerifyRestore(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	path := filepath.Join(dir, "protoflix.db")
	db, err := Open(ctx, path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Writer().Exec("CREATE TABLE t (v TEXT) STRICT; INSERT INTO t VALUES ('before')"); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "backups", "b.db")
	// Backup while the database is open and being written to.
	if err := Backup(ctx, path, backup); err != nil {
		t.Fatal(err)
	}
	if err := Backup(ctx, path, backup); err == nil {
		t.Error("backup overwrote an existing file")
	}
	if _, err := db.Writer().Exec("UPDATE t SET v = 'after'"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	kept, err := Restore(ctx, backup, path)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) == 0 {
		t.Error("previous database was not kept")
	}
	db, err = Open(ctx, path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v string
	if err := db.Reader().QueryRow("SELECT v FROM t").Scan(&v); err != nil || v != "before" {
		t.Fatalf("restored value = %q, %v", v, err)
	}
}

func TestVerifyDetectsCorruption(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	path := filepath.Join(dir, "c.db")
	db, err := Open(ctx, path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Writer().Exec("CREATE TABLE t (v TEXT) STRICT; INSERT INTO t SELECT hex(randomblob(500)) FROM generate_series(1, 200)"); err != nil {
		// generate_series may be absent; fall back to a recursive CTE.
		if _, err := db.Writer().Exec("CREATE TABLE IF NOT EXISTS t (v TEXT) STRICT; WITH RECURSIVE s(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM s WHERE i < 200) INSERT INTO t SELECT hex(randomblob(500)) FROM s"); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	backup := filepath.Join(dir, "b.db")
	if err := Backup(ctx, path, backup); err != nil {
		t.Fatal(err)
	}
	// Overwrite a page in the middle of the copy.
	f, err := os.OpenFile(backup, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte(strings.Repeat("\xff", 4096)), 4096*3); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := Verify(ctx, backup); err == nil {
		t.Fatal("corrupted file passed verification")
	}
	if _, err := Restore(ctx, backup, path); err == nil {
		t.Fatal("restore accepted a corrupted backup")
	}
}

func TestCheckLocalFSOnTempDir(t *testing.T) {
	info, err := CheckLocalFS(t.TempDir())
	if err != nil {
		t.Fatalf("temp dir refused: %v (%+v)", err, info)
	}
}

func TestOpenTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	time.Sleep(time.Millisecond)
	if _, err := Open(ctx, filepath.Join(t.TempDir(), "x.db"), Options{}); err == nil {
		t.Fatal("Open ignored an expired context")
	}
}

// A line of work merged late brings migrations numbered below the database's
// version: they are still pending, and applied.
func TestMigrationsMergedLateAreApplied(t *testing.T) {
	path := filepath.Join(t.TempDir(), "late.db")
	ctx := context.Background()
	table := func(name string) []byte {
		return []byte("-- +goose Up\nCREATE TABLE " + name + " (x INTEGER) STRICT;\n")
	}
	main := fstest.MapFS{"00001_a.sql": {Data: table("a")}, "00003_c.sql": {Data: table("c")}}
	m, err := NewMigrator(path, main, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	merged := fstest.MapFS{"00001_a.sql": {Data: table("a")}, "00002_b.sql": {Data: table("b")}, "00003_c.sql": {Data: table("c")}}
	if m, err = NewMigrator(path, merged, nil); err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	cur, target, _ := m.Versions(ctx)
	if pending, err := m.Pending(ctx); err != nil || !pending || cur != 3 || target != 3 {
		t.Fatalf("pending %v (%v), versions %d/%d", pending, err, cur, target)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = m.db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name = 'b'").Scan(&n)
	if pending, _ := m.Pending(ctx); n != 1 || pending {
		t.Fatalf("table b %d, still pending %v", n, pending)
	}
}

// Songs noted as unreadable by an FFmpeg without ebur128 are measured again;
// those measured keep their measure (migration 86).
func TestLoudnessFailuresForgotten(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "m.db")
	m, err := NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.DownTo(ctx, 85); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path) // no foreign keys: the songs themselves do not matter here
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.ExecContext(ctx, `INSERT INTO music_loudness (file_id, size_bytes, mtime, lufs, failure, measured_at) VALUES
(x'01', 1, 1, NULL, 'transcoding: the file could not be read: Input #0, flac, from ''fd:'':', 1), (x'02', 1, 1, -14.5, NULL, 1), (x'03', 1, 1, NULL, NULL, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var left string
	if err := raw.QueryRowContext(ctx, `SELECT group_concat(hex(file_id)) FROM (SELECT file_id FROM music_loudness ORDER BY file_id)`).Scan(&left); err != nil || left != "02,03" {
		t.Fatalf("left %q %v", left, err)
	}
}
