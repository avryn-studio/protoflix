package system

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestReportMeasuresFolders(t *testing.T) {
	data := t.TempDir()
	cache := filepath.Join(data, "cache")
	for p, n := range map[string]int{
		filepath.Join(data, "protoflix.db"):            1000,
		filepath.Join(cache, "artwork", "a.jpg"):       300,
		filepath.Join(cache, "transcode", "s", "0.ts"): 50,
		filepath.Join(data, "downloads", "x.part"):     20,
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := New(Options{DataDir: data, CacheDir: cache, TranscodeDir: filepath.Join(cache, "transcode"),
		DBVersion: func(context.Context) (string, error) { return "3.50.0", nil }})
	r := s.Report(context.Background())
	got := map[string]int64{}
	for _, st := range r.Storage {
		got[st.ID] = st.UsedBytes
	}
	// The data folder does not count the cache, conversions or downloads it contains.
	if got["data"] != 1000 || got["artwork"] != 300 || got["transcode"] != 50 || got["downloads"] != 20 || got["subtitles"] != 0 {
		t.Fatalf("sizes = %v", got)
	}
	if r.Engine.State != "missing" || r.Encoding.Software != "no_engine" || r.Database.Version != "3.50.0" || len(r.Accel) != 0 {
		t.Fatalf("report = %+v", r)
	}
	if r.Storage[0].TotalBytes == nil {
		t.Fatalf("disk space unknown for %s", data)
	}
}
