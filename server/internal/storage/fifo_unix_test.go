//go:build unix

package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"protoflix/server/internal/storage"
)

func TestALinkToAPipeDoesNotBlock(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("pipe", filepath.Join(dir, "film.mkv")); err != nil {
		t.Fatal(err)
	}
	root, err := storage.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	done := make(chan error, 1)
	go func() {
		_, err := root.Open("film.mkv")
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, storage.ErrNotRegular) {
			t.Fatalf("opened: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Open blocks on a pipe")
	}
}
