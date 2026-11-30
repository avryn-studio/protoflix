package main

// WebM (Matroska) Opus to Ogg Opus, with its tags: the same packets, nothing
// decoded. Ogg Opus carries tags that ffprobe reads on the stream (RFC 7845).

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

const (
	idSegment      = 0x18538067
	idTracks       = 0x1654AE6B
	idTrackEntry   = 0xAE
	idCodecID      = 0x86
	idCodecPrivate = 0x63A2
	idCluster      = 0x1F43B675
	idSimpleBlock  = 0xA3
	idBlockGroup   = 0xA0
	idBlock        = 0xA1
	idDiscard      = 0x75A2
)

type ebml struct {
	r   *bufio.Reader
	pos int64
}

func (e *ebml) byte() (byte, error) {
	b, err := e.r.ReadByte()
	if err == nil {
		e.pos++
	}
	return b, err
}

// vint reads a variable-length integer; id keeps its length marker.
func (e *ebml) vint(id bool) (uint64, int, error) {
	b, err := e.byte()
	if err != nil {
		return 0, 0, err
	}
	n := 1
	for mask := byte(0x80); n <= 8 && b&mask == 0; mask >>= 1 {
		n++
	}
	if n > 8 {
		return 0, 0, errors.New("webm: bad length")
	}
	v := uint64(b)
	if !id {
		v &= uint64(0xFF >> n)
	}
	for i := 1; i < n; i++ {
		c, err := e.byte()
		if err != nil {
			return 0, 0, err
		}
		v = v<<8 | uint64(c)
	}
	return v, n, nil
}

const unknownSize = -1

func (e *ebml) header() (id uint64, size int64, err error) {
	if id, _, err = e.vint(true); err != nil {
		return
	}
	s, n, err := e.vint(false)
	if err != nil {
		return
	}
	if s == 1<<(7*n)-1 {
		return id, unknownSize, nil
	}
	return id, int64(s), nil
}

func (e *ebml) read(n int64) ([]byte, error) {
	if n < 0 || n > 64<<20 {
		return nil, errors.New("webm: element too large")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(e.r, b)
	e.pos += n
	return b, err
}

func (e *ebml) skip(n int64) error {
	k, err := e.r.Discard(int(n))
	e.pos += int64(k)
	return err
}

// opusSamples is the length of a packet at 48 kHz, from its TOC (RFC 6716 §3.1).
func opusSamples(p []byte) int {
	if len(p) == 0 {
		return 0
	}
	cfg := p[0] >> 3
	var frame int
	switch {
	case cfg < 12:
		frame = []int{480, 960, 1920, 2880}[cfg&3]
	case cfg < 16:
		frame = []int{480, 960}[cfg&1]
	default:
		frame = []int{120, 240, 480, 960}[cfg&3]
	}
	switch p[0] & 3 {
	case 0:
		return frame
	case 1, 2:
		return 2 * frame
	default:
		if len(p) < 2 {
			return 0
		}
		return int(p[1]&0x3F) * frame
	}
}

type oggWriter struct {
	w       io.Writer
	serial  uint32
	seq     uint32
	granule int64
	packets [][]byte
	segs    int
	size    int
	err     error
}

func (o *oggWriter) page(flags byte, packets [][]byte, granule int64) {
	if o.err != nil {
		return
	}
	var lacing []byte
	body := 0
	for _, p := range packets {
		n := len(p)
		for n >= 255 {
			lacing = append(lacing, 255)
			n -= 255
		}
		lacing = append(lacing, byte(n))
		body += len(p)
	}
	h := make([]byte, 27, 27+len(lacing)+body)
	copy(h, "OggS")
	h[5] = flags
	binary.LittleEndian.PutUint64(h[6:], uint64(granule))
	binary.LittleEndian.PutUint32(h[14:], o.serial)
	binary.LittleEndian.PutUint32(h[18:], o.seq)
	h[26] = byte(len(lacing))
	h = append(h, lacing...)
	for _, p := range packets {
		h = append(h, p...)
	}
	binary.LittleEndian.PutUint32(h[22:], oggCRC(h))
	o.seq++
	_, o.err = o.w.Write(h)
}

func segments(p []byte) int { return len(p)/255 + 1 }

func (o *oggWriter) audio(p []byte) {
	if o.segs+segments(p) > 255 || o.size+len(p) > 8192 {
		o.flush(0)
	}
	o.packets = append(o.packets, p)
	o.segs += segments(p)
	o.size += len(p)
	o.granule += int64(opusSamples(p))
}

func (o *oggWriter) flush(flags byte) {
	if len(o.packets) == 0 && flags == 0 {
		return
	}
	o.page(flags, o.packets, o.granule)
	o.packets, o.segs, o.size = nil, 0, 0
}

var crcTable = func() (t [256]uint32) {
	for i := range t {
		r := uint32(i) << 24
		for range 8 {
			if r&0x80000000 != 0 {
				r = r<<1 ^ 0x04C11DB7
			} else {
				r <<= 1
			}
		}
		t[i] = r
	}
	return
}()

func oggCRC(b []byte) uint32 {
	var c uint32
	for _, x := range b {
		c = c<<8 ^ crcTable[byte(c>>24)^x]
	}
	return c
}

// long writes one packet that may span pages: a page holds 255 segments of
// 255 bytes at most. A page where no packet ends has no position (-1), and the
// next one continues it (RFC 3533). Only header packets are this long.
func (o *oggWriter) long(flags byte, p []byte, granule int64) {
	const most = 255 * 255
	for first := true; ; first = false {
		f := flags
		if !first {
			f = 0x01 // continued
		}
		if len(p) < most {
			o.page(f, [][]byte{p}, granule)
			return
		}
		o.raw(f, p[:most], -1)
		p = p[most:]
	}
}

// raw writes a page of 255 full segments, the start of a packet that goes on.
func (o *oggWriter) raw(flags byte, body []byte, granule int64) {
	if o.err != nil {
		return
	}
	h := make([]byte, 27, 27+255+len(body))
	copy(h, "OggS")
	h[5] = flags
	binary.LittleEndian.PutUint64(h[6:], uint64(granule))
	binary.LittleEndian.PutUint32(h[14:], o.serial)
	binary.LittleEndian.PutUint32(h[18:], o.seq)
	h[26] = 255
	for range 255 {
		h = append(h, 255)
	}
	h = append(h, body...)
	binary.LittleEndian.PutUint32(h[22:], oggCRC(h))
	o.seq++
	_, o.err = o.w.Write(h)
}

// pictureBlock is a cover as Vorbis comments carry it: a FLAC picture block,
// in base64 (METADATA_BLOCK_PICTURE). Type 3 is the front cover.
func pictureBlock(img []byte, mime string) string {
	var b []byte
	b = binary.BigEndian.AppendUint32(b, 3)
	b = binary.BigEndian.AppendUint32(b, uint32(len(mime)))
	b = append(b, mime...)
	b = binary.BigEndian.AppendUint32(b, 0) // no description
	for range 4 {
		b = binary.BigEndian.AppendUint32(b, 0) // width, height, depth, colours: unknown
	}
	b = binary.BigEndian.AppendUint32(b, uint32(len(img)))
	b = append(b, img...)
	return base64.StdEncoding.EncodeToString(b)
}

// opusTags is the comment header: tags sorted, keys in upper case.
func opusTags(tags map[string]string) []byte {
	vendor := "ProtoFlix"
	b := []byte("OpusTags")
	b = binary.LittleEndian.AppendUint32(b, uint32(len(vendor)))
	b = append(b, vendor...)
	keys := make([]string, 0, len(tags))
	for k, v := range tags {
		if v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(keys)))
	for _, k := range keys {
		c := strings.ToUpper(k) + "=" + tags[k]
		b = binary.LittleEndian.AppendUint32(b, uint32(len(c)))
		b = append(b, c...)
	}
	return b
}

// WebmToOgg copies the Opus packets of a WebM file into an Ogg Opus one, with
// its tags and, when there is one, its cover.
func WebmToOgg(r io.Reader, w io.Writer, tags map[string]string, cover []byte, coverMime string) error {
	if len(cover) > 0 {
		t := make(map[string]string, len(tags)+1)
		for k, v := range tags {
			t[k] = v
		}
		t["metadata_block_picture"] = pictureBlock(cover, coverMime)
		tags = t
	}
	e := &ebml{r: bufio.NewReaderSize(r, 1<<16)}
	o := &oggWriter{w: w, serial: 0x50464c58} // "PFLX"
	var head []byte
	codec := ""
	var discard int64 // nanoseconds the last block asks to drop
	// ends holds the end of each open master element; unknown sizes never end.
	var ends []int64
	for {
		for len(ends) > 0 && ends[len(ends)-1] >= 0 && e.pos >= ends[len(ends)-1] {
			ends = ends[:len(ends)-1]
		}
		id, size, err := e.header()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch id {
		case idSegment, idTracks, idTrackEntry, idCluster, idBlockGroup:
			end := int64(-1)
			if size != unknownSize {
				end = e.pos + size
			}
			ends = append(ends, end)
			continue
		}
		if size == unknownSize {
			return fmt.Errorf("webm: element %x of unknown size", id)
		}
		switch id {
		case idCodecID:
			b, err := e.read(size)
			if err != nil {
				return err
			}
			codec = string(b)
		case idCodecPrivate:
			if head, err = e.read(size); err != nil {
				return err
			}
		case idSimpleBlock, idBlock:
			b, err := e.read(size)
			if err != nil {
				return err
			}
			if codec != "A_OPUS" || len(head) < 19 || string(head[:8]) != "OpusHead" {
				return fmt.Errorf("webm: not Opus (%q)", codec)
			}
			if o.seq == 0 {
				o.page(0x02, [][]byte{head}, 0)
				o.long(0, opusTags(tags), 0)
			}
			// track number, timecode (2 bytes), flags
			_, n := uvarint(b)
			if n == 0 || len(b) < n+3 {
				return errors.New("webm: short block")
			}
			if b[n+2]&0x06 != 0 {
				return errors.New("webm: laced blocks are not handled")
			}
			o.audio(b[n+3:])
		case idDiscard:
			b, err := e.read(size)
			if err != nil {
				return err
			}
			discard = 0
			for _, x := range b {
				discard = discard<<8 | int64(x)
			}
		default:
			if err := e.skip(size); err != nil {
				return err
			}
		}
	}
	if o.seq == 0 {
		return errors.New("webm: no audio")
	}
	// The last page says where the sound ends, padding dropped.
	o.granule -= (discard*48000 + 5e8) / 1e9
	o.flush(0x04)
	return o.err
}

// uvarint reads an EBML vint (the block's track number).
func uvarint(b []byte) (uint64, int) {
	if len(b) == 0 {
		return 0, 0
	}
	n := 1
	for mask := byte(0x80); n <= 8 && b[0]&mask == 0; mask >>= 1 {
		n++
	}
	if n > 8 || len(b) < n {
		return 0, 0
	}
	v := uint64(b[0]) & uint64(0xFF>>n)
	for i := 1; i < n; i++ {
		v = v<<8 | uint64(b[i])
	}
	return v, n
}
