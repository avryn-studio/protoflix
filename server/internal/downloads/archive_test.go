package downloads

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"protoflix/server/internal/jobs"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// entry is one file of a test archive. raw writes it as given, sizes and
// flags included: that is how a hostile archive lies.
type entry struct {
	name   string
	data   []byte
	mode   fs.FileMode
	raw    *zip.FileHeader
	rawFor []byte
}

func makeZip(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		if e.raw != nil {
			fw, err := w.CreateRaw(e.raw)
			if err != nil {
				t.Fatal(err)
			}
			fw.Write(e.rawFor)
			continue
		}
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		fw, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		fw.Write(e.data)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func deflated(t *testing.T, data []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	fw, _ := flate.NewWriter(&b, flate.BestCompression)
	fw.Write(data)
	fw.Close()
	return b.Bytes()
}

func serveBytes(t *testing.T, body []byte) string {
	return serve(t, func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "application/zip")
		rw.Write(body)
	})
}

func (e *env) library() []string {
	e.t.Helper()
	var out []string
	filepath.WalkDir(e.root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != e.root && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir // what the scanner skips: a download in progress
		}
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(e.root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(out)
	return out
}

// incomingFiles lists the incoming folder: nothing may be written elsewhere.
func (e *env) incomingFiles() []string {
	var out []string
	entries, _ := os.ReadDir(e.incoming)
	for _, x := range entries {
		out = append(out, x.Name())
	}
	return out
}

func archivesEnv(t *testing.T) *env {
	e := newEnv(t)
	(&ArchivesModule{S: e.s}).Configure(e.ctx, true, nil)
	return e
}

func TestArchiveModuleOffRefusesAsBefore(t *testing.T) {
	e := newEnv(t)
	d, _ := e.fetch(serveBytes(t, makeZip(t, entry{name: "film.mkv", data: []byte("movie")}))+"/film.zip", 1)
	if d.ErrCode != "not_media" || !strings.Contains(d.ErrMsg, "Archives") {
		t.Fatalf("%+v", d)
	}
	if _, err := os.Stat(e.s.findPart(e.ctx, d)); err != nil {
		t.Fatalf("the archive should stay in the incoming folder: %v", err)
	}
	if got := e.library(); len(got) != 0 {
		t.Fatalf("imported: %v", got)
	}
}

// Only audio and video come out, flattened, never with the archive's paths or
// modes; the archive leaves the incoming folder.
func TestArchiveKeepsOnlyMedia(t *testing.T) {
	e := archivesEnv(t)
	body := makeZip(t,
		entry{name: "Big Buck Bunny/bbb.mkv", data: bytes.Repeat([]byte("v"), 3000)},
		entry{name: "Big Buck Bunny/readme.txt", data: []byte("hello")},
		entry{name: "run.exe", data: []byte("MZ")},
		entry{name: "setup.sh", data: []byte("#!/bin/sh"), mode: 0o755},
		entry{name: "extras/", mode: fs.ModeDir | 0o755},
		entry{name: "a/b/c/second.mkv", data: []byte("second"), mode: 0o777},
	)
	d, err := e.fetch(serveBytes(t, body)+"/bbb.zip", 1)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v, %v", d, err)
	}
	if got := e.library(); !slices.Equal(got, []string{"bbb/bbb.mkv", "second/second.mkv"}) {
		t.Fatalf("library: %v", got)
	}
	if d.ImportDone != 2 || *d.BytesTotal != 3006 || d.BytesDone != 3006 {
		t.Fatalf("counts: %+v", d)
	}
	if left := e.incomingFiles(); len(left) != 0 {
		t.Fatalf("incoming folder: %v", left)
	}
	st, _ := os.Stat(filepath.Join(e.root, "second", "second.mkv"))
	if st.Mode().Perm()&0o111 != 0 {
		t.Fatalf("executable bit kept: %v", st.Mode())
	}
}

func TestArchiveTraps(t *testing.T) {
	zeros := bytes.Repeat([]byte{0}, 20<<20)
	big := deflated(t, bytes.Repeat([]byte("x"), 1<<20))
	stored := []byte("stored movie")
	cases := []struct {
		name    string
		body    func(t *testing.T) []byte
		code    string
		setup   func(e *env)
		keepZip bool
	}{
		{name: "dotdot", code: "archive_unsafe", keepZip: true, body: func(t *testing.T) []byte {
			return makeZip(t, entry{name: "ok.mkv", data: []byte("a")}, entry{name: "../../evil.mkv", data: []byte("b")})
		}},
		{name: "backslash", code: "archive_unsafe", keepZip: true, body: func(t *testing.T) []byte {
			return makeZip(t, entry{name: `..\..\evil.mkv`, data: []byte("b")})
		}},
		{name: "absolute", code: "archive_unsafe", keepZip: true, body: func(t *testing.T) []byte {
			return makeZip(t, entry{name: "/etc/evil.mkv", data: []byte("b")})
		}},
		{name: "drive", code: "archive_unsafe", keepZip: true, body: func(t *testing.T) []byte {
			return makeZip(t, entry{name: `C:\evil.mkv`, data: []byte("b")})
		}},
		{name: "symlink only", code: "not_media", keepZip: true, body: func(t *testing.T) []byte {
			return makeZip(t, entry{name: "link.mkv", data: []byte("/etc/passwd"), mode: fs.ModeSymlink | 0o777})
		}},
		{name: "nothing to keep", code: "not_media", keepZip: true, body: func(t *testing.T) []byte {
			return makeZip(t, entry{name: "virus.exe", data: []byte("MZ")}, entry{name: "inner.zip", data: []byte("PK\x03\x04")})
		}},
		{name: "announced bomb", code: "archive_bomb", keepZip: true, body: func(t *testing.T) []byte {
			return makeZip(t, entry{name: "zeros.mkv", data: zeros})
		}},
		{name: "hidden bomb", code: "archive_bomb", keepZip: true, body: func(t *testing.T) []byte {
			// Announces 10 bytes, inflates to 1 MiB.
			return makeZip(t, entry{raw: &zip.FileHeader{Name: "liar.mkv", Method: zip.Deflate, UncompressedSize64: 10,
				CompressedSize64: uint64(len(big)), CRC32: 1}, rawFor: big})
		}},
		{name: "too many entries", code: "archive_too_many", keepZip: true, body: func(t *testing.T) []byte {
			es := make([]entry, maxArchiveEntries+1)
			for i := range es {
				es[i] = entry{name: fmt.Sprintf("f%05d.txt", i)}
			}
			return makeZip(t, es...)
		}},
		{name: "too many kept", code: "archive_too_many", keepZip: true, body: func(t *testing.T) []byte {
			es := make([]entry, maxArchiveKept+1)
			for i := range es {
				es[i] = entry{name: fmt.Sprintf("e%04d.mkv", i), data: []byte("v")}
			}
			return makeZip(t, es...)
		}},
		{name: "encrypted", code: "archive_encrypted", keepZip: true, body: func(t *testing.T) []byte {
			return makeZip(t, entry{raw: &zip.FileHeader{Name: "secret.mkv", Method: zip.Store, Flags: 0x1,
				UncompressedSize64: uint64(len(stored)), CompressedSize64: uint64(len(stored))}, rawFor: stored})
		}},
		{name: "unknown method", code: "archive_unsupported", keepZip: true, body: func(t *testing.T) []byte {
			return makeZip(t, entry{raw: &zip.FileHeader{Name: "lzma.mkv", Method: 14,
				UncompressedSize64: uint64(len(stored)), CompressedSize64: uint64(len(stored))}, rawFor: stored})
		}},
		{name: "bad crc", code: "archive_corrupt", keepZip: true, body: func(t *testing.T) []byte {
			return makeZip(t, entry{raw: &zip.FileHeader{Name: "crc.mkv", Method: zip.Store, CRC32: 12345,
				UncompressedSize64: uint64(len(stored)), CompressedSize64: uint64(len(stored))}, rawFor: stored})
		}},
		{name: "truncated", code: "archive_corrupt", keepZip: true, body: func(t *testing.T) []byte {
			z := makeZip(t, entry{name: "a.mkv", data: []byte("movie")})
			return append([]byte("PK\x03\x04"), z[len(z)/2:]...)
		}},
		{name: "too large", code: "too_large", setup: func(e *env) { e.s.setLimits(100, 0) }, body: func(t *testing.T) []byte {
			return makeZip(t, entry{name: "a.mkv", data: bytes.Repeat([]byte("v"), 60)}, entry{name: "b.mkv", data: bytes.Repeat([]byte("w"), 60)})
		}},
		{name: "disk full", code: "disk_full", keepZip: true, setup: func(e *env) {
			e.s.setLimits(1<<30, 1<<20)
			e.s.free = func(string) (int64, bool) { return 1<<20 + 2000, true } // the archive fits, its file does not
		}, body: func(t *testing.T) []byte {
			return makeZip(t, entry{name: "a.mkv", data: bytes.Repeat([]byte("v"), 4000)})
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := archivesEnv(t)
			if c.setup != nil {
				c.setup(e)
			}
			d, err := e.fetch(serveBytes(t, c.body(t))+"/trap.zip", 1)
			var je *jobs.JobError
			if d.State != Failed || d.ErrCode != c.code || !errors.As(err, &je) || je.Retryable {
				t.Fatalf("got %s (%s), %v", d.ErrCode, d.ErrMsg, err)
			}
			if got := e.library(); len(got) != 0 && c.code != "archive_unsafe" {
				t.Fatalf("imported: %v", got)
			}
			if got := e.library(); c.code == "archive_unsafe" && len(got) != 0 {
				t.Fatalf("an unsafe archive is refused whole: %v", got)
			}
			if _, err := os.Stat(e.s.extractPath(d.ID)); err == nil {
				t.Fatal("extracted file left behind")
			}
			_, zerr := os.Stat(e.s.findPart(e.ctx, d))
			if c.keepZip != (zerr == nil) {
				t.Fatalf("archive kept: %v, want %v", zerr == nil, c.keepZip)
			}
			// Nothing outside the incoming folder and the library.
			if _, err := os.Stat(filepath.Join(filepath.Dir(e.incoming), "evil.mkv")); err == nil {
				t.Fatal("written outside")
			}
		})
	}
}

// After a stop, the extraction goes on with the next file, without duplicates.
func TestArchiveResumesAfterTheLastImportedFile(t *testing.T) {
	e := archivesEnv(t)
	link := serveBytes(t, makeZip(t, entry{name: "e01.mkv", data: []byte("one")}, entry{name: "e02.mkv", data: []byte("two")}))
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: link + "/s.zip", Library: e.lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	row := e.store.rows[d.ID]
	row.ImportDone = 1 // e01 reached the library before a restart
	e.store.rows[d.ID] = row
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
	if _, err := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 8}, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	if got := e.library(); !slices.Equal(got, []string{"e02/e02.mkv"}) {
		t.Fatalf("library: %v", got)
	}
	if d = e.store.rows[d.ID]; d.State != Completed || d.ImportDone != 2 {
		t.Fatalf("%+v", d)
	}
}

func TestLocalName(t *testing.T) {
	for name, want := range map[string]bool{"a.mkv": true, "a/b.mkv": true, "a..b.mkv": true, "../a.mkv": false, "a/../../b": false,
		`a\..\b`: false, "/a": false, `\a`: false, "C:a": false, "a\x00.mkv": false, "": false} {
		if got := localName(name); got != want {
			t.Errorf("%q: %v", name, got)
		}
	}
}

// whereProbe records the folder each file is analysed in.
type whereProbe struct{ dirs *[]string }

func (w whereProbe) Probe(_ context.Context, root *storage.Root, _ string) (ma.Analysis, error) {
	*w.dirs = append(*w.dirs, root.Path())
	return ma.Analysis{Streams: []ma.Stream{{Kind: ma.Video}}}, nil
}

// A file is taken out beside its library, so that it moves in with a link: the
// incoming folder may be another mount of the same disk. Nothing stays behind.
func TestArchiveIsTakenOutBesideItsLibrary(t *testing.T) {
	e := archivesEnv(t)
	var dirs []string
	e.s.o.Probe = whereProbe{&dirs}
	d, err := e.fetch(serveBytes(t, makeZip(t, entry{name: "a.mkv", data: []byte("one")}, entry{name: "b.mkv", data: []byte("two")}))+"/f.zip", 1)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v, %v", d, err)
	}
	staging := filepath.Join(e.root, stagingDir)
	if len(dirs) != 2 || dirs[0] != staging || dirs[1] != staging {
		t.Fatalf("analysed in %v, want %s", dirs, staging)
	}
	if _, err := os.Stat(staging); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("staging folder left: %v", err)
	}
	if got := e.library(); !slices.Equal(got, []string{"a/a.mkv", "b/b.mkv"}) {
		t.Fatalf("library: %v", got)
	}
}

// A link in place of the staging folder is not followed: the incoming folder is used.
func TestStagingFolderMustBePlain(t *testing.T) {
	e := archivesEnv(t)
	elsewhere := t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(e.root, stagingDir)); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	d, err := e.fetch(serveBytes(t, makeZip(t, entry{name: "a.mkv", data: []byte("one")}))+"/f.zip", 1)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v, %v", d, err)
	}
	if left, _ := os.ReadDir(elsewhere); len(left) != 0 {
		t.Fatalf("written through the link: %v", left)
	}
}
