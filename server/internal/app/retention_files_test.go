package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// Finished scans go after three months, except each folder's latest; a file marked deleted
// goes after a year, with what hangs on it; a file only missing stays (audit V1, 13.1).
func TestScansAndDeletedFilesAreForgotten(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "protoflix.db")
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	ms := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Writer().ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	lib := id.New().Bytes()
	exec(`INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?, 'Films', 'movies', 0, 0)`, lib)
	source := func(root string) []byte {
		s := id.New().Bytes()
		exec(`INSERT INTO library_sources (id, library_id, root_path, state, state_since, created_at) VALUES (?, ?, ?, 'online', 0, 0)`, s, lib, root)
		return s
	}
	busy, quiet := source("/a"), source("/b")
	scan := func(src []byte, state string, ago time.Duration) []byte {
		r := id.New().Bytes()
		var fin any
		if state != "running" {
			fin = ms(ago)
		}
		exec(`INSERT INTO scan_runs (id, source_id, kind, state, started_at, finished_at) VALUES (?, ?, 'full', ?, ?, ?)`, r, src, state, ms(ago+time.Hour), fin)
		return r
	}
	oldScan := scan(busy, "completed", 200*day)
	oldAborted := scan(busy, "aborted", 120*day)
	youngScan := scan(busy, "completed", 10*day)
	lastOfQuiet := scan(quiet, "completed", 300*day) // the only scan of its folder
	file := func(presence string, since time.Duration) []byte {
		f := id.New().Bytes()
		exec(`INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since, first_seen_at, last_seen_at, created_at, updated_at, identify_state)
			VALUES (?, ?, ?, 1, 1, ?, ?, 0, 0, 0, 0, 'pending')`, f, busy, filepath.Join("x", id.New().String()), presence, ms(since))
		exec(`INSERT INTO media_analyses (file_id, status, container, duration_ms, bit_rate, parser_version, engine, analyzed_at) VALUES (?, 'ok', 'mkv', 1, 1, 1, 'ffprobe', 0)`, f)
		return f
	}
	goneLong := file("deleted", 400*day)
	goneRecent := file("deleted", 30*day)
	missingLong := file("missing", 400*day)

	gone, err := purgeHistory(ctx, db, now)
	if err != nil {
		t.Fatal(err)
	}
	if gone["scan_runs"] != 2 || gone["deleted_files"] != 1 {
		t.Fatalf("purged %v", gone)
	}
	has := func(table, col string, key []byte) bool {
		var n int
		_ = db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM `+table+` WHERE `+col+` = ?`, key).Scan(&n)
		return n == 1
	}
	switch {
	case has("scan_runs", "id", oldScan), has("scan_runs", "id", oldAborted):
		t.Error("a scan finished months ago stayed though a newer one exists")
	case !has("scan_runs", "id", youngScan):
		t.Error("a scan of 10 days ago went")
	case !has("scan_runs", "id", lastOfQuiet):
		t.Error("the only scan of a folder went")
	case has("media_files", "id", goneLong), has("media_analyses", "file_id", goneLong):
		t.Error("a file deleted 400 days ago stayed, or its analysis did")
	case !has("media_files", "id", goneRecent):
		t.Error("a file deleted a month ago went")
	case !has("media_files", "id", missingLong):
		t.Error("a missing file went: it may come back")
	}
}
