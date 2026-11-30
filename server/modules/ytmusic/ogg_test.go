package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"os"
	"strings"
	"testing"
)

// oggPage is a page as a reader sees it.
type oggPage struct {
	flags   byte
	granule int64
	seq     uint32
	lacing  []byte
	body    []byte
}

// readPages checks each page's frame and checksum, and returns them.
func readPages(t *testing.T, b []byte) []oggPage {
	t.Helper()
	var pages []oggPage
	for len(b) > 0 {
		if len(b) < 27 || string(b[:4]) != "OggS" {
			t.Fatalf("page %d: no capture pattern", len(pages))
		}
		n := int(b[26])
		if len(b) < 27+n {
			t.Fatalf("page %d: short lacing", len(pages))
		}
		lacing := b[27 : 27+n]
		size := 0
		for _, l := range lacing {
			size += int(l)
		}
		end := 27 + n + size
		if len(b) < end {
			t.Fatalf("page %d: short body", len(pages))
		}
		page := append([]byte(nil), b[:end]...)
		want := binary.LittleEndian.Uint32(page[22:])
		binary.LittleEndian.PutUint32(page[22:], 0)
		if got := oggCRC(page); got != want {
			t.Fatalf("page %d: checksum %08x, says %08x", len(pages), got, want)
		}
		pages = append(pages, oggPage{flags: b[5], granule: int64(binary.LittleEndian.Uint64(b[6:])), seq: binary.LittleEndian.Uint32(b[18:]),
			lacing: lacing, body: b[27+n : end]})
		b = b[end:]
	}
	return pages
}

// packets joins the pages' segments into packets.
func packets(pages []oggPage) [][]byte {
	var out [][]byte
	var cur []byte
	for _, p := range pages {
		off := 0
		for _, l := range p.lacing {
			cur = append(cur, p.body[off:off+int(l)]...)
			off += int(l)
			if l < 255 {
				out = append(out, cur)
				cur = nil
			}
		}
	}
	return out
}

// comments reads an OpusTags packet (RFC 7845 §5.2).
func comments(t *testing.T, p []byte) []string {
	t.Helper()
	if len(p) < 16 || string(p[:8]) != "OpusTags" {
		t.Fatal("not OpusTags")
	}
	p = p[8:]
	n := binary.LittleEndian.Uint32(p)
	p = p[4+n:]
	count := binary.LittleEndian.Uint32(p)
	p = p[4:]
	var out []string
	for range count {
		l := binary.LittleEndian.Uint32(p)
		out = append(out, string(p[4:4+l]))
		p = p[4+l:]
	}
	return out
}

func TestWebmToOgg(t *testing.T) {
	in, err := os.ReadFile("testdata/sine.webm")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	tags := map[string]string{"title": "La 440", "artist": "Générateur", "tracknumber": "3"}
	if err := WebmToOgg(bytes.NewReader(in), &out, tags, nil, ""); err != nil {
		t.Fatal(err)
	}
	pages := readPages(t, out.Bytes())
	if pages[0].flags != 0x02 || pages[len(pages)-1].flags&0x04 == 0 {
		t.Errorf("first page flags %x, last %x", pages[0].flags, pages[len(pages)-1].flags)
	}
	for i, p := range pages {
		if p.seq != uint32(i) {
			t.Fatalf("page %d numbered %d", i, p.seq)
		}
	}
	ps := packets(pages)
	if len(ps) < 3 || string(ps[0][:8]) != "OpusHead" || string(ps[1][:8]) != "OpusTags" {
		t.Fatalf("%d packets", len(ps))
	}
	for _, kv := range []string{"TITLE=La 440", "ARTIST=Générateur", "TRACKNUMBER=3"} {
		if !bytes.Contains(ps[1], []byte(kv)) {
			t.Errorf("tags lack %q", kv)
		}
	}
	// One second at 48 kHz, plus the pre-skip, less the padding dropped.
	preskip := int64(binary.LittleEndian.Uint16(ps[0][10:]))
	end := pages[len(pages)-1].granule - preskip
	if end < 47000 || end > 49000 {
		t.Errorf("ends at %d samples", end)
	}
	var samples int64
	for _, p := range ps[2:] {
		samples += int64(opusSamples(p))
	}
	if samples < pages[len(pages)-1].granule {
		t.Errorf("%d samples in the packets, %d announced", samples, pages[len(pages)-1].granule)
	}
}

// A cover makes the tags longer than a page: they go on over the next ones.
func TestWebmToOggWithALargeCover(t *testing.T) {
	in, err := os.ReadFile("testdata/sine.webm")
	if err != nil {
		t.Fatal(err)
	}
	cover := append([]byte{0xFF, 0xD8, 0xFF}, bytes.Repeat([]byte{0x42}, 200_000)...)
	var out bytes.Buffer
	if err := WebmToOgg(bytes.NewReader(in), &out, map[string]string{"title": "x"}, cover, "image/jpeg"); err != nil {
		t.Fatal(err)
	}
	pages := readPages(t, out.Bytes())
	cont := 0
	for _, p := range pages[1:] {
		if p.flags&0x01 != 0 {
			cont++
		}
	}
	if cont < 3 {
		t.Errorf("%d continued pages for a 270 kB tag header", cont)
	}
	for _, p := range pages[1 : 1+cont] { // pages where the tags do not end
		if p.granule != -1 {
			t.Errorf("unfinished page has position %d", p.granule)
		}
	}
	ps := packets(pages)
	var picture string
	for _, c := range comments(t, ps[1]) {
		if v, ok := strings.CutPrefix(c, "METADATA_BLOCK_PICTURE="); ok {
			picture = v
		}
	}
	block, err := base64.StdEncoding.DecodeString(picture)
	if err != nil || picture == "" {
		t.Fatalf("picture: %v", err)
	}
	if binary.BigEndian.Uint32(block) != 3 || !bytes.HasSuffix(block, cover) {
		t.Errorf("picture block of %d bytes", len(block))
	}
	if string(ps[2][:1]) == "O" {
		t.Error("audio starts with a header")
	}
}

func TestWebmToOggRefusesWhatIsNotOpus(t *testing.T) {
	if err := WebmToOgg(strings.NewReader("not a webm at all"), &bytes.Buffer{}, nil, nil, ""); err == nil {
		t.Error("garbage accepted")
	}
}

func TestOpusSamples(t *testing.T) {
	for _, c := range []struct {
		p    []byte
		want int
	}{
		{[]byte{0xFC}, 960},        // CELT 20 ms, one frame
		{[]byte{0xFD}, 1920},       // two frames
		{[]byte{0xFF, 0x03}, 2880}, // code 3, three frames
		{[]byte{0x08}, 960},        // SILK 20 ms
		{nil, 0},
	} {
		if got := opusSamples(c.p); got != c.want {
			t.Errorf("%x: %d, want %d", c.p, got, c.want)
		}
	}
}
