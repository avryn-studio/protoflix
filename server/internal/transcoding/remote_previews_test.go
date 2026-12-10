package transcoding

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
)

// jpegPreviews writes sheets that start as JPEG files do.
type jpegPreviews struct {
	sheets int
	bad    map[string]bool // RelPath → unreadable
}

func (f jpegPreviews) GeneratePreviews(_ context.Context, src PreviewSource, _ PreviewLayout, dir string) error {
	if f.bad[src.RelPath] {
		return ErrUnreadable
	}
	for i := 1; i <= f.sheets; i++ {
		if err := os.WriteFile(filepath.Join(dir, sheetName(i)), []byte("\xFF\xD8\xFFsheet of "+src.RelPath), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// A 25-minute file: 150 frames, two sheets.
func film(rel string) PreviewSource {
	return PreviewSource{FileID: id.New(), Size: 1000, MTime: 7, Root: "/srv/films", RelPath: rel, Width: 1920, Height: 1080, DurationMs: 25 * 60_000}
}

// A worker makes the sheets in its own folder and the coordinator keeps them,
// once checked; an unreadable file is marked there (ADR 0020, step 3c).
func TestRemotePreviewsReachTheCoordinator(t *testing.T) {
	coord, err := NewPreviewStore(jpegPreviews{}, PreviewOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	mine, err := NewPreviewStore(jpegPreviews{sheets: 2, bad: map[string]bool{"b.mkv": true}}, PreviewOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	a, b := film("a.mkv"), film("b.mkv")
	job := id.New()
	var sent string
	upload := func(_ context.Context, j id.ID, path string) error {
		if j != job {
			t.Errorf("sent for %v", j)
		}
		data, err := os.ReadFile(path)
		sent = filepath.Join(t.TempDir(), "up")
		_ = os.WriteFile(sent, data, 0o600)
		return err
	}
	byID := map[id.ID]PreviewSource{a.FileID: a, b.FileID: b}
	call := func(_ context.Context, _ id.ID, op string, in, out any) error {
		var res any
		switch op {
		case "next":
			res = RemotePreviewsNext{Files: []PreviewSource{a, b}, Skipped: 1}
		case "sheets":
			if err := coord.Install(byID[in.(RemotePreviewFile).FileID], sent); err != nil {
				return err
			}
			res = RemotePreviewsAnswer{}
		case "failed":
			if err := coord.MarkFailed(byID[in.(RemotePreviewFile).FileID]); err != nil {
				return err
			}
			res = RemotePreviewsAnswer{}
		}
		raw, _ := json.Marshal(res)
		return json.Unmarshal(raw, out)
	}
	work := t.TempDir()
	h := RemotePreviewsHandler(mine, func(r string) (string, bool) { return "/mnt/films", r == "/srv/films" }, work, upload, call)
	payload, _ := json.Marshal(RemotePreviewsJob{SourceID: "src", Root: "/srv/films"})
	raw, err := h(context.Background(), jobs.Lease{JobID: job, Payload: payload}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var r RemotePreviewsResult
	_ = json.Unmarshal(raw, &r)
	if r.Made != 1 || r.Failed != 1 || r.Skipped != 1 {
		t.Fatalf("result %+v", r)
	}
	l := coord.Layout(a.FileID, a.Size, a.MTime)
	if l == nil || l.Sheets != 2 || l.Frames != 150 {
		t.Fatalf("layout %+v", l)
	}
	if p, ok := coord.SheetPath(a.FileID, a.Size, a.MTime, 2); !ok {
		t.Fatal("sheet 2 missing")
	} else if data, _ := os.ReadFile(p); string(data) != "\xFF\xD8\xFFsheet of a.mkv" {
		t.Fatalf("sheet holds %q", data)
	}
	if !coord.Settled(b) || coord.Layout(b.FileID, b.Size, b.MTime) != nil {
		t.Fatal("the unreadable file is not marked")
	}
	// Nothing stays on the worker.
	for _, d := range []string{mine.o.Dir, work} {
		if left, _ := os.ReadDir(d); len(left) != 0 {
			t.Fatalf("left in %s: %v", d, left)
		}
	}
}

// What is not previews of this file is refused, and nothing is kept.
func TestInstallRefusesWhatIsNotPreviews(t *testing.T) {
	src := film("a.mkv")
	manifest := func(l PreviewLayout) []byte { b, _ := json.Marshal(l); return b }
	good := layoutOf(src)
	good.Sheets = 2
	jpeg := []byte("\xFF\xD8\xFFx")
	for name, entries := range map[string][][2]any{
		"escape":       {{previewManifest, manifest(good)}, {"sheet001.jpg", jpeg}, {"../sheet002.jpg", jpeg}},
		"other name":   {{previewManifest, manifest(good)}, {"sheet001.jpg", jpeg}, {"sheet002.jpg", jpeg}, {"run.sh", jpeg}},
		"not a jpeg":   {{previewManifest, manifest(good)}, {"sheet001.jpg", jpeg}, {"sheet002.jpg", []byte("<html>")}},
		"sheet absent": {{previewManifest, manifest(good)}, {"sheet001.jpg", jpeg}, {"sheet003.jpg", jpeg}},
		"no manifest":  {{"sheet001.jpg", jpeg}, {"sheet002.jpg", jpeg}},
		"wider tiles": {{previewManifest, manifest(PreviewLayout{IntervalMs: good.IntervalMs, TileWidth: 4000, TileHeight: good.TileHeight,
			Columns: good.Columns, Rows: good.Rows, Frames: good.Frames, Sheets: 2})}, {"sheet001.jpg", jpeg}, {"sheet002.jpg", jpeg}},
		"too many sheets": {{previewManifest, manifest(PreviewLayout{IntervalMs: good.IntervalMs, TileWidth: good.TileWidth, TileHeight: good.TileHeight,
			Columns: good.Columns, Rows: good.Rows, Frames: good.Frames, Sheets: 3})}, {"sheet001.jpg", jpeg}, {"sheet002.jpg", jpeg}, {"sheet003.jpg", jpeg}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			s, err := NewPreviewStore(jpegPreviews{}, PreviewOptions{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			packed := filepath.Join(t.TempDir(), "p.tar")
			f, _ := os.Create(packed)
			tw := tar.NewWriter(f)
			for _, e := range entries {
				b := e[1].([]byte)
				_ = tw.WriteHeader(&tar.Header{Name: e[0].(string), Mode: 0o600, Size: int64(len(b)), Typeflag: tar.TypeReg})
				_, _ = tw.Write(b)
			}
			_ = tw.Close()
			_ = f.Close()
			if err := s.Install(src, packed); !errors.Is(err, ErrBadPreviews) {
				t.Fatalf("installed: %v", err)
			}
			if left, _ := os.ReadDir(dir); len(left) != 0 || s.Layout(src.FileID, src.Size, src.MTime) != nil {
				t.Fatalf("kept %v", left)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "sheet002.jpg")); err == nil {
				t.Fatal("written outside")
			}
		})
	}
}
