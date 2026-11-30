package transcoding

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"protoflix/server/internal/platform/id"
)

type fakePreviews struct {
	sheets int
	err    error
	runs   int
}

func (f *fakePreviews) GeneratePreviews(_ context.Context, _ PreviewSource, _ PreviewLayout, dir string) error {
	f.runs++
	if f.err != nil {
		return f.err
	}
	for i := 1; i <= f.sheets; i++ {
		if err := os.WriteFile(filepath.Join(dir, sheetName(i)), []byte("0123456789"), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func TestPreviewStoreKeepsWhatIsFinishedAndWithinItsRoom(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "left"+partSuffix), 0o700); err != nil {
		t.Fatal(err)
	}
	g := &fakePreviews{sheets: 2}
	s, err := NewPreviewStore(g, PreviewOptions{Dir: dir, MaxTotal: 15})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "left"+partSuffix)); err == nil {
		t.Fatal("unfinished work left behind")
	}
	ctx := context.Background()
	a := PreviewSource{FileID: id.New(), Size: 1, MTime: 1, Width: 1920, Height: 800, DurationMs: 61000}
	if err := s.Generate(ctx, a); err != nil {
		t.Fatal(err)
	}
	l := s.Layout(a.FileID, 1, 1)
	// 320 × 800/1920 = 133, made even; 61 s is 7 images, the last one partly.
	if l == nil || l.TileHeight != 132 || l.Frames != 7 || l.Sheets != 2 {
		t.Fatalf("layout: %+v", l)
	}

	// Past the room given: nothing new, and what exists stays.
	b := PreviewSource{FileID: id.New(), Size: 1, MTime: 1, Width: 16, Height: 9, DurationMs: 60000}
	if err := s.Generate(ctx, b); !errors.Is(err, ErrPreviewsFull) {
		t.Fatalf("full: %v", err)
	}
	if s.Layout(a.FileID, 1, 1) == nil {
		t.Fatal("previews lost")
	}

	// A failure that may pass is asked again; a file that cannot is not.
	s.o.MaxTotal = 1 << 20
	g.err = ErrStart
	if err := s.Generate(ctx, b); err == nil || s.Settled(b) {
		t.Fatalf("temporary failure: %v, settled %v", err, s.Settled(b))
	}
	g.err = ErrUnreadable
	if err := s.Generate(ctx, b); err == nil || !s.Settled(b) {
		t.Fatalf("unreadable: %v, settled %v", err, s.Settled(b))
	}

	// Only what still has a file stays.
	if err := s.Purge(map[string]bool{PreviewKey(a.FileID, 1, 1): true}); err != nil {
		t.Fatal(err)
	}
	if s.Layout(a.FileID, 1, 1) == nil || s.Settled(b) {
		t.Fatal("purge")
	}
	if err := s.Purge(map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	if s.Layout(a.FileID, 1, 1) != nil {
		t.Fatal("kept without a file")
	}
}
