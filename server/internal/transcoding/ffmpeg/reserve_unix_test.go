//go:build !windows

package ffmpeg

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// fakeReserve is an engine that says "pf_ready" and waits for its command,
// as an FFmpeg with 0102 does.
func fakeReserve(t *testing.T, ready string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho "+ready+"\nexec cat >/dev/null\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func noGate(t *testing.T) {
	t.Cleanup(func() { reserveGate.Store(nil) })
}

// A card without room gets no reserve; one with room gets one, ready, whose
// folder becomes the run's when a conversion takes it.
func TestAReserveWaitsWhereTheCardHasRoom(t *testing.T) {
	noGate(t)
	path, root := fakeReserve(t, "pf_ready"), t.TempDir()
	rs := &reserves{}
	SetReserveGate(func(chain string, bytes int64) bool { return chain != hardwareNVIDIA || bytes > 1<<30 })
	rs.refill(path, root)
	if rs.spare != nil {
		t.Fatal("made on a full card")
	}
	SetReserveGate(func(string, int64) bool { return true })
	rs.refill(path, root)
	r := rs.spare
	if r == nil {
		t.Fatal("none made")
	}
	<-r.ready
	if !r.ok {
		t.Fatal("not ready")
	}
	dir := filepath.Join(root, "session", "1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	SetReserveGate(func(string, int64) bool { return false }) // no next one
	got := rs.take(path, dir, root)
	if got != r || got.cd != dir {
		t.Fatalf("taken: %v, in %q", got == r, got.cd)
	}
	if wd, err := os.Readlink("/proc/" + strconv.Itoa(got.cmd.Process.Pid) + "/cwd"); err == nil && wd != dir {
		t.Fatalf("its folder: %q, not %q", wd, dir)
	}
	got.discard()
}

// A reserve made for a title's page goes back when nothing starts.
func TestAWokenReserveIsGivenBack(t *testing.T) {
	noGate(t)
	saved := reserveLinger
	t.Cleanup(func() { reserveLinger = saved })
	reserveLinger = 200 * time.Millisecond
	path, root := fakeReserve(t, "pf_ready"), t.TempDir()
	rs := &reserves{}
	if !rs.wake(context.Background(), path, root) {
		t.Fatal("no reserve")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		rs.mu.Lock()
		gone := rs.spare == nil
		rs.mu.Unlock()
		// Its folder goes right after it, not at the same instant.
		left, _ := filepath.Glob(filepath.Join(root, ".reserve-*"))
		if gone && len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("given back: %v, its folder: %v", gone, left)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// An engine without -pf_reserve answers nothing: no reserve, ever again.
func TestAnEngineWithoutReservesIsNotAskedAgain(t *testing.T) {
	noGate(t)
	saved := reserveReady
	t.Cleanup(func() { reserveReady = saved })
	reserveReady = 300 * time.Millisecond
	path, root := fakeReserve(t, "Unrecognized option"), t.TempDir()
	rs := &reserves{}
	if rs.wake(context.Background(), path, root) {
		t.Fatal("a reserve from an engine that has none")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		rs.mu.Lock()
		refused := rs.refused
		rs.mu.Unlock()
		if refused {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("asked again")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
