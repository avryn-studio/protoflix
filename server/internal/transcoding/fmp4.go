package transcoding

import (
	"encoding/binary"
	"errors"
	"os"
	"time"
)

// The times a segment's samples carry, read from its own files as a browser
// or ExoPlayer reads them: a track's timescale in its init segment, and in the
// segment each fragment's tfdt, then trun's durations and composition
// offsets. A minimal reader of the boxes FFmpeg's fMP4 muxer writes: where the
// sound of a stopped part ends (soundEnd), and the joins' checks
// (TestProbeJoins).

var errNoSample = errors.New("transcoding: no sample of the track in the segment")

// boxes walks the boxes in b, calling f with each one's type and payload.
func boxes(b []byte, f func(typ string, payload []byte) bool) {
	for len(b) >= 8 {
		size := int(binary.BigEndian.Uint32(b))
		head := 8
		if size == 1 && len(b) >= 16 {
			size, head = int(binary.BigEndian.Uint64(b[8:])), 16
		} else if size == 0 {
			size = len(b)
		}
		if size < head || size > len(b) {
			return
		}
		if !f(string(b[4:8]), b[head:size]) {
			return
		}
		b = b[size:]
	}
}

// child: the payload of the first box of this type in b.
func child(b []byte, typ string) []byte {
	var out []byte
	boxes(b, func(t string, p []byte) bool {
		if t == typ {
			out = p
			return false
		}
		return true
	})
	return out
}

// trackOf reads an init segment: the ID, timescale and default sample
// duration (trex) of its first track of this kind ("vide", "soun").
func trackOf(init []byte, handler string) (id, timescale, defDur uint32, err error) {
	moov := child(init, "moov")
	boxes(moov, func(t string, trak []byte) bool {
		if t != "trak" {
			return true
		}
		mdia := child(trak, "mdia")
		if hdlr := child(mdia, "hdlr"); len(hdlr) < 12 || string(hdlr[8:12]) != handler {
			return true
		}
		tkhd, mdhd := child(trak, "tkhd"), child(mdia, "mdhd")
		if len(tkhd) < 24 || len(mdhd) < 24 {
			return true
		}
		if tkhd[0] == 1 {
			id = binary.BigEndian.Uint32(tkhd[20:])
		} else {
			id = binary.BigEndian.Uint32(tkhd[12:])
		}
		if mdhd[0] == 1 {
			timescale = binary.BigEndian.Uint32(mdhd[20:])
		} else {
			timescale = binary.BigEndian.Uint32(mdhd[12:])
		}
		return false
	})
	boxes(child(moov, "mvex"), func(t string, p []byte) bool {
		if t == "trex" && len(p) >= 16 && binary.BigEndian.Uint32(p[4:]) == id {
			defDur = binary.BigEndian.Uint32(p[12:])
			return false
		}
		return true
	})
	if id == 0 || timescale == 0 {
		return 0, 0, 0, errNoSample
	}
	return id, timescale, defDur, nil
}

// segTimes: in a segment, for one track, the earliest presentation time and
// the first decode time, and where its last sample ends, shown and decoded.
type segTimes struct{ firstPTS, firstDTS, endPTS, endDTS time.Duration }

// readTrackTimes reads one track's times (trackOf's handler) in a segment.
func readTrackTimes(initPath, segPath, handler string) (segTimes, error) {
	init, err := os.ReadFile(initPath)
	if err != nil {
		return segTimes{}, err
	}
	seg, err := os.ReadFile(segPath)
	if err != nil {
		return segTimes{}, err
	}
	track, scale, defDur, err := trackOf(init, handler)
	if err != nil {
		return segTimes{}, err
	}
	var first, firstDTS, end, endDTS int64
	found := false
	boxes(seg, func(t string, moof []byte) bool {
		if t != "moof" {
			return true
		}
		boxes(moof, func(t string, traf []byte) bool {
			if t != "traf" {
				return true
			}
			tfhd := child(traf, "tfhd")
			if len(tfhd) < 8 || binary.BigEndian.Uint32(tfhd[4:]) != track {
				return true
			}
			flags, at, dur := binary.BigEndian.Uint32(tfhd)&0xffffff, 8, defDur
			if flags&0x01 != 0 {
				at += 8
			}
			if flags&0x02 != 0 {
				at += 4
			}
			if flags&0x08 != 0 && len(tfhd) >= at+4 {
				dur = binary.BigEndian.Uint32(tfhd[at:])
			}
			var dts int64
			if tfdt := child(traf, "tfdt"); len(tfdt) >= 8 {
				if tfdt[0] == 1 && len(tfdt) >= 12 {
					dts = int64(binary.BigEndian.Uint64(tfdt[4:]))
				} else {
					dts = int64(binary.BigEndian.Uint32(tfdt[4:]))
				}
			}
			trun := child(traf, "trun")
			if len(trun) < 8 {
				return false
			}
			version, tf := trun[0], binary.BigEndian.Uint32(trun)&0xffffff
			count := int(binary.BigEndian.Uint32(trun[4:]))
			p := 8
			if tf&0x01 != 0 {
				p += 4
			}
			if tf&0x04 != 0 {
				p += 4
			}
			for i := 0; i < count; i++ {
				d, cto := int64(dur), int64(0)
				for _, bit := range []uint32{0x100, 0x200, 0x400, 0x800} {
					if tf&bit == 0 {
						continue
					}
					if len(trun) < p+4 {
						return false
					}
					v := binary.BigEndian.Uint32(trun[p:])
					p += 4
					switch bit {
					case 0x100:
						d = int64(v)
					case 0x800:
						if version == 1 {
							cto = int64(int32(v))
						} else {
							cto = int64(v)
						}
					}
				}
				if !found {
					firstDTS = dts
				}
				if pts := dts + cto; !found || pts < first {
					first = pts
				}
				if pts := dts + cto + d; !found || pts > end {
					end = pts
				}
				found = true
				dts += d
				endDTS = dts
			}
			return false
		})
		return true
	})
	if !found {
		return segTimes{}, errNoSample
	}
	at := func(v int64) time.Duration { return time.Duration(v * int64(time.Second) / int64(scale)) }
	return segTimes{at(first), at(firstDTS), at(end), at(endDTS)}, nil
}

// soundEnd: where the sound of a segment ends, as players read it.
func soundEnd(initPath, segPath string) (time.Duration, error) {
	t, err := readTrackTimes(initPath, segPath, "soun")
	return t.endPTS, err
}
