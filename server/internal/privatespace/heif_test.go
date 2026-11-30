package privatespace

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"testing"
)

func bmff(typ string, body ...[]byte) []byte {
	b := bytes.Join(body, nil)
	out := binary.BigEndian.AppendUint32(nil, uint32(8+len(b)))
	return append(append(out, typ...), b...)
}

func be(size int, v uint64) []byte {
	b := make([]byte, size)
	for i := size - 1; i >= 0; i-- {
		b[i] = byte(v)
		v >>= 8
	}
	return b
}

// heifWithExif lays out a HEIC as phones write it: ftyp, meta (iinf with an
// Exif item, iloc saying where it is), then mdat holding the EXIF.
func heifWithExif(ilocVersion int) []byte {
	jpeg := exifJPEG(binary.BigEndian)
	at := bytes.Index(jpeg, []byte("Exif\x00\x00"))
	exif := append(be(4, 6), jpeg[at:]...) // offset of the TIFF header, then "Exif\0\0"
	ftyp := bmff("ftyp", []byte("heic"), be(4, 0), []byte("mif1heic"))
	infe := func(id uint64, typ string) []byte {
		return bmff("infe", be(1, 2), be(3, 0), be(2, id), be(2, 0), []byte(typ), []byte("\x00"))
	}
	iinf := bmff("iinf", be(4, 0), be(2, 2), infe(1, "hvc1"), infe(2, "Exif"))
	iloc := func(offset uint64) []byte {
		var items []byte
		for _, it := range [][3]uint64{{1, 0, 100}, {2, offset, uint64(len(exif))}} {
			items = append(items, be(2, it[0])...)
			if ilocVersion > 0 {
				items = append(items, be(2, 0)...)
			}
			items = append(items, be(2, 0)...)     // data reference: this file
			items = append(items, be(2, 1)...)     // one extent
			items = append(items, be(4, it[1])...) // offset
			items = append(items, be(4, it[2])...) // length
		}
		return bmff("iloc", be(1, uint64(ilocVersion)), be(3, 0), []byte{0x44, 0x00}, be(2, 2), items)
	}
	hdlr := bmff("hdlr", be(4, 0), be(4, 0), []byte("pict"), make([]byte, 13))
	meta := bmff("meta", be(4, 0), hdlr, iinf, iloc(0))
	start := uint64(len(ftyp) + len(meta) + 8)
	meta = bmff("meta", be(4, 0), hdlr, iinf, iloc(start))
	return append(append(ftyp, meta...), bmff("mdat", exif)...)
}

func TestHEIFExif(t *testing.T) {
	for _, v := range []int{0, 1} {
		b := heifWithExif(v)
		x := readHEIFExif(bytes.NewReader(b), int64(len(b)))
		if x.TakenAt != "2024-07-14T15:30:00" || x.Camera != "Canon EOS R5" || x.Orientation != 0 {
			t.Errorf("iloc v%d: %+v", v, x)
		}
		if x.Latitude == nil || *x.Latitude != -48.5 || x.Longitude == nil || *x.Longitude != -2.25 {
			t.Errorf("iloc v%d: location %v %v", v, x.Latitude, x.Longitude)
		}
	}
}

func TestHEIFExifOfNothing(t *testing.T) {
	for _, b := range [][]byte{nil, []byte("pas une image"), bmff("ftyp", []byte("heic")), bmff("meta", be(4, 0)),
		append(bmff("ftyp", []byte("heic")), bmff("meta", be(4, 0), bmff("iinf", be(4, 0), be(2, 0)))...)} {
		if x := readHEIFExif(bytes.NewReader(b), int64(len(b))); x != (Exif{}) {
			t.Errorf("%q: %+v", b, x)
		}
	}
}

// A hostile file must not make it read out of bounds or allocate without end.
func TestHEIFExifSurvivesDamage(t *testing.T) {
	good := heifWithExif(1)
	r := rand.New(rand.NewSource(1))
	for range 5000 {
		b := bytes.Clone(good)
		for range 1 + r.Intn(8) {
			b[r.Intn(len(b))] = byte(r.Intn(256))
		}
		b = b[:r.Intn(len(b))+1]
		readHEIFExif(bytes.NewReader(b), int64(len(b)))
	}
}

func FuzzHEIFExif(f *testing.F) {
	f.Add(heifWithExif(0))
	f.Add(heifWithExif(1))
	f.Fuzz(func(_ *testing.T, b []byte) { readHEIFExif(bytes.NewReader(b), int64(len(b))) })
}
