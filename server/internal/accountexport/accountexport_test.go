package accountexport

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

func TestAnArchiveIsMadeKeptAndForgotten(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	files := filepath.Join(base, "private")
	if err := os.MkdirAll(filepath.Join(files, "Photos"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(files, "Photos", "plage.jpg"), []byte("JPEG"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "elsewhere"), []byte("NOT THEIRS"), 0o600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(base, "elsewhere"), filepath.Join(files, "lien")); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	acc := id.New()
	s, err := New(Options{Dir: filepath.Join(base, "exports"), Version: "1.2.0", Now: func() time.Time { return now },
		Rows: func(_ context.Context, a id.ID) (map[string][]map[string]any, error) {
			return map[string][]map[string]any{"accounts": {{"email": "a@x.test"}}}, nil
		},
		Files: func(id.ID) string { return files }})
	if err != nil {
		t.Fatal(err)
	}
	if st := s.Status(acc); st.State != "none" {
		t.Fatalf("before: %+v", st)
	}
	if _, err := s.Start(ctx, acc); err != nil {
		t.Fatal(err)
	}
	var st State
	for range 200 {
		if st = s.Status(acc); st.State != "preparing" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st.State != "ready" {
		t.Fatalf("after: %+v", st)
	}
	// Another account sees none of it.
	if _, _, err := s.Open(id.New()); err != ErrNotReady {
		t.Fatalf("another account: %v", err)
	}
	f, st, err := s.Open(acc)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(f, st.Size)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range z.File {
		r, _ := e.Open()
		b, _ := io.ReadAll(r)
		got[e.Name] = string(b)
	}
	f.Close()
	if !strings.Contains(got["data.json"], "a@x.test") || got["files/Photos/plage.jpg"] != "JPEG" || got["LISEZMOI.txt"] == "" {
		t.Fatalf("archive: %v", keys(got))
	}
	for name, b := range got {
		if strings.Contains(b, "NOT THEIRS") {
			t.Fatalf("%s: a link led out of the private space", name)
		}
	}
	// A week later, gone.
	now = now.Add(Keep + time.Hour)
	if err := os.Chtimes(s.file(acc), now.Add(-Keep-time.Minute), now.Add(-Keep-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n := s.Purge(); n != 1 {
		t.Fatalf("purged %d", n)
	}
	if st := s.Status(acc); st.State != "none" {
		t.Fatalf("after a week: %+v", st)
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
