package storage

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func mkRoot(t *testing.T) (root, outside string) {
	t.Helper()
	base := t.TempDir()
	root = filepath.Join(base, "films")
	outside = filepath.Join(base, "secret")
	for _, d := range []string{root, filepath.Join(root, "Dune (2021)"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "Dune (2021)", "Dune.mkv"), []byte("movie"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "protoflix.key"), []byte("do not read"), 0o600); err != nil {
		t.Fatal(err)
	}
	return root, outside
}

func TestRootReadsInsideOnly(t *testing.T) {
	root, outside := mkRoot(t)
	r, err := OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	f, err := r.Open("Dune (2021)/Dune.mkv")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	f.Close()
	if string(b) != "movie" {
		t.Fatalf("read %q", b)
	}
	for _, bad := range []string{"../secret/protoflix.key", "/etc/passwd", "Dune (2021)/../../secret/protoflix.key", "", ".", `..\secret\protoflix.key`, "a//b"} {
		if _, err := r.Open(bad); err == nil {
			t.Errorf("Open(%q) succeeded", bad)
		}
	}
	if _, err := r.Stat("../secret"); !errors.Is(err, ErrBadRelPath) {
		t.Errorf("Stat outside: %v", err)
	}

	// A symbolic link inside the library pointing outside must not be followed.
	link := filepath.Join(root, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Logf("symlinks unavailable here (%v): link check skipped", err)
	} else {
		if _, err := r.Open("escape/protoflix.key"); err == nil {
			t.Fatal("a symlink led outside the library")
		}
		var walked []string
		_ = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
			if err == nil {
				walked = append(walked, p)
			}
			return nil
		})
		for _, p := range walked {
			if p == "escape/protoflix.key" {
				t.Fatal("WalkDir went through a symlink leading outside")
			}
		}
	}
	// An internal link stays usable.
	if err := os.Symlink("Dune (2021)/Dune.mkv", filepath.Join(root, "alias.mkv")); err == nil {
		if _, err := r.Open("alias.mkv"); err != nil {
			t.Errorf("relative link inside the library refused: %v", err)
		}
	}
}

func TestNormalizeRoot(t *testing.T) {
	data := t.TempDir()
	lib := t.TempDir()
	if got, err := NormalizeRoot(lib+string(filepath.Separator), data); err != nil || got != filepath.Clean(lib) {
		t.Fatalf("valid root: %q %v", got, err)
	}
	bad := []string{"", "relative/path", data, filepath.Join(data, "media"), filepath.Dir(data)}
	if runtime.GOOS == "windows" {
		bad = append(bad, `C:\`, os.Getenv("SystemRoot"))
	} else {
		bad = append(bad, "/", "/etc", "/proc/self", "/var/lib/protoflix")
	}
	for _, p := range bad {
		if _, err := NormalizeRoot(p, data); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("NormalizeRoot(%q) = %v, want ErrInvalidPath", p, err)
		}
	}
}

func TestOverlaps(t *testing.T) {
	a := filepath.Join(t.TempDir(), "media")
	cases := []struct {
		x, y string
		want bool
	}{
		{a, a, true},
		{a, filepath.Join(a, "films"), true},
		{filepath.Join(a, "films"), a, true},
		{a + "2", a, false}, // a common prefix is not containment
		{filepath.Join(a, "films"), filepath.Join(a, "series"), false},
	}
	for _, c := range cases {
		if got := Overlaps(c.x, c.y); got != c.want {
			t.Errorf("Overlaps(%q, %q) = %v", c.x, c.y, got)
		}
	}
}

func TestProbeStates(t *testing.T) {
	root, _ := mkRoot(t)
	c := Probe(root)
	if c.State != Online || c.Sampled != 1 {
		t.Fatalf("online root: %+v", c)
	}
	if c := Probe(filepath.Join(root, "missing")); c.State != Unavailable {
		t.Fatalf("missing root: %+v", c)
	}
	if c := Probe(filepath.Join(root, "Dune (2021)", "Dune.mkv")); c.State != Unavailable {
		t.Fatalf("file instead of directory: %+v", c)
	}
	empty := t.TempDir()
	if c := Probe(empty); c.State != Online || c.Sampled != 0 {
		t.Fatalf("empty root: %+v", c)
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		locked := filepath.Join(t.TempDir(), "locked")
		_ = os.Mkdir(locked, 0o000)
		defer os.Chmod(locked, 0o755)
		if c := Probe(locked); c.State != PermissionDenied {
			t.Fatalf("unreadable root: %+v", c)
		}
	}
}
