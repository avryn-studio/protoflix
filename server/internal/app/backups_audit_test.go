package app

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// Only the newest three copies taken before a migration stay; the owner's own backups and
// other files are not touched (audit V1, 7.1).
func TestOldMigrationBackupsGo(t *testing.T) {
	dir := t.TempDir()
	names := []string{
		"pre-migrate-v55-20261129T213436Z.db",
		"pre-migrate-v56-20261130T082355Z.db",
		"pre-migrate-v53-20261129T174559Z.db",
		"pre-migrate-v59-20261130T221301Z.db",
		"pre-migrate-v54-20261129T175000Z.db",
		"protoflix-20261101T100000Z.db",
		"pre-migrate-notes.txt",
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gone := pruneMigrationBackups(dir, 3)
	if len(gone) != 2 {
		t.Fatalf("removed %v", gone)
	}
	ents, _ := os.ReadDir(dir)
	var left []string
	for _, e := range ents {
		left = append(left, e.Name())
	}
	sort.Strings(left)
	want := []string{
		"pre-migrate-notes.txt",
		"pre-migrate-v55-20261129T213436Z.db",
		"pre-migrate-v56-20261130T082355Z.db",
		"pre-migrate-v59-20261130T221301Z.db",
		"protoflix-20261101T100000Z.db",
	}
	if len(left) != len(want) {
		t.Fatalf("left %v, want %v", left, want)
	}
	for i := range want {
		if left[i] != want[i] {
			t.Fatalf("left %v, want %v", left, want)
		}
	}
}
