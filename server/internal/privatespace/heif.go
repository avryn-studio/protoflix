package privatespace

import (
	"encoding/binary"
	"io"
)

// HEIF (HEIC) keeps its EXIF as an item: the meta box lists it in iinf, says
// where its bytes are in iloc, and the bytes start with the offset of the TIFF
// header. Like a JPEG, the file is hostile: every size and offset is checked.

const (
	maxHEIFMeta = 1 << 20   // the meta box comes first, and is small
	maxHEIFExif = 256 << 10 // an EXIF block is a few kilobytes
)

// box is one ISO BMFF box: its type and its content, without its header.
type box struct {
	typ  string
	body []byte
}

// boxes splits b into boxes; it stops at the first that does not fit.
func boxes(b []byte) []box {
	var out []box
	for len(b) >= 8 {
		size := uint64(binary.BigEndian.Uint32(b))
		typ := string(b[4:8])
		head := uint64(8)
		switch size {
		case 0:
			size = uint64(len(b))
		case 1:
			if len(b) < 16 {
				return out
			}
			size, head = binary.BigEndian.Uint64(b[8:]), 16
		}
		if size < head || size > uint64(len(b)) {
			return out
		}
		out = append(out, box{typ: typ, body: b[head:size]})
		b = b[size:]
	}
	return out
}

func find(bs []box, typ string) ([]byte, bool) {
	for _, x := range bs {
		if x.typ == typ {
			return x.body, true
		}
	}
	return nil, false
}

// reader reads big-endian fields and remembers that one was missing.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) n(size int) uint64 {
	if size == 0 {
		return 0
	}
	if r.bad || size > len(r.b) || size > 8 {
		r.bad = true
		return 0
	}
	var v uint64
	for _, c := range r.b[:size] {
		v = v<<8 | uint64(c)
	}
	r.b = r.b[size:]
	return v
}

// exifItem finds the EXIF item's id in iinf.
func exifItem(iinf []byte) (uint32, bool) {
	r := &reader{b: iinf}
	version := r.n(1)
	r.n(3)
	if version == 0 {
		r.n(2)
	} else {
		r.n(4)
	}
	if r.bad {
		return 0, false
	}
	for _, e := range boxes(r.b) {
		if e.typ != "infe" {
			continue
		}
		er := &reader{b: e.body}
		v := er.n(1)
		er.n(3)
		var itemID uint64
		switch v {
		case 2:
			itemID = er.n(2)
		case 3:
			itemID = er.n(4)
		default:
			continue
		}
		er.n(2) // protection index
		if !er.bad && len(er.b) >= 4 && string(er.b[:4]) == "Exif" {
			return uint32(itemID), true
		}
	}
	return 0, false
}

// itemPlace finds where an item's bytes are, from iloc: one extent, in the
// file itself (construction method 0).
func itemPlace(iloc []byte, item uint32) (offset, length uint64, ok bool) {
	r := &reader{b: iloc}
	version := r.n(1)
	r.n(3)
	sizes := r.n(2)
	offSize, lenSize := int(sizes>>12), int(sizes>>8&0xF)
	baseSize, idxSize := int(sizes>>4&0xF), int(sizes&0xF)
	if version == 0 {
		idxSize = 0
	}
	var count uint64
	if version < 2 {
		count = r.n(2)
	} else {
		count = r.n(4)
	}
	for i := uint64(0); i < count && !r.bad; i++ {
		var id uint64
		if version < 2 {
			id = r.n(2)
		} else {
			id = r.n(4)
		}
		method := uint64(0)
		if version > 0 {
			method = r.n(2) & 0xF
		}
		ref := r.n(2)
		base := r.n(baseSize)
		extents := r.n(2)
		// Each extent must take bytes the box really holds: fields of size zero would make a loop of
		// 65535 turns per item cost nothing to ask for (audit V1, 3.6).
		if per := uint64(idxSize + offSize + lenSize); per == 0 {
			extents = min(extents, 1)
		} else if extents*per > uint64(len(r.b)) {
			return 0, 0, false
		}
		var first [2]uint64
		for j := uint64(0); j < extents && !r.bad; j++ {
			r.n(idxSize)
			off, l := r.n(offSize), r.n(lenSize)
			if j == 0 {
				first = [2]uint64{off, l}
			}
		}
		if r.bad {
			return 0, 0, false
		}
		if uint32(id) == item {
			if method != 0 || ref != 0 || extents != 1 {
				return 0, 0, false
			}
			return base + first[0], first[1], true
		}
	}
	return 0, 0, false
}

// readHEIFExif reads a HEIF file's EXIF; the zero value when there is none.
// Orientation is left out: a HEIF file is turned by its own properties, which
// the decoder applies, and the EXIF tag only repeats them.
func readHEIFExif(f io.ReaderAt, size int64) Exif {
	head := make([]byte, min(size, maxHEIFMeta))
	n, _ := f.ReadAt(head, 0)
	top := boxes(head[:n])
	meta, ok := find(top, "meta")
	if !ok || len(meta) < 4 {
		return Exif{}
	}
	inner := boxes(meta[4:]) // version and flags
	iinf, ok1 := find(inner, "iinf")
	iloc, ok2 := find(inner, "iloc")
	if !ok1 || !ok2 {
		return Exif{}
	}
	item, ok := exifItem(iinf)
	if !ok {
		return Exif{}
	}
	off, length, ok := itemPlace(iloc, item)
	if !ok || length < 4 || length > maxHEIFExif || off >= uint64(size) || length > uint64(size)-off {
		return Exif{}
	}
	b := make([]byte, length)
	if _, err := f.ReadAt(b, int64(off)); err != nil {
		return Exif{}
	}
	skip := uint64(binary.BigEndian.Uint32(b))
	if skip > length-4 {
		return Exif{}
	}
	x := parseTIFF(b[4+skip:])
	x.Orientation = 0
	return x
}
