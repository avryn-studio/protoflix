package scanner_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/scanner"
)

func rename(t *testing.T, from, to string) {
	t.Helper()
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
}

// The owner keeps their folders: nothing under the root is held open.
func TestWatcherLeavesFoldersFree(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "Serie", "Saison 1", "a.mkv"))
	put(t, filepath.Join(root, "notes", "lisez.txt"))
	src := id.New()
	e := startWatcher(t, scanner.WatcherOptions{}, scanner.WatchedSource{ID: src, Root: root})
	e.expect(src, "the server starts")
	rename(t, filepath.Join(root, "Serie", "Saison 1"), filepath.Join(root, "Serie", "S01"))
	e.expect(src, "a folder renamed")
	rename(t, filepath.Join(root, "Serie"), filepath.Join(root, "Autre"))
	e.expect(src, "its parent renamed")
	if err := os.Remove(filepath.Join(root, "notes", "lisez.txt")); err != nil {
		t.Fatal(err)
	}
	e.calm("a text file removed")
	if err := os.Mkdir(filepath.Join(root, ".cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "@eaDir", "Dossier"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.calm("folders no scan enters")
}

func TestWatcherLongUnicodePaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), strings.Repeat("Films d'été 日本 🎬 ", 6)+"x", strings.Repeat("é", 120))
	deep := filepath.Join(root, strings.Repeat("Série ", 20)+"x", strings.Repeat("季", 100))
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	src := id.New()
	e := startWatcher(t, scanner.WatcherOptions{}, scanner.WatchedSource{ID: src, Root: root})
	e.expect(src, "the server starts")
	put(t, filepath.Join(deep, "Épisode 1 🎬.mkv"))
	e.expect(src, "a file past 260 characters")
	put(t, filepath.Join(deep, "Épisode 1 🎬.txt"))
	e.calm("a text file there")
}

// The root renamed, deleted, then back: each time the watch follows the name.
func TestWatcherRootGoesAndReturns(t *testing.T) {
	base := t.TempDir()
	root, away := filepath.Join(base, "Films"), filepath.Join(base, "Ailleurs")
	put(t, filepath.Join(root, "a.mkv"))
	src := id.New()
	e := startWatcher(t, scanner.WatcherOptions{}, scanner.WatchedSource{ID: src, Root: root})
	e.expect(src, "the server starts")

	rename(t, root, away)
	time.Sleep(300 * time.Millisecond)
	put(t, filepath.Join(away, "b.mkv"))
	e.calm("a folder that is no longer the source")
	rename(t, away, root)
	e.expect(src, "the root is back")
	put(t, filepath.Join(root, "c.mkv"))
	e.expect(src, "watched again")

	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	for len(e.changes) > 0 {
		<-e.changes
	}
	e.calm("a root deleted")
	put(t, filepath.Join(root, "d.mkv"))
	e.expect(src, "a new root under the same name")
	put(t, filepath.Join(root, "e.mkv"))
	e.expect(src, "watched too")
}

// A source removed is given back: even the folder above can be renamed.
func TestWatcherReleasesARemovedSource(t *testing.T) {
	base := t.TempDir()
	above := filepath.Join(base, "Disque")
	root := filepath.Join(above, "Films")
	put(t, filepath.Join(root, "a.mkv"))
	src := id.New()
	e := startWatcher(t, scanner.WatcherOptions{}, scanner.WatchedSource{ID: src, Root: root})
	e.expect(src, "the server starts")
	if err := os.Rename(above, above+"2"); err == nil {
		t.Log("this Windows lets a folder above a watched root be renamed")
		rename(t, above+"2", above)
	}
	e.set()
	time.Sleep(200 * time.Millisecond)
	rename(t, above, above+"2")
}
