package storage

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

func TestImportNeverOverwrites(t *testing.T) {
	root, in := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Film.mkv"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(in, "x.part")
	if err := os.WriteFile(src, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Import(root, src, "../Film.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if got != "_Film.mkv" {
		t.Fatalf("imported as %q, want the separator replaced", got)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "Film.mkv")); string(b) != "old" {
		t.Fatal("existing file overwritten")
	}
	if b, err := os.ReadFile(filepath.Join(root, got)); err != nil || string(b) != "new" {
		t.Fatalf("imported file: %q %v", b, err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("source left behind")
	}
	if err := os.WriteFile(src, []byte("again"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := Import(root, src, "Film.mkv"); err != nil || got != "Film (2).mkv" {
		t.Fatalf("second import: %q %v", got, err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "Film.mkv")); string(b) != "old" {
		t.Fatal("existing file overwritten")
	}
}

func TestConcurrentImportsKeepEveryFile(t *testing.T) {
	root, incoming := t.TempDir(), t.TempDir()
	const n = 20
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		src := filepath.Join(incoming, strconv.Itoa(i))
		if err := os.WriteFile(src, []byte(strconv.Itoa(i)), 0o600); err != nil {
			t.Fatal(err)
		}
		wg.Go(func() { _, errs[i] = Import(root, src, "Film.mkv") })
	}
	wg.Wait()
	seen := map[string]bool{}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for i, err := range errs {
		if err != nil {
			t.Fatalf("import %d: %v", i, err)
		}
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(root, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		seen[string(b)] = true
	}
	if len(seen) != n || len(entries) != n {
		t.Fatalf("%d files, %d different contents, want %d", len(entries), len(seen), n)
	}
	if left, _ := os.ReadDir(incoming); len(left) != 0 {
		t.Fatalf("sources left: %v", left)
	}
}

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		`a/b\c.mkv`:    "a_b_c.mkv",
		"..hidden.mp4": "hidden.mp4",
		"CON.mkv":      "_CON.mkv",
		"con.tar.mkv":  "_con.tar.mkv",
		"COM7.avi":     "_COM7.avi",
		"Comedy.mkv":   "Comedy.mkv",
		"..":           "",
		"../../x.mkv":  "_.._x.mkv",
		"ok\x00.avi":   "ok.avi",
		" . ":          "",
	} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}
