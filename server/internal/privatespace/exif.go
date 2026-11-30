package privatespace

import (
	"encoding/binary"
	"io"
	"math"
	"strings"
	"time"
)

// Exif is what a photo says of itself. Files are hostile: every offset is
// checked, and nothing is believed beyond what it can be.
type Exif struct {
	TakenAt     string // 2006-01-02T15:04:05, as the camera wrote it
	Latitude    *float64
	Longitude   *float64
	Camera      string
	Orientation int
}

// maxExifRead: EXIF sits at the start of a JPEG.
const maxExifRead = 1 << 20

// Tags read.
const (
	tagMake        = 0x010F
	tagModel       = 0x0110
	tagOrientation = 0x0112
	tagDateTime    = 0x0132
	tagExifIFD     = 0x8769
	tagGPSIFD      = 0x8825
	tagTakenAt     = 0x9003
	tagGPSLatRef   = 1
	tagGPSLat      = 2
	tagGPSLonRef   = 3
	tagGPSLon      = 4
)

// readExif finds the EXIF of a JPEG; the zero value when there is none.
func readExif(r io.Reader) Exif {
	b, err := io.ReadAll(io.LimitReader(r, maxExifRead))
	if err != nil && len(b) == 0 {
		return Exif{}
	}
	return parseJPEGExif(b)
}

func parseJPEGExif(b []byte) Exif {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return Exif{}
	}
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xFF {
			return Exif{}
		}
		marker := b[i+1]
		if marker == 0xDA || marker == 0xD9 { // the picture itself: too far
			return Exif{}
		}
		size := int(binary.BigEndian.Uint16(b[i+2:]))
		if size < 2 || i+2+size > len(b) {
			return Exif{}
		}
		seg := b[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) > 6 && string(seg[:6]) == "Exif\x00\x00" {
			return parseTIFF(seg[6:])
		}
		i += 2 + size
	}
	return Exif{}
}

type tiff struct {
	b     []byte
	order binary.ByteOrder
}

type ifdEntry struct {
	tag, typ uint16
	count    uint32
	value    []byte // the 4 bytes of the entry
}

func (t tiff) entries(offset uint32) []ifdEntry {
	if uint64(offset)+2 > uint64(len(t.b)) {
		return nil
	}
	n := int(t.order.Uint16(t.b[offset:]))
	if n > 512 {
		return nil
	}
	out := make([]ifdEntry, 0, n)
	for i := range n {
		at := uint64(offset) + 2 + uint64(i)*12
		if at+12 > uint64(len(t.b)) {
			break
		}
		e := t.b[at : at+12]
		out = append(out, ifdEntry{tag: t.order.Uint16(e), typ: t.order.Uint16(e[2:]), count: t.order.Uint32(e[4:]), value: e[8:12]})
	}
	return out
}

// data returns the bytes of an entry of the given size.
func (t tiff) data(e ifdEntry, size uint64) []byte {
	if size == 0 || size > 4096 {
		return nil
	}
	if size <= 4 {
		return e.value[:size]
	}
	off := uint64(t.order.Uint32(e.value))
	if off+size > uint64(len(t.b)) {
		return nil
	}
	return t.b[off : off+size]
}

func (t tiff) text(e ifdEntry) string {
	if e.typ != 2 {
		return ""
	}
	b := t.data(e, uint64(e.count))
	s := strings.TrimRight(string(b), "\x00 ")
	if !isPrintable(s) {
		return ""
	}
	return strings.TrimSpace(s)
}

func isPrintable(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7F || r == 0xFFFD {
			return false
		}
	}
	return true
}

func (t tiff) offset(e ifdEntry) (uint32, bool) {
	if e.count != 1 || (e.typ != 4 && e.typ != 13) {
		return 0, false
	}
	return t.order.Uint32(e.value), true
}

// coordinate reads degrees, minutes and seconds.
func (t tiff) coordinate(e ifdEntry) (float64, bool) {
	if e.typ != 5 || e.count != 3 {
		return 0, false
	}
	b := t.data(e, 24)
	if b == nil {
		return 0, false
	}
	var out, scale float64 = 0, 1
	for i := range 3 {
		num, den := t.order.Uint32(b[i*8:]), t.order.Uint32(b[i*8+4:])
		if den == 0 {
			return 0, false
		}
		out += float64(num) / float64(den) / scale
		scale *= 60
	}
	return out, true
}

func parseTIFF(b []byte) Exif {
	var x Exif
	if len(b) < 8 {
		return x
	}
	t := tiff{b: b}
	switch string(b[:2]) {
	case "II":
		t.order = binary.LittleEndian
	case "MM":
		t.order = binary.BigEndian
	default:
		return x
	}
	if t.order.Uint16(b[2:]) != 42 {
		return x
	}
	var cameraMake, model, fallback string
	var exifIFD, gpsIFD uint32
	for _, e := range t.entries(t.order.Uint32(b[4:])) {
		switch e.tag {
		case tagMake:
			cameraMake = t.text(e)
		case tagModel:
			model = t.text(e)
		case tagOrientation:
			if e.typ == 3 && e.count == 1 {
				if o := int(t.order.Uint16(e.value)); o >= 1 && o <= 8 {
					x.Orientation = o
				}
			}
		case tagDateTime:
			fallback = t.text(e)
		case tagExifIFD:
			exifIFD, _ = t.offset(e)
		case tagGPSIFD:
			gpsIFD, _ = t.offset(e)
		}
	}
	x.Camera = model
	if cameraMake != "" && !strings.HasPrefix(strings.ToLower(model), strings.ToLower(strings.Fields(cameraMake + " x")[0])) {
		x.Camera = strings.TrimSpace(cameraMake + " " + model)
	}
	if len(x.Camera) > 120 {
		x.Camera = x.Camera[:120]
	}
	if exifIFD != 0 {
		for _, e := range t.entries(exifIFD) {
			if e.tag == tagTakenAt {
				x.TakenAt = exifTime(t.text(e))
			}
		}
	}
	if x.TakenAt == "" {
		x.TakenAt = exifTime(fallback)
	}
	if gpsIFD != 0 {
		x.Latitude, x.Longitude = t.gps(gpsIFD)
	}
	return x
}

func (t tiff) gps(offset uint32) (*float64, *float64) {
	var lat, lon float64
	var haveLat, haveLon bool
	latSign, lonSign := 1.0, 1.0
	for _, e := range t.entries(offset) {
		switch e.tag {
		case tagGPSLatRef:
			if strings.HasPrefix(t.text(e), "S") {
				latSign = -1
			}
		case tagGPSLonRef:
			if strings.HasPrefix(t.text(e), "W") {
				lonSign = -1
			}
		case tagGPSLat:
			lat, haveLat = t.coordinate(e)
		case tagGPSLon:
			lon, haveLon = t.coordinate(e)
		}
	}
	if !haveLat || !haveLon || lat > 90 || lon > 180 || math.IsNaN(lat) || math.IsNaN(lon) {
		return nil, nil
	}
	lat, lon = lat*latSign, lon*lonSign
	return &lat, &lon
}

// exifTime turns "2024:07:14 15:30:00" into "2024-07-14T15:30:00".
func exifTime(s string) string {
	v, err := time.Parse("2006:01:02 15:04:05", s)
	if err != nil || v.Year() < 1900 {
		return ""
	}
	return v.Format("2006-01-02T15:04:05")
}
