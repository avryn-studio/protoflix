package sqlstore_test

import (
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// Subtitles saved for a file go with it, but not while it is only missing.
func TestGoneFiles(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Heat (1995)/Heat (1995).mkv", "x")
	e.sync("Films")
	var raw []byte
	if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT id FROM media_files WHERE rel_path LIKE 'Heat%'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	file, _ := id.FromBytes(raw)
	unknown := id.New()
	month := time.Now().Add(-30 * 24 * time.Hour)
	gone := func() []id.ID {
		t.Helper()
		out, err := e.store.GoneFiles(e.ctx, []id.ID{file, unknown}, month)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if g := gone(); len(g) != 1 || g[0] != unknown {
		t.Fatalf("present: %v", g)
	}
	set := func(presence string, since time.Time) {
		t.Helper()
		if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE media_files SET presence = ?, presence_since = ? WHERE id = ?`,
			presence, since.UnixMilli(), file.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	set("missing", time.Now().Add(-90*24*time.Hour))
	if g := gone(); len(g) != 1 {
		t.Fatalf("missing is not gone: %v", g)
	}
	set("deleted", time.Now().Add(-10*24*time.Hour))
	if g := gone(); len(g) != 1 {
		t.Fatalf("deleted lately is not gone yet: %v", g)
	}
	set("deleted", time.Now().Add(-40*24*time.Hour))
	if g := gone(); len(g) != 2 {
		t.Fatalf("deleted long ago: %v", g)
	}
}
