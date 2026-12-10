package downloads

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// Fuzz targets of the archives the downloads read themselves (audit of a major
// version, docs/security/audit-majeur.md): a ZIP's directory and entries once
// whole, its local headers while it arrives, and the names it gives. The RAR
// side is read by the archives module: modules/archives/rar_fuzz_test.go.
// Run them with sh scripts/fuzz.sh, on the bench laptop.

// fuzzZips are the seeds: real archives, as archive/zip writes them.
func fuzzZips(f *testing.F) {
	plain := func(build func(w *zip.Writer)) []byte {
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		build(w)
		if err := w.Close(); err != nil {
			f.Fatal(err)
		}
		return buf.Bytes()
	}
	f.Add(plain(func(w *zip.Writer) {
		x, _ := w.Create("Album/01 - Titre.flac")
		_, _ = x.Write(bytes.Repeat([]byte("son "), 300))
		y, _ := w.CreateHeader(&zip.FileHeader{Name: "Album/cover.jpg", Method: zip.Store})
		_, _ = y.Write([]byte("jpeg"))
	}))
	f.Add(plain(func(w *zip.Writer) {
		_, _ = w.Create("dossier/")
		x, _ := w.CreateHeader(&zip.FileHeader{Name: "film.mkv", Method: zip.Store})
		_, _ = x.Write(make([]byte, 1000))
	}))
	f.Add(plain(func(*zip.Writer) {}))
	f.Add([]byte("PK\x05\x06" + strings.Repeat("\xff", 18)))
	f.Add([]byte("PK\x03\x04"))
}

func fuzzService() *Service {
	s := &Service{
		log:     slog.New(slog.DiscardHandler),
		o:       Options{IsMedia: func(string) bool { return false }}, // nothing staged: only the reading is under test
		maxFile: 1 << 30,
		now:     time.Now,
	}
	s.privateLibs.Store(id.ID{}, false) // a shared library: no store asked
	return s
}

func fuzzFile(t *testing.T, data []byte) *os.File {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.zip")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// FuzzOpenZip: a whole ZIP, its directory bounded before archive/zip reads it,
// then each entry read. Whatever the bytes, it answers without panic, within
// its bounds, and never gives more of an entry than the entry announced.
func FuzzOpenZip(f *testing.F) {
	fuzzZips(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		s := fuzzService()
		a, err := s.openZip(fuzzFile(t, data), int64(len(data)))
		if err != nil {
			return
		}
		defer a.close()
		if len(a.entries) > maxArchiveEntries {
			t.Fatalf("%d entries kept, above %d", len(a.entries), maxArchiveEntries)
		}
		for _, e := range a.entries {
			if !e.regular || e.encrypted || e.unsupported != "" || e.size > uint64(len(data))*maxArchiveRatio {
				continue // unpack refuses these before reading them
			}
			rc, err := e.open(context.Background())
			if err != nil {
				continue
			}
			n, err := io.Copy(io.Discard, io.LimitReader(rc, int64(e.size)+1))
			rc.Close()
			if err == nil && uint64(n) > e.size {
				t.Fatalf("%q gave %d bytes, announced %d", e.name, n, e.size)
			}
		}
	})
}

// FuzzEarlyZip: a ZIP read header by header as it arrives. It ends, without
// panic, and never goes back in the file: a header that sends it backwards
// would have it read the same entries forever.
func FuzzEarlyZip(f *testing.F) {
	fuzzZips(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		s := fuzzService()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		g := newGrowing(int64(len(data)))
		g.end()
		e := &early{g: g, staged: map[string]stagedFile{}}
		err := s.earlyZip(ctx, e, Download{Name: "a.zip"}, fuzzFile(t, data), int64(len(data)))
		if errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("still reading after 5 s: %v", err)
		}
		if len(e.staged) != 0 {
			t.Fatal("something was staged, though nothing is media")
		}
	})
}

// FuzzLocalName: a name localName lets through stays in its folder, whatever
// its separators.
func FuzzLocalName(f *testing.F) {
	for _, s := range []string{"a/b.mkv", `a\..\..\b`, "/etc/passwd", "C:/x", "a/./b", "..", "a/..", "a\x00b", `\\srv\x`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		if !localName(name) {
			return
		}
		n := path.Clean(strings.ReplaceAll(name, `\`, "/"))
		if n == ".." || strings.HasPrefix(n, "../") || strings.HasPrefix(n, "/") || strings.ContainsRune(n, 0) {
			t.Fatalf("%q kept, it leaves its folder as %q", name, n)
		}
	})
}
