package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"protoflix/server/internal/storage"
)

func TestOpenRefusesWhatIsNotAFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub.mkv"), 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := storage.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := root.Open("sub.mkv"); !errors.Is(err, storage.ErrNotRegular) {
		t.Fatalf("folder opened: %v", err)
	}
}

func TestALibraryCannotGoThroughALinkToTheData(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege on Windows")
	}
	base := t.TempDir()
	data := filepath.Join(base, "data")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "films")
	if err := os.Symlink(data, link); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.NormalizeRoot(link, data); err == nil {
		t.Fatal("a link to the data folder is accepted")
	}
	sys := filepath.Join(base, "sys")
	if err := os.Symlink("/etc", sys); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.NormalizeRoot(sys, data); err == nil {
		t.Fatal("a link to /etc is accepted")
	}
}
