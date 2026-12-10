package app

import (
	"context"
	"path/filepath"
	"testing"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// One quick bench at a time: "Remesurer" while one is queued returns it.
// Before the conversions are ready, the job fails and is tried again.
func TestOneQuickBenchAtATime(t *testing.T) {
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
	first, err := enqueueBench(ctx, q)
	if err != nil || first == "" {
		t.Fatalf("queued: %q %v", first, err)
	}
	if again, err := enqueueBench(ctx, q); err != nil || again != first {
		t.Fatalf("a second bench queued: %q, first %q, %v", again, first, err)
	}
	b := &benchJob{}
	specs := b.handlers()
	if len(specs) != 1 || specs[0].Type != jobBench || !specs[0].LocalOnly {
		t.Fatalf("handler: %+v", specs)
	}
	if _, err := specs[0].Handler(ctx, jobs.Lease{}, nil); err == nil {
		t.Fatal("ran before the conversions were ready")
	}
}
