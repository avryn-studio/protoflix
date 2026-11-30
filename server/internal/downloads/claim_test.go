package downloads

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A module's folder and the downloads on two disks: the file is copied, then
// removed from the module's folder (seen on the Pixel, downloads on its SSD).
func TestCopyClaimedAcrossDisks(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a.opus"), filepath.Join(dir, "x.part.0")
	if err := os.WriteFile(from, []byte("OggS..."), 0o600); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Lstat(from)
	if err := copyClaimed(from, st, to); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(to); string(b) != "OggS..." {
		t.Fatalf("copied %q", b)
	}
	if _, err := os.Stat(from); !os.IsNotExist(err) {
		t.Fatal("the module's file was not removed")
	}
}

// A file swapped after it was checked is refused, and nothing is left behind.
func TestCopyClaimedRefusesASwappedFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		// There os.SameFile reads the checked file's identity late, by its path;
		// modules do not run on Windows.
		t.Skip("modules run on Linux")
	}
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a.opus"), filepath.Join(dir, "x.part.0")
	if err := os.WriteFile(from, []byte("checked"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Lstat(from)
	if err := os.Rename(from, filepath.Join(dir, "old")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(from, []byte("swapped"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyClaimed(from, st, to); err == nil {
		t.Fatal("a swapped file was taken")
	}
	if _, err := os.Stat(to); !os.IsNotExist(err) {
		t.Fatal("a partial copy was left")
	}
}
