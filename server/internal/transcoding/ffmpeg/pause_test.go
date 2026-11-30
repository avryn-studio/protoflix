//go:build linux

package ffmpeg

import (
	"context"
	"testing"
	"time"

	"protoflix/server/internal/transcoding"
)

func TestARealRunWaitsAndStopsWhileHeld(t *testing.T) {
	ff, _ := tools(t)
	src := gen(t, ff, "long.mkv", "-f", "lavfi", "-t", "600", "-i", "testsrc2=size=320x240:rate=10", "-c:v", "libx264", "-preset", "ultrafast")
	r, err := Engine{Path: ff}.Start(context.Background(), transcoding.Spec{Root: src, RelPath: "long.mkv", VideoIndex: 0, VideoCodec: "h264", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 160, Height: 120, Bitrate: 200000}}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	for deadline := time.Now().Add(20 * time.Second); r.Position() == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no progress")
		}
	}
	p := r.(transcoding.Pauser)
	p.Pause()
	time.Sleep(1500 * time.Millisecond) // a report in flight arrives
	at := r.Position()
	time.Sleep(1500 * time.Millisecond)
	if r.Position() != at {
		t.Fatalf("worked while held: %v then %v", at, r.Position())
	}
	p.Resume()
	for deadline := time.Now().Add(20 * time.Second); r.Position() == at; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("did not go on")
		}
	}
	// Stopping while held must not hang.
	p.Pause()
	r.Stop()
	select {
	case <-r.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("a held run does not stop")
	}
}
