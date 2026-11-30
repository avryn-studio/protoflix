package storage

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestImportIntoStaysInTheRoot(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	src := filepath.Join(t.TempDir(), "f.part")
	write := func() {
		if err := os.WriteFile(src, []byte("v"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	got, err := ImportInto(root, "../../etc/Saison 1", src, "e.mkv")
	if err != nil || got != "etc/Saison 1/e.mkv" {
		t.Fatalf("%q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(root, "etc", "Saison 1", "e.mkv")); err != nil {
		t.Fatal(err)
	}
	// Twice: never over the first.
	write()
	if got, err := ImportInto(root, "etc/Saison 1", src, "e.mkv"); err != nil || got != "etc/Saison 1/e (2).mkv" {
		t.Fatalf("%q, %v", got, err)
	}
	if runtime.GOOS == "windows" {
		return // links and group modes need Unix
	}
	// A shared library's folder (setgid, group-writable) gives its mode to the new ones.
	shared := filepath.Join(root, "Films")
	if err := os.Mkdir(shared, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o775|os.ModeSetgid); err != nil {
		t.Fatal(err)
	}
	write()
	if _, err := ImportInto(root, "Films/Dune (2021)", src, "d.mkv"); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(filepath.Join(shared, "Dune (2021)")); st.Mode()&(os.ModePerm|os.ModeSetgid) != 0o775|os.ModeSetgid {
		t.Fatalf("new folder mode %v", st.Mode())
	}
	if err := os.Symlink(out, filepath.Join(root, "Lien")); err != nil {
		t.Fatal(err)
	}
	write()
	if _, err := ImportInto(root, "Lien/Saison 1", src, "e.mkv"); err == nil {
		t.Fatal("imported through a link")
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Fatalf("written outside: %v", entries)
	}
}
