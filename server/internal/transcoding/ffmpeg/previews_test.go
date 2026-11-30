package ffmpeg

import (
	"context"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

func TestGeneratePreviewsMakesSheetsOfTheRightSize(t *testing.T) {
	ff, _ := tools(t)
	// 120 s with a keyframe every second: 12 images, all on one sheet.
	src := gen(t, ff, "film.mkv", "-f", "lavfi", "-t", "120", "-i", "testsrc2=size=640x360:rate=5",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "5")
	store, err := transcoding.NewPreviewStore(Engine{Path: ff}, transcoding.PreviewOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	fileID := id.New()
	s := transcoding.PreviewSource{FileID: fileID, Size: 1, MTime: 2, Root: src, RelPath: "film.mkv", VideoIndex: 0,
		Width: 640, Height: 360, DurationMs: 120000}
	if store.Settled(s) {
		t.Fatal("settled before anything was made")
	}
	if err := store.Generate(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	l := store.Layout(fileID, 1, 2)
	if l == nil || l.TileWidth != 320 || l.TileHeight != 180 || l.Columns != 10 || l.Rows != 10 || l.IntervalMs != 10000 || l.Frames != 12 || l.Sheets != 1 {
		t.Fatalf("layout: %+v", l)
	}
	path, ok := store.SheetPath(fileID, 1, 2, 1)
	if !ok {
		t.Fatal("no sheet")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, err := jpeg.DecodeConfig(f)
	if err != nil || cfg.Width != 3200 || cfg.Height != 1800 {
		t.Fatalf("sheet: %+v, %v", cfg, err)
	}
	if !store.Settled(s) {
		t.Fatal("not settled once made")
	}
	if _, ok := store.SheetPath(fileID, 1, 2, 2); ok {
		t.Fatal("a sheet that does not exist")
	}
	// The file changed: its previews are not those any more.
	if store.Layout(fileID, 1, 3) != nil {
		t.Fatal("previews of another state of the file")
	}
}

func TestPreviewsOfAnUnreadableFileAreNotAskedAgain(t *testing.T) {
	ff, _ := tools(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.mkv"), []byte("not a film"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := transcoding.NewPreviewStore(Engine{Path: ff}, transcoding.PreviewOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	s := transcoding.PreviewSource{FileID: id.New(), Size: 1, MTime: 2, Root: dir, RelPath: "bad.mkv", Width: 640, Height: 360, DurationMs: 60000}
	if err := store.Generate(context.Background(), s); err == nil {
		t.Fatal("accepted")
	}
	if !store.Settled(s) {
		t.Fatal("asked again")
	}
	if store.Layout(s.FileID, 1, 2) != nil {
		t.Fatal("previews from nothing")
	}
}
