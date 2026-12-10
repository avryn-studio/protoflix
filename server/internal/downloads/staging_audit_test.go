package downloads

import (
	"os"
	"path/filepath"
	"testing"
)

// A .protoflix replaced by a link (someone with write access to the share) does not lead the
// clean-ups to remove *.part files elsewhere (audit V1, 3.5).
func TestALinkedStagingFolderIsLeftAlone(t *testing.T) {
	lib, elsewhere := t.TempDir(), t.TempDir()
	victim := filepath.Join(elsewhere, "1234.part")
	if err := os.WriteFile(victim, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(lib, stagingDir)); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	if realStaging(lib) {
		t.Fatal("a link counted as a staging folder")
	}
	removeStaged(filepath.Join(lib, stagingDir), func(string) bool { return true })
	if _, err := os.Stat(victim); err != nil {
		t.Fatalf("a file outside the library was removed: %v", err)
	}

	// A real folder is cleaned, and goes once empty.
	lib2 := t.TempDir()
	dir := filepath.Join(lib2, stagingDir)
	_ = os.Mkdir(dir, 0o750)
	_ = os.WriteFile(filepath.Join(dir, "abcd.3.up.part"), []byte("x"), 0o600)
	if !realStaging(lib2) {
		t.Fatal("a real folder refused")
	}
	removeStaged(dir, globbed("abcd.*.up.part"))
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("staging folder left: %v", err)
	}
}
