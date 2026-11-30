package logging

import (
	"bytes"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// crasher is a goroutine of a real process that panics, outside any recover.
func crasher() { panic("boom in a goroutine") }

func TestMain(m *testing.M) {
	if p := os.Getenv("PF_CRASH_FILE"); p != "" {
		if _, err := WatchCrashes(p, slog.New(slog.DiscardHandler)); err != nil {
			os.Exit(3)
		}
		go crasher()
		time.Sleep(10 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestACrashIsLoggedAtTheNextStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crash.log")
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "PF_CRASH_FILE="+path)
	if err := cmd.Run(); err == nil {
		t.Fatal("the helper did not crash")
	}

	rec := NewRecent(0, 0)
	var b bytes.Buffer
	c, err := WatchCrashes(path, New(&b, slog.LevelInfo, rec))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s := rec.Snapshot(slog.LevelError)
	if len(s.Groups) != 1 {
		t.Fatalf("groups: %+v\nlog: %s", s.Groups, b.String())
	}
	g := s.Groups[0]
	if g.Message != "server crashed (previous run)" || g.Samples[0].Attrs["reason"] != "panic: boom in a goroutine" {
		t.Fatalf("group: %+v", g)
	}
	if !strings.Contains(g.Source, "logging.crasher (logging/crash_test.go:") {
		t.Fatalf("crash site = %q", g.Source)
	}
	// Read once: the next start does not log it again.
	c.Close()
	rec2 := NewRecent(0, 0)
	c2, err := WatchCrashes(path, New(&bytes.Buffer{}, slog.LevelInfo, rec2))
	if err != nil {
		t.Fatal(err)
	}
	c2.Close()
	if n := len(rec2.Snapshot(slog.LevelError).Groups); n != 0 {
		t.Fatalf("logged twice: %d", n)
	}
}
