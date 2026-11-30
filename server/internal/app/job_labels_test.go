package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func TestScanLabelsTellTheThreeKindsApart(t *testing.T) {
	for _, c := range []struct {
		full, pending bool
		key           string
	}{
		{false, false, "library.scan.incremental"},
		{true, false, "library.scan.full"},
		{false, true, "library.scan.pending"},
		{true, true, "library.scan.pending"}, // scheduled for later, whatever its depth
	} {
		label, key := scanLabel("/films", c.full, c.pending)
		if key != c.key || !strings.Contains(label, "/films") {
			t.Errorf("%+v: %q, %q", c, label, key)
		}
	}
}

// The key of a label is not the key that keeps one live scan per source.
func TestEachSourceKeepsItsOwnScan(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "jobs.db")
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
	q, err := jobs.NewQueue(db, jobs.QueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	films := library.Source{ID: id.New(), LibraryID: id.New(), Root: "/films"}
	series := library.Source{ID: id.New(), LibraryID: id.New(), Root: "/series"}
	scan := func(src library.Source) string {
		t.Helper()
		j, err := enqueueScan(ctx, q, src, false, false, "scan:"+src.ID.String(), time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	first := scan(films)
	if other := scan(series); other == first {
		t.Fatal("two sources share one scan")
	}
	if again := scan(films); again != first {
		t.Fatal("two live scans of one source")
	}
}
