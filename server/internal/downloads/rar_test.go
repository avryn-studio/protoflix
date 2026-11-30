package downloads

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"protoflix/server/internal/downloads/archivewire"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/protocol"
)

// rarEntryOf is one file the fake module says a RAR holds. It may lie: size
// is what it announces, data what it gives.
type rarEntryOf struct {
	name      string
	data      []byte
	size      int64 // announced; len(data) when -1
	regular   bool
	encrypted bool
}

// fakeRar stands for the archives module, hostile when a test wants it. It
// reads the archive through the server, as the real one does.
type fakeRar struct {
	mu       sync.Mutex
	entries  []rarEntryOf
	served   map[string]protocol.Handler
	listErr  error
	readErr  error
	pages    func(from int) archivewire.ListResult // replaces the list
	extra    int                                   // bytes more than asked, in each answer
	empty    bool                                  // neither bytes nor an end
	closed   []string
	readRefs []string
}

func (f *fakeRar) Manifest() modules.Manifest {
	return modules.Manifest{ID: archivewire.ModuleID, Name: "Archives RAR"}
}
func (f *fakeRar) Configure(context.Context, bool, map[string]any) {}
func (f *fakeRar) Check(context.Context) error                     { return nil }
func (f *fakeRar) Unavailable() string                             { return "" }
func (f *fakeRar) Purge(context.Context) error                     { return nil }
func (f *fakeRar) Close()                                          {}
func (f *fakeRar) Serve(method string, h protocol.Handler) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.served == nil {
		f.served = map[string]protocol.Handler{}
	}
	f.served[method] = h
}

// source asks the server for bytes of the archive, as the module would.
func (f *fakeRar) source(ctx context.Context, ref string, off int64, n int) ([]byte, error) {
	params, _ := json.Marshal(archivewire.SourceRequest{Ref: ref, Offset: off, Length: n})
	f.mu.Lock()
	h := f.served[archivewire.MethodSource]
	f.mu.Unlock()
	out, err := h(ctx, archivewire.MethodSource, params)
	if err != nil {
		return nil, err
	}
	return out.(archivewire.SourceResult).Data, nil
}

func (f *fakeRar) Call(ctx context.Context, method string, params, result any) error {
	switch method {
	case archivewire.MethodList:
		in := params.(archivewire.ListRequest)
		head, err := f.source(ctx, in.Ref, 0, 7)
		if err != nil {
			return err
		}
		if !bytes.HasPrefix(head, []byte("Rar!")) {
			return &protocol.Error{Code: archivewire.CodeCorrupt, Message: "not a RAR"}
		}
		if f.listErr != nil {
			return f.listErr
		}
		res := result.(*archivewire.ListResult)
		if f.pages != nil {
			*res = f.pages(in.From)
			return nil
		}
		end := min(in.From+archivewire.PageSize, len(f.entries))
		for i := in.From; i < end; i++ {
			e := f.entries[i]
			size := e.size
			if size == -1 {
				size = int64(len(e.data))
			}
			res.Entries = append(res.Entries, archivewire.Entry{Index: i, Name: e.name, Size: size, Regular: e.regular, Encrypted: e.encrypted})
		}
		res.More = end < len(f.entries)
		return nil
	case archivewire.MethodRead:
		in := params.(archivewire.ReadRequest)
		f.mu.Lock()
		f.readRefs = append(f.readRefs, in.Ref)
		f.mu.Unlock()
		if f.readErr != nil {
			return f.readErr
		}
		res := result.(*archivewire.ReadResult)
		if f.empty {
			return nil
		}
		data := f.entries[in.Index].data
		end := min(in.Offset+int64(in.Max)+int64(f.extra), int64(len(data)))
		res.Data, res.EOF = data[in.Offset:end], end == int64(len(data))
		return nil
	case archivewire.MethodClose:
		f.mu.Lock()
		f.closed = append(f.closed, params.(archivewire.Archive).Ref)
		f.mu.Unlock()
		return nil
	}
	return errors.New("unknown call")
}

// rarBody is what arrives: a RAR's mark, then enough bytes for the ratio.
func rarBody() []byte {
	return append([]byte("Rar!\x1a\x07\x01\x00"), bytes.Repeat([]byte{0}, 4096)...)
}

func rarEnv(t *testing.T, f *fakeRar) *env {
	e := archivesEnv(t)
	(&RarModule{ArchiveProgram: f, S: e.s}).Configure(e.ctx, true, nil)
	return e
}

func plain(name, data string) rarEntryOf {
	return rarEntryOf{name: name, data: []byte(data), size: -1, regular: true}
}

// The real case: an album in a RAR whose name says nothing but a site's, filed
// Artist/Album by its tags (ADR 0036, §3 bis).
func TestRarAlbumIsFiledByItsTags(t *testing.T) {
	e, music, scanned := musicEnv(t)
	f := &fakeRar{entries: []rarEntryOf{
		{name: "Lova - Wawacity", regular: false},
		plain("Lova - Wawacity/01 - Intro.flac", "album_artist=Lova;artist=Lova;album=Wawacity"),
		plain("Lova - Wawacity/02 - Titre.flac", "artist=Lova feat. Niska;album=Wawacity"),
		{name: "Lova - Wawacity/lien.flac", data: []byte("/etc/passwd"), size: -1, regular: false},
		plain("Lova - Wawacity/Wawacity.top.url", "[InternetShortcut]"),
	}}
	(&RarModule{ArchiveProgram: f, S: e.s}).Configure(e.ctx, true, nil)
	d := e.addAuto(serveBytes(t, rarBody()) + "/Lova-Wawacity.top.rar")
	if d.State != Completed || d.Library != music.ID {
		t.Fatalf("%+v", d)
	}
	root := music.Sources[0].Root
	want := []string{"Lova/Wawacity/01 - Intro.flac", "Lova/Wawacity/02 - Titre.flac"}
	if got := files(t, root); !slices.Equal(got, want) {
		t.Fatalf("music: %v", got)
	}
	if d.ImportDone != 2 || d.MusicArtist != "Lova" || d.MusicAlbum != "Wawacity" {
		t.Fatalf("%+v", d)
	}
	if !slices.Contains(*scanned, root) {
		t.Fatalf("not scanned: %v", *scanned)
	}
	if left := e.incomingFiles(); len(left) != 0 {
		t.Fatalf("incoming folder: %v", left)
	}
	// The module may no longer read anything, and was told so.
	n := 0
	e.s.sources.Range(func(any, any) bool { n++; return true })
	if n != 0 || len(f.closed) != 1 {
		t.Fatalf("sources left: %d, closed: %v", n, f.closed)
	}
}

func TestRarNeedsItsModules(t *testing.T) {
	e := newEnv(t)
	d, _ := e.fetch(serveBytes(t, rarBody())+"/a.rar", 1)
	if d.ErrCode != "not_media" || !strings.Contains(d.ErrMsg, "Archives RAR") {
		t.Fatalf("archives off: %+v", d)
	}
	e = archivesEnv(t)
	d, _ = e.fetch(serveBytes(t, rarBody())+"/a.rar", 1)
	if d.ErrCode != "archive_unsupported" || !strings.Contains(d.ErrMsg, "Archives RAR") {
		t.Fatalf("RAR module missing: %+v", d)
	}
	if _, err := os.Stat(e.s.findPart(e.ctx, d)); err != nil {
		t.Fatalf("the archive should stay: %v", err)
	}
}

// Whatever the module says, the server holds to its own bounds.
func TestRarHostileModule(t *testing.T) {
	film := plain("film.mkv", "movie bytes")
	cases := []struct {
		name string
		f    *fakeRar
		code string
	}{
		{"dotdot", &fakeRar{entries: []rarEntryOf{film, plain("../../evil.mkv", "x")}}, "archive_unsafe"},
		{"absolute", &fakeRar{entries: []rarEntryOf{plain("/etc/evil.mkv", "x")}}, "archive_unsafe"},
		{"drive", &fakeRar{entries: []rarEntryOf{plain(`C:\evil.mkv`, "x")}}, "archive_unsafe"},
		{"link only", &fakeRar{entries: []rarEntryOf{{name: "link.mkv", data: []byte("/etc/passwd"), size: -1}}}, "not_media"},
		{"nothing to keep", &fakeRar{entries: []rarEntryOf{plain("setup.exe", "MZ"), plain("inner.rar", "Rar!")}}, "not_media"},
		{"gives more than announced", &fakeRar{entries: []rarEntryOf{{name: "liar.mkv", data: bytes.Repeat([]byte("x"), 1000), size: 10, regular: true}}}, "archive_bomb"},
		{"gives less than announced", &fakeRar{entries: []rarEntryOf{{name: "short.mkv", data: []byte("x"), size: 1000, regular: true}}}, "archive_corrupt"},
		{"more than asked", &fakeRar{extra: 10, entries: []rarEntryOf{plain("big.mkv", strings.Repeat("v", 300<<10))}}, "archive_bomb"},
		{"neither bytes nor end", &fakeRar{empty: true, entries: []rarEntryOf{film}}, "archive_corrupt"},
		{"announced bomb", &fakeRar{entries: []rarEntryOf{{name: "zeros.mkv", data: []byte("x"), size: 4200 * 101, regular: true}}}, "archive_bomb"},
		{"encrypted entry", &fakeRar{entries: []rarEntryOf{{name: "secret.mkv", data: []byte("x"), size: -1, regular: true, encrypted: true}}}, "archive_encrypted"},
		{"too many kept", &fakeRar{entries: func() []rarEntryOf {
			es := make([]rarEntryOf, maxArchiveKept+1)
			for i := range es {
				es[i] = plain(fmt.Sprintf("e%04d.mkv", i), "v")
			}
			return es
		}()}, "archive_too_many"},
		{"endless list", &fakeRar{pages: func(from int) archivewire.ListResult {
			es := make([]archivewire.Entry, archivewire.PageSize)
			for i := range es {
				es[i] = archivewire.Entry{Index: from + i, Name: fmt.Sprintf("f%d.txt", from+i), Regular: true}
			}
			return archivewire.ListResult{Entries: es, More: true}
		}}, "archive_too_many"},
		{"page too long", &fakeRar{pages: func(int) archivewire.ListResult {
			return archivewire.ListResult{Entries: make([]archivewire.Entry, archivewire.PageSize+1)}
		}}, "archive_corrupt"},
		{"numbers out of order", &fakeRar{pages: func(int) archivewire.ListResult {
			return archivewire.ListResult{Entries: []archivewire.Entry{{Index: 3, Name: "a.mkv", Size: 1, Regular: true}}}
		}}, "archive_corrupt"},
		{"empty page, more said", &fakeRar{pages: func(int) archivewire.ListResult { return archivewire.ListResult{More: true} }}, "archive_corrupt"},
		{"negative size", &fakeRar{pages: func(int) archivewire.ListResult {
			return archivewire.ListResult{Entries: []archivewire.Entry{{Name: "a.mkv", Size: -5, Regular: true}}}
		}}, "archive_corrupt"},
		{"module: encrypted", &fakeRar{listErr: &protocol.Error{Code: archivewire.CodeEncrypted, Message: "/etc/shadow"}}, "archive_encrypted"},
		{"module: volumes", &fakeRar{listErr: &protocol.Error{Code: archivewire.CodeVolumes}}, "archive_unsupported"},
		{"module: unsupported", &fakeRar{entries: []rarEntryOf{film}, readErr: &protocol.Error{Code: archivewire.CodeUnsupported}}, "archive_unsupported"},
		{"module: corrupt", &fakeRar{entries: []rarEntryOf{film}, readErr: &protocol.Error{Code: archivewire.CodeCorrupt}}, "archive_corrupt"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := rarEnv(t, c.f)
			d, err := e.fetch(serveBytes(t, rarBody())+"/trap.rar", 1)
			var je *jobs.JobError
			if d.State != Failed || d.ErrCode != c.code || !errors.As(err, &je) || je.Retryable {
				t.Fatalf("got %s (%s), %v", d.ErrCode, d.ErrMsg, err)
			}
			if strings.Contains(d.ErrMsg, "/etc") {
				t.Fatalf("the module's words reached the owner: %s", d.ErrMsg)
			}
			if got := e.library(); len(got) != 0 {
				t.Fatalf("imported: %v", got)
			}
			if _, err := os.Stat(e.s.extractPath(d.ID)); err == nil {
				t.Fatal("extracted file left behind")
			}
			if _, err := os.Stat(e.s.findPart(e.ctx, d)); err != nil {
				t.Fatalf("the archive should stay: %v", err)
			}
			n := 0
			e.s.sources.Range(func(any, any) bool { n++; return true })
			if n != 0 {
				t.Fatal("the module may still read the archive")
			}
		})
	}
}

// A module that falls over is tried again later; the archive waits.
func TestRarModuleDownIsRetried(t *testing.T) {
	e := rarEnv(t, &fakeRar{entries: []rarEntryOf{plain("film.mkv", "movie")}, readErr: errors.New("connection reset")})
	d, err := e.fetch(serveBytes(t, rarBody())+"/a.rar", 1)
	var je *jobs.JobError
	if !errors.As(err, &je) || !je.Retryable || d.ErrCode != "retrying" || !strings.Contains(d.ErrMsg, "Archives RAR") {
		t.Fatalf("%+v, %v", d, err)
	}
	if _, err := os.Stat(e.s.findPart(e.ctx, d)); err != nil {
		t.Fatalf("the archive should stay: %v", err)
	}
}

// The module reads the archive it was given, by reference, within bounds.
func TestRarSourceIsBounded(t *testing.T) {
	e := archivesEnv(t)
	file := filepath.Join(e.incoming, "source.rar")
	os.MkdirAll(e.incoming, 0o750)
	if err := os.WriteFile(file, []byte("0123456789"), 0o640); err != nil {
		t.Fatal(err)
	}
	fh, _ := os.Open(file)
	defer fh.Close()
	e.s.sources.Store("ref", &rarSource{f: fh, size: 10, budget: 15})
	ask := func(in archivewire.SourceRequest) (string, string) {
		p, _ := json.Marshal(in)
		out, err := e.s.serveSource(e.ctx, archivewire.MethodSource, p)
		var pe *protocol.Error
		if errors.As(err, &pe) {
			return "", pe.Code
		}
		return string(out.(archivewire.SourceResult).Data), ""
	}
	for _, c := range []struct {
		in         archivewire.SourceRequest
		data, code string
	}{
		{archivewire.SourceRequest{Ref: "other", Length: 4}, "", archivewire.CodeUnknown},
		{archivewire.SourceRequest{Ref: "ref", Offset: -1, Length: 4}, "", protocol.CodeBadRequest},
		{archivewire.SourceRequest{Ref: "ref", Length: archivewire.MaxSourceChunk + 1}, "", protocol.CodeBadRequest},
		{archivewire.SourceRequest{Ref: "ref", Offset: 2, Length: 4}, "2345", ""},
		{archivewire.SourceRequest{Ref: "ref", Offset: 50, Length: 4}, "", ""},
		{archivewire.SourceRequest{Ref: "ref", Offset: 6, Length: 100}, "6789", ""},
		{archivewire.SourceRequest{Ref: "ref", Offset: 0, Length: 10}, "", archivewire.CodeOverread}, // 4+4+10 > 15
	} {
		data, code := ask(c.in)
		if data != c.data || code != c.code {
			t.Errorf("%+v: %q %q, want %q %q", c.in, data, code, c.data, c.code)
		}
	}
}
