package sqlstore_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// A page of long series can name more files than SQLite takes variables (32 766, audit V1
// 13.1): FilesUnder read every stream in one statement and failed with "too many SQL
// variables". 33 000 files under one root, two streams each: all come back, each with its own.
func TestFilesUnderPastTheVariableLimit(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lots.db")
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

	const files = 33000
	lib, src, item, ed, ver := id.New(), id.New(), id.New(), id.New(), id.New()
	err = db.WithTx(ctx, func(tx *sql.Tx) error {
		ex := func(q string, args ...any) {
			if err == nil {
				_, err = tx.ExecContext(ctx, q, args...)
			}
		}
		ex(`INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?, 'Séries', 'series', 0, 0)`, lib.Bytes())
		ex(`INSERT INTO library_sources (id, library_id, root_path, state, state_since, created_at) VALUES (?, ?, '/s', 'online', 0, 0)`, src.Bytes(), lib.Bytes())
		ex(`INSERT INTO media_items (id, library_id, kind, root_id, match_key, title, sort_title, age_min, genres, match_state, added_at, created_at, updated_at)
		    VALUES (?, ?, 'movie', ?, 'k', 'Longue', 'longue', 0, '[]', 'unmatched', 0, 0, 0)`, item.Bytes(), lib.Bytes(), item.Bytes())
		ex(`INSERT INTO editions (id, item_id, label, created_at) VALUES (?, ?, '', 0)`, ed.Bytes(), item.Bytes())
		ex(`INSERT INTO media_versions (id, edition_id, created_at) VALUES (?, ?, 0)`, ver.Bytes(), ed.Bytes())
		for i := 0; i < files && err == nil; i++ {
			f := id.New().Bytes()
			ex(`INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since, first_seen_at, last_seen_at, created_at, updated_at, version_id, identify_state)
			    VALUES (?, ?, ?, 1, 1, 'present', 0, 0, 0, 0, 0, ?, 'linked')`, f, src.Bytes(), fmt.Sprintf("e%05d.mkv", i), ver.Bytes())
			ex(`INSERT INTO media_streams (file_id, stream_index, kind, codec) VALUES (?, 0, 'video', 'h264'), (?, 1, 'audio', 'aac')`, f, f)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := sqlstore.New(db).FilesUnder(ctx, []id.ID{item})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != files {
		t.Fatalf("%d files, want %d", len(got), files)
	}
	for _, f := range got {
		if len(f.Streams) != 2 || f.Streams[0].Codec != "h264" || f.Streams[1].Codec != "aac" {
			t.Fatalf("file %s: streams %+v", f.RelPath, f.Streams)
		}
	}
}
