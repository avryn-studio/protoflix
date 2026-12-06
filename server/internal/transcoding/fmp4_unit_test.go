package transcoding

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func box(typ string, parts ...[]byte) []byte {
	n := 8
	for _, p := range parts {
		n += len(p)
	}
	b := binary.BigEndian.AppendUint32(nil, uint32(n))
	b = append(b, typ...)
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

func u32s(v ...uint32) []byte {
	var b []byte
	for _, x := range v {
		b = binary.BigEndian.AppendUint32(b, x)
	}
	return b
}

// An init with a sound track first, then the video's (ID 2, 24000 a second,
// 1001 a picture by default), and a segment of four pictures I P B B, the
// P's composition offset signed (trun version 1), from 10 s: the first
// picture shown is the I, at 10 s plus its offset.
func TestFirstPicture(t *testing.T) {
	trak := func(id uint32, handler string, scale uint32) []byte {
		return box("trak", box("tkhd", u32s(0, 0, 0, id, 0, 0)), box("mdia", box("mdhd", u32s(0, 0, 0, scale, 0, 0)),
			box("hdlr", u32s(0, 0), []byte(handler), u32s(0, 0, 0))))
	}
	init := box("moov", trak(1, "soun", 48000), trak(2, "vide", 24000),
		box("mvex", box("trex", u32s(0, 1, 1, 1024, 0, 0)), box("trex", u32s(0, 2, 1, 1001, 0, 0))))
	start := uint32(10 * 24000)
	// trun version 1, flags: data offset, composition offsets (durations from trex).
	trun := box("trun", u32s(1<<24|0x801, 4, 0), u32s(2002, uint32(int32(4004)), 0, 0))
	vid := box("traf", box("tfhd", u32s(0x020000, 2)), box("tfdt", u32s(0, start)), trun)
	snd := box("traf", box("tfhd", u32s(0x020000, 1)), box("tfdt", u32s(0, 0)), box("trun", u32s(0x000100, 1, 1024)))
	seg := append(box("moof", box("mfhd", u32s(0, 1)), snd, vid), box("mdat")...)
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "init.mp4"), init, 0o600)
	_ = os.WriteFile(filepath.Join(dir, "seg.m4s"), seg, 0o600)
	got, err := firstPicture(filepath.Join(dir, "init.mp4"), filepath.Join(dir, "seg.m4s"))
	// I at 10 s + 2002, P at +1001+4004, B at +2002, B at +3003: the I first.
	if want := 10*time.Second + 2002*time.Second/24000; err != nil || got != want {
		t.Fatalf("%v %v, want %v", got, err, want)
	}
	if _, err := firstPicture(filepath.Join(dir, "seg.m4s"), filepath.Join(dir, "seg.m4s")); err == nil {
		t.Fatal("a segment read as an init")
	}
}

// Where a stopped part's sound ends, read in its last kept segment: two
// fragments of AAC (1024 samples each at 48 kHz, from trex, then from
// trun), the latest end; nothing without its init, or with no sound.
func TestKeptSoundEnd(t *testing.T) {
	trak := func(id uint32, handler string, scale uint32) []byte {
		return box("trak", box("tkhd", u32s(0, 0, 0, id, 0, 0)), box("mdia", box("mdhd", u32s(0, 0, 0, scale, 0, 0)),
			box("hdlr", u32s(0, 0), []byte(handler), u32s(0, 0, 0))))
	}
	init := box("moov", trak(1, "vide", 24000), trak(2, "soun", 48000),
		box("mvex", box("trex", u32s(0, 1, 1, 1001, 0, 0)), box("trex", u32s(0, 2, 1, 1024, 0, 0))))
	start := uint32(270 * 48000)
	frag := func(n uint32, sound []byte) []byte {
		vid := box("traf", box("tfhd", u32s(0x020000, 1)), box("tfdt", u32s(0, 270*24000)), box("trun", u32s(0x000001, 2, 0)))
		return append(box("moof", box("mfhd", u32s(0, n)), vid, sound), box("mdat")...)
	}
	seg := append(frag(1, box("traf", box("tfhd", u32s(0x020000, 2)), box("tfdt", u32s(0, start)), box("trun", u32s(0x000001, 3, 0)))),
		frag(2, box("traf", box("tfhd", u32s(0x020000, 2)), box("tfdt", u32s(0, start+3*1024)), box("trun", u32s(0x000101, 2, 0, 1024, 1024))))...)
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "init2.mp4"), init, 0o600)
	_ = os.WriteFile(filepath.Join(dir, "seg00136.m4s"), seg, 0o600)
	kept := []playlistPart{{mapLine: `#EXT-X-MAP:URI="init.mp4"`, segs: []playlistSeg{{uri: "seg00000.m4s"}}},
		{mapLine: `#EXT-X-MAP:URI="init2.mp4"`, segs: []playlistSeg{{uri: "seg00135.m4s"}, {uri: "seg00136.m4s"}}}}
	got, ok := keptSoundEnd(dir, kept)
	if want := 270*time.Second + 5*1024*time.Second/48000; !ok || got != want {
		t.Fatalf("%v %v, want %v", got, ok, want)
	}
	if _, ok := keptSoundEnd(dir, kept[:1]); ok {
		t.Error("read without its files")
	}
	noSound := box("moov", trak(1, "vide", 24000), box("mvex", box("trex", u32s(0, 1, 1, 1001, 0, 0))))
	_ = os.WriteFile(filepath.Join(dir, "init2.mp4"), noSound, 0o600)
	if _, ok := keptSoundEnd(dir, kept); ok {
		t.Error("a part without sound")
	}
	if _, ok := keptSoundEnd(dir, []playlistPart{{mapLine: `#EXT-X-MAP:URI="../init2.mp4"`, segs: kept[1].segs}}); ok {
		t.Error("a name out of the folder")
	}
}
