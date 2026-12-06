package transcoding

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// floodPreviews writes sheets without end, as a hostile file could make FFmpeg do.
type floodPreviews struct{}

func (floodPreviews) GeneratePreviews(ctx context.Context, _ PreviewSource, _ PreviewLayout, dir string) error {
	chunk := make([]byte, 4096)
	for i := 1; ; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, sheetName(i)), chunk, 0o600); err != nil {
			return err
		}
		time.Sleep(time.Millisecond)
	}
}

// The room given to previews holds while FFmpeg writes too: work that outgrows it is stopped
// and nothing of it stays (audit V1, 3.6).
func TestPreviewsStopWhenTheyOutgrowTheirRoom(t *testing.T) {
	old := roomCheck
	roomCheck = 20 * time.Millisecond
	defer func() { roomCheck = old }()
	dir := t.TempDir()
	s, err := NewPreviewStore(floodPreviews{}, PreviewOptions{Dir: dir, MaxTotal: 64 << 10})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- s.Generate(context.Background(), PreviewSource{FileID: id.New(), Size: 1, MTime: 1, Width: 1920, Height: 800, DurationMs: 60000})
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrPreviewsFull) {
			t.Fatalf("got %v, want ErrPreviewsFull", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the work went on past its room")
	}
	if n := dirSize(dir); n != 0 {
		t.Fatalf("%d bytes left behind", n)
	}
}
