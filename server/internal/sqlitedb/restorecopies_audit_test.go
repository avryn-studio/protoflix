package sqlitedb

import (
	"os"
	"path/filepath"
	"testing"
)

// Each restore keeps the database it replaced; only the last three restores keep theirs,
// so the data of deleted accounts does not survive in them forever (audit V1, 7.1).
func TestOldRestoreCopiesGo(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "protoflix.db")
	stamps := []string{"20261101T000000Z", "20261102T000000Z", "20261103T000000Z", "20261104T000000Z", "20261105T000000Z"}
	for _, s := range stamps {
		for _, ext := range []string{"", "-wal"} {
			if err := os.WriteFile(db+ext+".before-restore-"+s, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	other := filepath.Join(dir, "autre.db.before-restore-20261101T000000Z")
	_ = os.WriteFile(other, []byte("x"), 0o600)
	removed := pruneRestoreCopies(db, KeepRestoreCopies)
	if len(removed) != 4 {
		t.Fatalf("removed %v, want the 4 files of the two oldest restores", removed)
	}
	for i, s := range stamps {
		_, err := os.Stat(db + "-wal.before-restore-" + s)
		if (i < 2) != os.IsNotExist(err) {
			t.Fatalf("%s: %v", s, err)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("another database's copy was removed")
	}
}
