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

func TestPreviewTonesTryOursFirst(t *testing.T) {
	pq := previewTones(transcoding.PreviewSource{ToneMap: true})
	if len(pq) != 3 || pq[0] != "tonemap_protoflix" || pq[1] != toneMapChain || pq[2] != "" {
		t.Fatalf("PQ: %q", pq)
	}
	if hlg := previewTones(transcoding.PreviewSource{ToneMap: true, HLG: true}); len(hlg) != 3 || hlg[0] != "tonemap_protoflix=trc=hlg" {
		t.Fatalf("HLG: %q", hlg)
	}
	// Without its reshaping, profile 5 has wrong colours: no other try.
	if dv := previewTones(transcoding.PreviewSource{ToneMap: true, DoVi: true}); len(dv) != 1 || dv[0] != "tonemap_protoflix=trc=dovi" {
		t.Fatalf("Dolby Vision: %q", dv)
	}
	if sdr := previewTones(transcoding.PreviewSource{}); len(sdr) != 1 || sdr[0] != "" {
		t.Fatalf("SDR: %q", sdr)
	}
}

func TestPreviewsOfHDRAreMappedAtTheTileSize(t *testing.T) {
	ff, _ := tools(t)
	src := gen(t, ff, "hdr.mkv", "-f", "lavfi", "-t", "30", "-i", "testsrc2=size=1920x800:rate=5",
		"-vf", "format=yuv420p10le,setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc",
		"-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error:keyint=5", "-pix_fmt", "yuv420p10le")
	dir := t.TempDir()
	l := transcoding.PreviewLayout{IntervalMs: 10000, TileWidth: 320, TileHeight: 132, Columns: 10, Rows: 10, Frames: 3}
	e := Engine{Path: ff}
	if err := e.GeneratePreviews(context.Background(), transcoding.PreviewSource{Root: src, RelPath: "hdr.mkv", ToneMap: true, Width: 1920, Height: 800}, l, dir); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dir, "sheet001.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if cfg, err := jpeg.DecodeConfig(f); err != nil || cfg.Width != 3200 || cfg.Height != 1320 {
		t.Fatalf("sheet: %+v, %v", cfg, err)
	}
}
