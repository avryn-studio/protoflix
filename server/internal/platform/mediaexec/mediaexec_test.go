package mediaexec

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestConfine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("container_windows_test.go: other options, and rights set on the program's folder")
	}
	self, err := filepath.Abs("mediaexec_test.go")
	if err != nil {
		t.Fatal(err)
	}
	program, err := filepath.EvalSymlinks(self)
	if err != nil {
		t.Fatal(err)
	}
	build := func() *exec.Cmd {
		c := exec.Command(program, "-i", "fd:", "out.m3u8")
		return c
	}

	t.Run("not configured", func(t *testing.T) {
		current.Store(nil)
		c := build()
		before := slices.Clone(c.Args)
		Confine(c, false)
		if c.Path != program || !slices.Equal(c.Args, before) {
			t.Errorf("changed: %s %v", c.Path, c.Args)
		}
	})

	scratch := t.TempDir()
	current.Store(&config{launcher: "/opt/protoflix", scratch: scratch, readOnly: []string{"/usr"}, devices: []string{"/dev/dri"}})
	t.Cleanup(func() { current.Store(nil) })
	at := func(args []string, name string) string {
		i := slices.Index(args, name)
		if i < 0 || i+1 >= len(args) {
			return ""
		}
		return args[i+1]
	}

	t.Run("a conversion writes in its folder", func(t *testing.T) {
		c := build()
		dir := t.TempDir()
		c.Dir = dir
		Confine(c, false)
		if c.Path != "/opt/protoflix" || c.Args[0] != "/opt/protoflix" || c.Args[1] != "module-exec" {
			t.Fatalf("%s %v", c.Path, c.Args)
		}
		if at(c.Args, "--data") != dir || at(c.Args, "--exec-dir") != filepath.Dir(program) || at(c.Args, "--ro") != "/usr" || at(c.Args, "--dev") != "/dev/dri" {
			t.Errorf("%v", c.Args)
		}
		if slices.Contains(c.Args, "--net") {
			t.Error("a file has no use for the network")
		}
		sep := slices.Index(c.Args, "--")
		if sep < 0 || !slices.Equal(c.Args[sep+1:], []string{program, "-i", "fd:", "out.m3u8"}) {
			t.Errorf("after the separator: %v", c.Args)
		}
	})

	t.Run("without a folder it gets an empty one", func(t *testing.T) {
		c := build()
		Confine(c, false)
		if at(c.Args, "--data") != scratch {
			t.Errorf("%v", c.Args)
		}
	})

	t.Run("a TV channel may use the network", func(t *testing.T) {
		c := build()
		Confine(c, true)
		if !slices.Contains(c.Args, "--net") {
			t.Errorf("%v", c.Args)
		}
	})

	t.Run("a bundled FFmpeg reads its libraries", func(t *testing.T) {
		root := t.TempDir()
		for _, d := range []string{"bin", "lib"} {
			if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		ffmpeg := filepath.Join(root, "bin", "ffmpeg")
		if err := os.WriteFile(ffmpeg, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		ffmpeg, _ = filepath.EvalSymlinks(ffmpeg)
		c := exec.Command(ffmpeg, "-version")
		Confine(c, false)
		lib := filepath.Join(filepath.Dir(filepath.Dir(ffmpeg)), "lib")
		sep := slices.Index(c.Args, "--")
		found := false
		for i, a := range c.Args[:sep] {
			found = found || (a == "--ro" && c.Args[i+1] == lib)
		}
		if !found {
			t.Errorf("%s is not readable: %v", lib, c.Args)
		}
		// A program with no lib beside its folder opens nothing more.
		c = build()
		Confine(c, false)
		if n := strings.Count(strings.Join(c.Args[:slices.Index(c.Args, "--")], " "), "--ro"); n != 1 {
			t.Errorf("%d read-only paths: %v", n, c.Args)
		}
	})

	t.Run("an option from the file stays after the separator", func(t *testing.T) {
		c := exec.Command(program, "--net", "--ro", "/")
		Confine(c, false)
		if slices.Index(c.Args, "--net") < slices.Index(c.Args, "--") {
			t.Errorf("%v", c.Args)
		}
	})
}
