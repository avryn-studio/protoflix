//go:build linux

package ffmpeg

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/yield"
)

// ADR 0068: a background engine keeps its place, stopped, while someone
// watches from outside, then goes on; told to end while stopped, it ends.
func TestABackgroundEngineWaitsForWhatIsWatched(t *testing.T) {
	ff, _ := tools(t)
	state := func(cmd *exec.Cmd) string {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", cmd.Process.Pid))
		if err != nil {
			return "gone"
		}
		return strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))[0]
	}
	wait := func(cmd *exec.Cmd, stopped bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); (state(cmd) == "T") != stopped; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("stopped wanted %v, state %s", stopped, state(cmd))
			}
		}
	}
	on := yield.New(yield.Options{})
	ctx, cancel := context.WithCancel(yield.WithGate(context.Background(), on.Heavy()))
	defer cancel()
	cmd := exec.CommandContext(ctx, ff, "-nostdin", "-loglevel", "error", "-re", "-f", "lavfi", "-i", "testsrc2=size=64x64:rate=5", "-f", "null", "-")
	setProcessOptions(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := giveWay(ctx, cmd)
	wait(cmd, false)
	film := yield.Watch{ID: [16]byte{1}, Remote: true}
	on.Begin(film)
	wait(cmd, true)
	on.End(film.ID)
	wait(cmd, false)
	on.Begin(film)
	wait(cmd, true)
	cancel()
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("a held engine does not end")
	}
	stop()
}
