package ffmpeg

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A cache copy takes folders and files only: a link an engine left in its cache
// is neither followed nor copied, and a link planted in a run's folder does not
// lead the copy outside it. The copy is the account's alone unless the media
// service's account must write it (audit V1, zone 12.1).
func TestCacheCopyFollowsNoLink(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "protoflix.db")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "a1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a1", "shader"), []byte("spirv"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(src, "a1", "db")); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(src, "out")); err != nil {
		t.Fatal(err)
	}

	for _, shared := range []bool{false, true} {
		dst := t.TempDir()
		if err := copyCache(src, dst, ".", shared); err != nil {
			t.Fatalf("shared %v: %v", shared, err)
		}
		if b, err := os.ReadFile(filepath.Join(dst, "a1", "shader")); err != nil || string(b) != "spirv" {
			t.Errorf("shared %v: shader %q %v", shared, b, err)
		}
		for _, name := range []string{filepath.Join("a1", "db"), "out"} {
			if _, err := os.Lstat(filepath.Join(dst, name)); !os.IsNotExist(err) {
				t.Errorf("shared %v: %s was copied (%v)", shared, name, err)
			}
		}
		if runtime.GOOS == "windows" {
			continue
		}
		wantDir, wantFile := os.FileMode(0o700), os.FileMode(0o600)
		if shared {
			wantDir, wantFile = 0o777, 0o666
		}
		for path, want := range map[string]os.FileMode{filepath.Join(dst, "a1"): wantDir, filepath.Join(dst, "a1", "shader"): wantFile} {
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
				t.Errorf("shared %v: %s is %v, want %v (%v)", shared, path, info.Mode().Perm(), want, err)
			}
		}
	}

	// A run's folder where a previous engine left .nv as a link out of it.
	run := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(run, ".nv")); err != nil {
		t.Fatal(err)
	}
	if err := copyCache(src, run, cudaCacheDir, false); err == nil {
		t.Error("the copy went through a link out of the run's folder")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 1 {
		t.Errorf("written outside the run's folder: %v", entries)
	}
}
