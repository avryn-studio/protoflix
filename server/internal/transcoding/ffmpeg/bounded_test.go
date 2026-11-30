package ffmpeg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/transcoding"
)

// An engine that writes without end is stopped at the cap, and the caller is
// told it failed, not that it was cancelled: the markers job goes on with the
// next file (audit V1, zone 12.2).
func TestEngineOutputIsBounded(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands for the engine")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "in.mkv"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	engine := filepath.Join(t.TempDir(), "ffmpeg")
	script := "#!/bin/sh\ncase \"$*\" in *-version*) echo 'ffmpeg version 7.1'; exit 0;; esac\nexec yes 00:00:01,000\n"
	if err := os.WriteFile(engine, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	e := Engine{Path: engine}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, err := e.SubtitleCues(ctx, dir, "in.mkv", 2, time.Minute)
	if !errors.Is(err, transcoding.ErrFailed) || !strings.Contains(err.Error(), "past") {
		t.Errorf("cues: %v", err)
	}
	_, err = e.AudioFingerprint(ctx, dir, "in.mkv", 1, 0, time.Minute)
	if !errors.Is(err, transcoding.ErrFailed) || !strings.Contains(err.Error(), "past") {
		t.Errorf("fingerprint: %v", err)
	}
}

func TestEngineDeadlineIsNotACancellation(t *testing.T) {
	run, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-run.Done()
	o := cappedOutput{max: 4}
	err := o.exceeded(run, time.Nanosecond)
	if !errors.Is(err, transcoding.ErrFailed) || errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("deadline: %v", err)
	}
	if n, err := o.Write([]byte("12345")); n != 0 || err == nil || !o.over {
		t.Errorf("write past the cap: %d %v", n, err)
	}
	if engineDeadline(10*time.Minute) != 12*time.Minute {
		t.Error("deadline")
	}
}
