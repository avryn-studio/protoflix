package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"strings"
	"testing"

	"protoflix/server/internal/downloads/archivewire"
	"protoflix/server/internal/modules/protocol"
)

// A RAR5 writer for tests (stored files only): no program on the machine is
// needed, and a test archive can lie the way a hostile one does.

func vint(v uint64) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			out = append(out, b|0x80)
			continue
		}
		return append(out, b)
	}
}

func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

// block writes one header: CRC32, size, then the type, flags and fields.
func block(typ, flags uint64, fields []byte, extra []byte, data []byte) []byte {
	if len(extra) > 0 {
		flags |= 0x01
	}
	if data != nil {
		flags |= 0x02
	}
	h := cat(vint(typ), vint(flags))
	if len(extra) > 0 {
		h = cat(h, vint(uint64(len(extra))))
	}
	if data != nil {
		h = cat(h, vint(uint64(len(data))))
	}
	h = cat(h, fields, extra)
	sized := cat(vint(uint64(len(h))), h)
	var crc [4]byte
	binary.LittleEndian.PutUint32(crc[:], crc32.ChecksumIEEE(sized))
	return cat(crc[:], sized, data)
}

const sig5 = "Rar!\x1a\x07\x01\x00"

type rfile struct {
	name      string
	data      []byte
	size      int64  // announced; len(data) when 0 and not dir
	crc       uint32 // 0: the right one
	dir       bool
	link      string // a symbolic link to this target
	encrypted bool
	comp      uint64 // compression info; 0: stored
	hdrFlags  uint64 // 0x10: continues in the next volume
}

type rarOpts struct {
	headerEncrypted bool
	volume          bool
}

func makeRar(o rarOpts, files ...rfile) []byte {
	out := []byte(sig5)
	if o.headerEncrypted {
		out = append(out, block(4, 0, cat(vint(0), vint(0), []byte{15}, make([]byte, 16)), nil, nil)...)
	}
	arcFlags := uint64(0)
	if o.volume {
		arcFlags = 0x01
	}
	out = append(out, block(1, 0, vint(arcFlags), nil, nil)...)
	for _, f := range files {
		size := f.size
		if size == 0 && !f.dir {
			size = int64(len(f.data))
		}
		crc := f.crc
		if crc == 0 {
			crc = crc32.ChecksumIEEE(f.data)
		}
		fileFlags := uint64(0x04)
		attrs := uint64(0o100644)
		if f.dir {
			fileFlags, attrs = 0x01, 0o40755
		}
		var extra []byte
		if f.link != "" {
			attrs = 0o120777
			rec := cat(vint(0x05), vint(1), vint(0), vint(uint64(len(f.link))), []byte(f.link))
			extra = append(extra, cat(vint(uint64(len(rec))), rec)...)
		}
		if f.encrypted {
			rec := cat(vint(0x01), vint(0), vint(0), []byte{15}, make([]byte, 32))
			extra = append(extra, cat(vint(uint64(len(rec))), rec)...)
		}
		fields := cat(vint(fileFlags), vint(uint64(size)), vint(attrs))
		if fileFlags&0x04 != 0 {
			var c [4]byte
			binary.LittleEndian.PutUint32(c[:], crc)
			fields = append(fields, c[:]...)
		}
		fields = cat(fields, vint(f.comp), vint(1), vint(uint64(len(f.name))), []byte(f.name))
		data := f.data
		if data == nil {
			data = []byte{}
		}
		out = append(out, block(2, f.hdrFlags, fields, extra, data)...)
	}
	endFlags := uint64(0)
	if o.volume {
		endFlags = 0x01
	}
	return append(out, block(5, 0, vint(endFlags), nil, nil)...)
}

// served is an archive the test server holds; it counts what it gives.
type served struct {
	data  []byte
	calls int
	bytes int
	fail  error
}

func (s *served) fetch(_ context.Context, ref string, off int64, n int) ([]byte, error) {
	s.calls++
	if s.fail != nil {
		return nil, s.fail
	}
	if ref != "r1" {
		return nil, &protocol.Error{Code: archivewire.CodeUnknown, Message: "?"}
	}
	if n > archivewire.MaxSourceChunk {
		return nil, fmt.Errorf("asked %d bytes", n)
	}
	if off >= int64(len(s.data)) {
		return nil, nil
	}
	end := min(off+int64(n), int64(len(s.data)))
	s.bytes += int(end - off)
	return s.data[off:end], nil
}

func listAll(t *testing.T, a *archives, size int64) ([]archivewire.Entry, error) {
	t.Helper()
	var out []archivewire.Entry
	for {
		page, err := a.list(context.Background(), archivewire.ListRequest{Archive: archivewire.Archive{Ref: "r1", Size: size}, From: len(out)})
		if err != nil {
			return out, err
		}
		out = append(out, page.Entries...)
		if !page.More {
			return out, nil
		}
	}
}

func readAll(a *archives, size int64, index, chunk int) ([]byte, error) {
	var out []byte
	for {
		r, err := a.read(context.Background(), archivewire.ReadRequest{Archive: archivewire.Archive{Ref: "r1", Size: size},
			Index: index, Offset: int64(len(out)), Max: chunk})
		if err != nil {
			return out, err
		}
		out = append(out, r.Data...)
		if r.EOF {
			return out, nil
		}
		if len(out) > 1<<26 {
			return out, errors.New("endless")
		}
	}
}

func codeOf(err error) string {
	var e *protocol.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestListsAndReadsInPieces(t *testing.T) {
	one := bytes.Repeat([]byte("piste une "), 600000)
	two := []byte("piste deux")
	body := makeRar(rarOpts{},
		rfile{name: "Lova - Album/01 - Un.flac", data: one},
		rfile{name: "Lova - Album", dir: true},
		rfile{name: "Lova - Album/lien.flac", link: "/etc/passwd"},
		rfile{name: "Lova - Album/02 - Deux.flac", data: two},
	)
	s := &served{data: body}
	a := newArchives(s.fetch)
	entries, err := listAll(t, a, int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	want := []archivewire.Entry{
		{Index: 0, Name: "Lova - Album/01 - Un.flac", Size: int64(len(one)), Regular: true},
		{Index: 1, Name: "Lova - Album", Size: 0},
		{Index: 2, Name: "Lova - Album/lien.flac", Size: 0},
		{Index: 3, Name: "Lova - Album/02 - Deux.flac", Size: int64(len(two)), Regular: true},
	}
	if fmt.Sprint(entries) != fmt.Sprint(want) {
		t.Fatalf("entries:\n%v\nwant\n%v", entries, want)
	}
	listed := s.bytes
	if listed > len(body)/2 {
		t.Fatalf("listing read %d of %d bytes: the data should be skipped", listed, len(body))
	}
	got, err := readAll(a, int64(len(body)), 3, 7)
	if err != nil || !bytes.Equal(got, two) {
		t.Fatalf("entry 3: %q, %v", got, err)
	}
	// Going back to an earlier entry starts again from the beginning.
	got, err = readAll(a, int64(len(body)), 0, archivewire.MaxChunk)
	if err != nil || !bytes.Equal(got, one) {
		t.Fatalf("entry 0: %d bytes, %v", len(got), err)
	}
	// Asked again from an offset already given, it starts again too.
	r, err := a.read(context.Background(), archivewire.ReadRequest{Archive: archivewire.Archive{Ref: "r1", Size: int64(len(body))}, Index: 0, Offset: 10, Max: 10})
	if err != nil || string(r.Data) != string(one[10:20]) {
		t.Fatalf("offset: %q, %v", r.Data, err)
	}
}

func TestTraps(t *testing.T) {
	stored := []byte("stored movie")
	many := make([]rfile, archivewire.MaxEntries+1)
	for i := range many {
		many[i] = rfile{name: fmt.Sprintf("f%05d.txt", i), data: []byte{}}
	}
	for _, c := range []struct {
		name     string
		body     []byte
		listCode string // refused when listing
		readCode string // refused when reading entry 0
	}{
		{name: "not a rar", body: []byte("PK\x03\x04 not a rar at all"), listCode: archivewire.CodeCorrupt},
		{name: "bad crc", body: makeRar(rarOpts{}, rfile{name: "a.mkv", data: stored, crc: 12345}), readCode: archivewire.CodeCorrupt},
		{name: "truncated", body: makeRar(rarOpts{}, rfile{name: "a.mkv", data: stored})[:30], listCode: archivewire.CodeCorrupt},
		{name: "shorter than announced", body: makeRar(rarOpts{}, rfile{name: "a.mkv", data: stored, size: 1000}), readCode: archivewire.CodeCorrupt},
		{name: "encrypted file", body: makeRar(rarOpts{}, rfile{name: "a.mkv", data: stored, encrypted: true}), readCode: archivewire.CodeEncrypted},
		{name: "encrypted headers", body: makeRar(rarOpts{headerEncrypted: true}, rfile{name: "a.mkv", data: stored}), listCode: archivewire.CodeEncrypted},
		// Compressed, solid, with a 4 GiB dictionary: never allocated.
		{name: "huge dictionary", body: makeRar(rarOpts{}, rfile{name: "a.mkv", data: stored, comp: 1<<7 | 1<<6 | 15<<10}), listCode: archivewire.CodeUnsupported},
		{name: "next volume", body: makeRar(rarOpts{volume: true}, rfile{name: "a.mkv", data: stored, hdrFlags: 0x10}), listCode: archivewire.CodeVolumes},
		{name: "too many entries", body: makeRar(rarOpts{}, many...), listCode: archivewire.CodeTooMany},
		{name: "long name", body: makeRar(rarOpts{}, rfile{name: strings.Repeat("n", archivewire.MaxName+1), data: stored}), listCode: archivewire.CodeCorrupt},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := &served{data: c.body}
			a := newArchives(s.fetch)
			entries, err := listAll(t, a, int64(len(c.body)))
			if got := codeOf(err); got != c.listCode {
				t.Fatalf("list: %v (%q), want %q", err, got, c.listCode)
			}
			if c.listCode != "" {
				return
			}
			if len(entries) == 0 {
				t.Fatal("no entry")
			}
			_, err = readAll(a, int64(len(c.body)), 0, archivewire.MaxChunk)
			if got := codeOf(err); got != c.readCode {
				t.Fatalf("read: %v (%q), want %q", err, got, c.readCode)
			}
		})
	}
}

// The module reads only through the server, and gives back what the server said.
func TestTheServerSaysTheArchiveIsGone(t *testing.T) {
	body := makeRar(rarOpts{}, rfile{name: "a.mkv", data: []byte("x")})
	s := &served{data: body, fail: &protocol.Error{Code: archivewire.CodeUnknown, Message: "fini"}}
	a := newArchives(s.fetch)
	if _, err := listAll(t, a, int64(len(body))); codeOf(err) != archivewire.CodeUnknown {
		t.Fatalf("%v", err)
	}
	s.fail = context.Canceled
	if _, err := readAll(a, int64(len(body)), 0, 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
}

func TestBadRequestsAreRefused(t *testing.T) {
	a := newArchives((&served{}).fetch)
	ctx := context.Background()
	for _, in := range []archivewire.ReadRequest{
		{Archive: archivewire.Archive{Ref: "", Size: 10}, Max: 1},
		{Archive: archivewire.Archive{Ref: "r1", Size: 0}, Max: 1},
		{Archive: archivewire.Archive{Ref: "r1", Size: 10}, Index: -1, Max: 1},
		{Archive: archivewire.Archive{Ref: "r1", Size: 10}, Offset: -1, Max: 1},
		{Archive: archivewire.Archive{Ref: "r1", Size: 10}, Max: 0},
	} {
		if _, err := a.read(ctx, in); codeOf(err) != protocol.CodeBadRequest {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

// A real archive, when one is named: PROTOFLIX_RAR_SAMPLE=path.
func TestRealArchive(t *testing.T) {
	file := os.Getenv("PROTOFLIX_RAR_SAMPLE")
	if file == "" {
		t.Skip("PROTOFLIX_RAR_SAMPLE names a real RAR to read")
	}
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	s := &served{data: body}
	a := newArchives(s.fetch)
	entries, err := listAll(t, a, int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, e := range entries {
		if !e.Regular {
			continue
		}
		got, err := readAll(a, int64(len(body)), e.Index, archivewire.MaxChunk)
		if err != nil || int64(len(got)) != e.Size {
			t.Fatalf("%s: %d of %d bytes, %v", e.Name, len(got), e.Size, err)
		}
		total += e.Size
		t.Logf("%s: %d bytes", e.Name, e.Size)
	}
	t.Logf("%d entries, %d bytes out of %d, %d bytes read from the source in %d calls", len(entries), total, len(body), s.bytes, s.calls)
}

// The first entry is known before the archive has arrived: its header comes
// first, and the list reads no further than asked.
func TestFirstEntryBeforeTheRest(t *testing.T) {
	first := []byte("01 - Intro")
	body := makeRar(rarOpts{}, rfile{name: "01.flac", data: first}, rfile{name: "02.flac", data: bytes.Repeat([]byte("x"), 8<<20)})
	arrived := len(body) / 4 // the rest is not there yet
	s := &served{data: body}
	a := newArchives(func(ctx context.Context, ref string, off int64, n int) ([]byte, error) {
		if off >= int64(arrived) {
			return nil, errors.New("not arrived yet")
		}
		data, err := s.fetch(ctx, ref, off, n)
		return data[:min(len(data), arrived-int(off))], err
	})
	ctx := context.Background()
	ar := archivewire.Archive{Ref: "r1", Size: int64(len(body))}
	page, err := a.list(ctx, archivewire.ListRequest{Archive: ar, From: 0, Max: 1})
	if err != nil || len(page.Entries) != 1 || page.Entries[0].Name != "01.flac" || !page.More {
		t.Fatalf("%+v, %v", page, err)
	}
	got, err := readAll(a, int64(len(body)), 0, archivewire.MaxChunk)
	if err != nil || !bytes.Equal(got, first) {
		t.Fatalf("%q, %v", got, err)
	}
	page, err = a.list(ctx, archivewire.ListRequest{Archive: ar, From: 1, Max: 1})
	if err != nil || len(page.Entries) != 1 || page.Entries[0].Name != "02.flac" {
		t.Fatalf("second header: %+v, %v", page, err)
	}
}
