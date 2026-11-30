package livetv

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A real channel through the server's FFmpeg arguments, with the encoder
// found on this machine. Run where the hardware and the box are:
//
//	PROTOFLIX_LIVE_FFMPEG=<ffmpeg> PROTOFLIX_LIVE_URL=<rtsp channel> go test -run TestLiveChannelHere
//
// The ffprobe beside that ffmpeg reads the segments back.
func TestLiveChannelHere(t *testing.T) {
	ff, src := os.Getenv("PROTOFLIX_LIVE_FFMPEG"), os.Getenv("PROTOFLIX_LIVE_URL")
	if ff == "" || src == "" {
		t.Skip("PROTOFLIX_LIVE_FFMPEG and PROTOFLIX_LIVE_URL not set")
	}
	enc := DetectEncoder(context.Background(), ff)
	t.Logf("encoder: %s", enc)
	if want := os.Getenv("PROTOFLIX_LIVE_ENCODER"); want != "" && enc != want {
		t.Fatalf("encoder %s, want %s", enc, want)
	}
	args, err := FFmpegArgs(StreamSpec{InputURL: src, Encoder: enc})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ff, args...)
	cmd.Dir = dir
	out, _ := cmd.CombinedOutput() // stopped by the timeout
	segs, _ := filepath.Glob(filepath.Join(dir, "seg*.ts"))
	if len(segs) < 5 {
		t.Fatalf("%d segments in 20 s: %s", len(segs), tail(out))
	}
	probe := filepath.Join(filepath.Dir(ff), "ffprobe")
	// The one before last: complete. Its picture must be readable on its own.
	seg := filepath.Join(dir, "seg"+strconv.Itoa(len(segs)-2)+".ts")
	info, err := exec.Command(probe, "-v", "error", "-select_streams", "v", "-show_entries", "stream=codec_name,width,height,field_order,display_aspect_ratio",
		"-of", "csv=p=0", seg).Output()
	if err != nil || !strings.HasPrefix(string(info), "h264,") || strings.Contains(string(info), ",0,0") || !strings.Contains(string(info), "progressive") ||
		(strings.Contains(string(info), ",1080,") && !strings.Contains(string(info), "1920,1080") && !strings.Contains(string(info), "16:9")) {
		t.Fatalf("segment %s: %q %v", seg, info, err)
	}
	t.Logf("%d segments, %s", len(segs), strings.TrimSpace(string(info)))
}

func tail(b []byte) string {
	if len(b) > 600 {
		b = b[len(b)-600:]
	}
	return string(b)
}
