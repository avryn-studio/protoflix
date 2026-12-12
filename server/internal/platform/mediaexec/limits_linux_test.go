package mediaexec

import (
	"os/exec"
	"slices"
	"strconv"
	"testing"
)

// Every confined engine is bounded in memory and file size, the launcher
// applying them (sandbox.Policy.MemoryMiB, FileMiB); not in memory with CUDA.
func TestConfinedEnginesAreBounded(t *testing.T) {
	scratch := t.TempDir()
	current.Store(&config{launcher: "/opt/protoflix", scratch: scratch})
	t.Cleanup(func() { current.Store(nil) })
	value := func(args []string, name string) uint64 {
		i := slices.Index(args, name)
		if i < 0 || i > slices.Index(args, "--") {
			return 0
		}
		v, _ := strconv.ParseUint(args[i+1], 10, 64)
		return v
	}
	c := exec.Command("/bin/sh", "-c", "true")
	Confine(c, false)
	if v := value(c.Args, "--mem"); v < minEngineMemoryMiB {
		t.Errorf("memory %d MiB: %v", v, c.Args)
	}
	if v := value(c.Args, "--fsize"); v < minEngineFileMiB {
		t.Errorf("file size %d MiB: %v", v, c.Args)
	}
	current.Store(&config{launcher: "/opt/protoflix", scratch: scratch, ownProc: true})
	c = exec.Command("/bin/sh", "-c", "true")
	Confine(c, false)
	if value(c.Args, "--mem") != 0 || value(c.Args, "--fsize") == 0 {
		t.Errorf("CUDA: %v", c.Args)
	}
}

// Only the conversion that decodes AV1 through p6-av1d may open its socket.
func TestOnlyTheDaemonDecoderGetsItsSocket(t *testing.T) {
	old := current.Load()
	t.Cleanup(func() { current.Store(old) })
	current.Store(&config{launcher: "/opt/protoflix", scratch: t.TempDir()})
	for decoder, want := range map[string]bool{"av1_bigocean": true, "libdav1d": false, "hevc_v4l2m2m": false} {
		c := exec.Command("/bin/sh", "-c:v", decoder, "-i", "film.mkv")
		Confine(c, false)
		if got := slices.Contains(c.Args, "--unix-packets"); got != want {
			t.Errorf("%s: %v", decoder, c.Args)
		}
	}
}
