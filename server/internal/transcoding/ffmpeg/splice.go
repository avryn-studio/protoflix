package ffmpeg

import (
	"bytes"
	"encoding/binary"
	"io"
	"time"
)

// A file still downloading reaches FFmpeg through a pipe, which cannot be
// sought: FFmpeg would read the film from its start to the position, gigabytes
// for a 4K film, past the 30 s a request may take (seen on the Pixel: every
// seek and every resume timed out, 2026-11-11). For Matroska the server seeks
// itself: it gives FFmpeg the file's head (EBML header, segment info, tracks)
// and goes on from the cluster that starts just before the position, found by
// halving within what has arrived. A cluster starts with its own time: the
// demuxer reads on from there, and -ss after the input drops the seconds left.

const (
	idEBML        = 0x1A45DFA3
	idSegment     = 0x18538067
	idCluster     = 0x1F43B675
	idInfo        = 0x1549A966
	idTimecodeSc  = 0x2AD7B1
	idClusterTime = 0xE7
	idCRC32       = 0xBF
	idVoid        = 0xEC
	// clusterScan: how far ahead a cluster is looked for from a point.
	clusterScan = 32 << 20
)

// mkvSplice finds where a Matroska file's head ends (its first cluster) and
// the start of the last cluster before target, within the first have bytes.
// ok is false when the file is not one, or nothing fits.
func mkvSplice(r io.ReaderAt, have int64, target time.Duration) (head, from int64, ok bool) {
	head, scale, ok := mkvHead(r, have)
	if !ok {
		return 0, 0, false
	}
	at := func(off int64) (int64, time.Duration, bool) { return nextCluster(r, off, have, scale) }
	lo, hi := head, have
	best := head
	for i := 0; i < 40 && lo < hi; i++ {
		mid := lo + (hi-lo)/2
		off, t, ok := at(mid)
		if !ok {
			hi = mid
			continue
		}
		if t <= target {
			best, lo = off, off+1
		} else {
			hi = mid
		}
	}
	return head, best, true
}

// mkvHead reads the EBML header and the segment's elements up to its first
// cluster; scale is the segment's timecode scale.
func mkvHead(r io.ReaderAt, have int64) (head int64, scale time.Duration, ok bool) {
	id, size, n := element(r, 0)
	if id != idEBML || n == 0 {
		return 0, 0, false
	}
	off := int64(n) + size
	id, _, n = element(r, off)
	if id != idSegment || n == 0 {
		return 0, 0, false
	}
	off += int64(n)
	scale = time.Millisecond // Matroska's default
	for i := 0; i < 256 && off < have; i++ {
		id, size, n := element(r, off)
		if n == 0 {
			return 0, 0, false
		}
		if id == idCluster {
			return off, scale, true
		}
		if id == idInfo {
			if s, ok := infoScale(r, off+int64(n), size); ok {
				scale = s
			}
		}
		off += int64(n) + size
	}
	return 0, 0, false
}

// infoScale reads TimecodeScale (nanoseconds) inside the Info element.
func infoScale(r io.ReaderAt, off, size int64) (time.Duration, bool) {
	end := off + size
	for i := 0; i < 64 && off < end; i++ {
		id, sz, n := element(r, off)
		if n == 0 {
			return 0, false
		}
		if id == idTimecodeSc && sz > 0 && sz <= 8 {
			v, ok := readUint(r, off+int64(n), sz)
			return time.Duration(v), ok && v > 0
		}
		off += int64(n) + sz
	}
	return 0, false
}

// nextCluster finds the first cluster at or after off, within have, that
// opens with its time; it returns its offset and that time.
func nextCluster(r io.ReaderAt, off, have int64, scale time.Duration) (int64, time.Duration, bool) {
	mark := []byte{0x1F, 0x43, 0xB6, 0x75}
	buf := make([]byte, 1<<20)
	for scanned := int64(0); scanned < clusterScan && off < have; {
		n, _ := r.ReadAt(buf[:min(int64(len(buf)), have-off)], off)
		if n < 8 {
			return 0, 0, false
		}
		for i := 0; ; {
			j := bytes.Index(buf[i:n], mark)
			if j < 0 {
				break
			}
			at := off + int64(i+j)
			if t, ok := clusterTime(r, at, have, scale); ok {
				return at, t, true
			}
			i += j + 1
		}
		step := int64(n - 3) // a mark across the edge is found next time
		off, scanned = off+step, scanned+step
	}
	return 0, 0, false
}

// clusterTime reads a cluster's timecode, its first child but for a CRC-32
// or Void element before it (FFmpeg's muxer writes a CRC-32 first).
func clusterTime(r io.ReaderAt, at, have int64, scale time.Duration) (time.Duration, bool) {
	id, _, n := element(r, at)
	if id != idCluster || n == 0 {
		return 0, false
	}
	off := at + int64(n)
	for i := 0; i < 3; i++ {
		cid, csz, cn := element(r, off)
		if cn == 0 || off+int64(cn)+csz > have {
			return 0, false
		}
		switch cid {
		case idCRC32, idVoid:
			off += int64(cn) + csz
			continue
		case idClusterTime:
			if csz < 1 || csz > 8 {
				return 0, false
			}
			v, ok := readUint(r, off+int64(cn), csz)
			return time.Duration(v) * scale, ok
		}
		return 0, false
	}
	return 0, false
}

// element reads an EBML element's id and size at off; n is how many bytes
// they take, 0 when unreadable. An unknown size reads as a huge one.
func element(r io.ReaderAt, off int64) (id uint32, size int64, n int) {
	var b [12]byte
	got, _ := r.ReadAt(b[:], off)
	if got < 2 {
		return 0, 0, 0
	}
	il := vintLen(b[0])
	if il == 0 || il > 4 || il >= got {
		return 0, 0, 0
	}
	for i := 0; i < il; i++ {
		id = id<<8 | uint32(b[i])
	}
	sl := vintLen(b[il])
	if sl == 0 || il+sl > got {
		return 0, 0, 0
	}
	v := uint64(b[il] & (0xFF >> sl))
	all := v == uint64(0xFF>>sl)
	for i := 1; i < sl; i++ {
		v = v<<8 | uint64(b[il+i])
		all = all && b[il+i] == 0xFF
	}
	if all {
		return id, 1 << 62, il + sl // unknown: to the end
	}
	return id, int64(v), il + sl
}

// vintLen: the length of an EBML variable-size integer from its first byte.
func vintLen(b byte) int {
	for i := 0; i < 8; i++ {
		if b&(0x80>>i) != 0 {
			return i + 1
		}
	}
	return 0
}

func readUint(r io.ReaderAt, off, size int64) (uint64, bool) {
	var b [8]byte
	if n, _ := r.ReadAt(b[8-size:], off); int64(n) != size {
		return 0, false
	}
	return binary.BigEndian.Uint64(b[:]), true
}
