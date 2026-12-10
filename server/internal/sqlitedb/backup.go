package sqlitedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Backup writes a consistent copy of the database at src into dest using
// VACUUM INTO. It runs on its own connection, so it works while the server
// is running (WAL readers do not block the writer). dest must not exist.
// The copy is verified with PRAGMA integrity_check before Backup returns.
func Backup(ctx context.Context, src, dest string) error {
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("backup: %s already exists", dest)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	db, err := sql.Open(DriverName, DSN(src, false, 30*time.Second))
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", dest); err != nil {
		_ = os.Remove(dest)
		return fmt.Errorf("backup: vacuum into %s: %w", dest, err)
	}
	if err := syncFile(dest); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	if err := os.Chmod(dest, 0o600); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	if err := Verify(ctx, dest); err != nil {
		return fmt.Errorf("backup written but failed verification: %w", err)
	}
	return nil
}

// Verify opens a database file read-only and runs PRAGMA integrity_check.
func Verify(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	db, err := sql.Open(DriverName, path+"?_query_only=1")
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return fmt.Errorf("integrity check: %w", err)
	}
	defer rows.Close()
	var problems []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return err
		}
		if line != "ok" {
			problems = append(problems, line)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("integrity check: %w", err)
	}
	if len(problems) > 0 {
		if len(problems) > 5 {
			problems = append(problems[:5], fmt.Sprintf("… %d more", len(problems)-5))
		}
		return fmt.Errorf("integrity check failed: %s", strings.Join(problems, "; "))
	}
	return nil
}

// Restore replaces the database at dbPath with the verified backup file.
// The caller must hold the InstanceLock (server stopped). The previous
// database and its -wal/-shm files are kept next to it, renamed with a
// ".before-restore-<timestamp>" suffix. Once the restore is verified, only the
// copies of the last KeepRestoreCopies restores stay: each one is a whole
// database, with the data of accounts deleted since (audit V1, 7.1).
func Restore(ctx context.Context, backup, dbPath string) (kept []string, err error) {
	if err := Verify(ctx, backup); err != nil {
		return nil, fmt.Errorf("restore: backup is not usable: %w", err)
	}
	suffix := ".before-restore-" + time.Now().UTC().Format("20060102T150405Z")
	for _, ext := range []string{"", "-wal", "-shm"} {
		p := dbPath + ext
		if _, err := os.Stat(p); err == nil {
			if err := os.Rename(p, p+suffix); err != nil {
				return kept, fmt.Errorf("restore: keep %s: %w", p, err)
			}
			kept = append(kept, p+suffix)
		}
	}
	tmp := dbPath + ".restoring"
	if err := copyFile(backup, tmp); err != nil {
		_ = os.Remove(tmp)
		return kept, fmt.Errorf("restore: %w", err)
	}
	if err := os.Rename(tmp, dbPath); err != nil {
		return kept, fmt.Errorf("restore: %w", err)
	}
	if err := Verify(ctx, dbPath); err != nil {
		return kept, err
	}
	pruneRestoreCopies(dbPath, KeepRestoreCopies)
	return kept, nil
}

// KeepRestoreCopies is how many restores keep the database they replaced.
const KeepRestoreCopies = 3

// pruneRestoreCopies removes the ".before-restore-<timestamp>" files of dbPath
// (base, -wal and -shm) left by all but the newest keep restores.
func pruneRestoreCopies(dbPath string, keep int) []string {
	dir, base := filepath.Split(dbPath)
	if dir == "" {
		dir = "."
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	groups := map[string][]string{} // timestamp -> files
	for _, e := range entries {
		n := e.Name()
		if !e.Type().IsRegular() || !strings.HasPrefix(n, base) {
			continue
		}
		i := strings.Index(n, ".before-restore-")
		if i < 0 {
			continue
		}
		if ext := n[len(base):i]; ext != "" && ext != "-wal" && ext != "-shm" {
			continue
		}
		stamp := n[i+len(".before-restore-"):]
		groups[stamp] = append(groups[stamp], filepath.Join(dir, n))
	}
	stamps := make([]string, 0, len(groups))
	for s := range groups {
		stamps = append(stamps, s)
	}
	sort.Strings(stamps) // UTC timestamps sort in time order
	var removed []string
	for len(stamps) > keep {
		for _, f := range groups[stamps[0]] {
			if os.Remove(f) == nil {
				removed = append(removed, f)
			}
		}
		stamps = stamps[1:]
	}
	return removed
}

func copyFile(src, dest string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
