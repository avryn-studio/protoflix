package privatespace

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"testing"
)

// exifJPEG writes a JPEG start with an EXIF block, as cameras do.
func exifJPEG(order binary.ByteOrder) []byte {
	var t bytes.Buffer
	if order == binary.LittleEndian {
		t.WriteString("II")
	} else {
		t.WriteString("MM")
	}
	w16 := func(b *bytes.Buffer, v uint16) { _ = binary.Write(b, order, v) }
	w32 := func(b *bytes.Buffer, v uint32) { _ = binary.Write(b, order, v) }
	w16(&t, 42)
	w32(&t, 8)
	// Laid out by hand: IFD0 at 8, then the others, then the data.
	const ifd0Count = 5
	exifAt := uint32(8 + 2 + ifd0Count*12 + 4)
	gpsAt := exifAt + 2 + 12 + 4
	dataAt := gpsAt + 2 + 4*12 + 4
	makeS, modelS := "Canon\x00", "Canon EOS R5\x00"
	taken := "2024:07:14 15:30:00\x00"
	entry := func(b *bytes.Buffer, tag, typ uint16, count, value uint32) {
		w16(b, tag)
		w16(b, typ)
		w32(b, count)
		w32(b, value)
	}
	w16(&t, ifd0Count)
	entry(&t, tagMake, 2, uint32(len(makeS)), dataAt)
	entry(&t, tagModel, 2, uint32(len(modelS)), dataAt+uint32(len(makeS)))
	// A short is in the first bytes of the value, whatever the order.
	w16(&t, tagOrientation)
	w16(&t, 3)
	w32(&t, 1)
	w16(&t, 6)
	w16(&t, 0)
	entry(&t, tagExifIFD, 4, 1, exifAt)
	entry(&t, tagGPSIFD, 4, 1, gpsAt)
	w32(&t, 0)
	w16(&t, 1)
	entry(&t, tagTakenAt, 2, uint32(len(taken)), dataAt+uint32(len(makeS)+len(modelS)))
	w32(&t, 0)
	coords := dataAt + uint32(len(makeS)+len(modelS)+len(taken))
	w16(&t, 4)
	ref := func(s string) uint32 {
		b := [4]byte{}
		copy(b[:], s)
		return order.Uint32(b[:])
	}
	entry(&t, tagGPSLatRef, 2, 2, ref("S"))
	entry(&t, tagGPSLat, 5, 3, coords)
	entry(&t, tagGPSLonRef, 2, 2, ref("W"))
	entry(&t, tagGPSLon, 5, 3, coords+24)
	w32(&t, 0)
	t.WriteString(makeS + modelS + taken)
	for _, v := range [][2]uint32{{48, 1}, {30, 1}, {0, 1}, {2, 1}, {15, 1}, {0, 1}} {
		w32(&t, v[0])
		w32(&t, v[1])
	}
	seg := append([]byte("Exif\x00\x00"), t.Bytes()...)
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1, byte((len(seg) + 2) >> 8), byte(len(seg) + 2)}
	out = append(out, seg...)
	return append(out, 0xFF, 0xDA, 0, 2)
}

func TestExif(t *testing.T) {
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		x := parseJPEGExif(exifJPEG(order))
		if x.TakenAt != "2024-07-14T15:30:00" || x.Camera != "Canon EOS R5" || x.Orientation != 6 {
			t.Errorf("%v: %+v", order, x)
		}
		if x.Latitude == nil || *x.Latitude != -48.5 || x.Longitude == nil || *x.Longitude != -2.25 {
			t.Errorf("%v: location %v %v", order, x.Latitude, x.Longitude)
		}
	}
}

func TestExifOfNothing(t *testing.T) {
	for _, b := range [][]byte{nil, {0xFF}, {0xFF, 0xD8}, []byte("pas une image"), {0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF},
		{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x00}, append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x10}, []byte("Exif\x00\x00MM\x00\x2a\xFF\xFF\xFF\xFF")...)} {
		if x := parseJPEGExif(b); x != (Exif{}) {
			t.Errorf("%q: %+v", b, x)
		}
	}
}

// A hostile file must not make it read out of bounds: any index would panic.
func TestExifSurvivesDamage(t *testing.T) {
	good := exifJPEG(binary.LittleEndian)
	r := rand.New(rand.NewSource(1))
	for range 20000 {
		b := bytes.Clone(good)
		for range 1 + r.Intn(8) {
			b[r.Intn(len(b))] = byte(r.Intn(256))
		}
		parseJPEGExif(b[:r.Intn(len(b))+1])
		parseJPEGExif(b)
	}
}

func FuzzExif(f *testing.F) {
	f.Add(exifJPEG(binary.LittleEndian))
	f.Add(exifJPEG(binary.BigEndian))
	f.Fuzz(func(_ *testing.T, b []byte) { parseJPEGExif(b) })
}

func TestPhotoType(t *testing.T) {
	for want, head := range map[string][]byte{
		"image/jpeg": {0xFF, 0xD8, 0xFF, 0xE0},
		"image/png":  []byte("\x89PNG\r\n\x1a\n"),
		"image/gif":  []byte("GIF89a"),
		"image/webp": []byte("RIFF\x00\x00\x00\x00WEBPVP8 "),
		"image/heic": []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00"),
	} {
		if got := photoType(head); got != want {
			t.Errorf("%q: %s", head, got)
		}
	}
	for _, head := range [][]byte{[]byte("<svg xmlns='http://www.w3.org/2000/svg'><script>"), []byte("<html>"), []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00"), []byte("MZ\x90")} {
		if got := photoType(head); got != "" {
			t.Errorf("%q accepted as %s", head, got)
		}
	}
}
