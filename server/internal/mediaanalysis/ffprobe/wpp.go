package ffprobe

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/storage"
)

// readWPP marks the HEVC video streams whose rows can be decoded in parallel
// (WPP): every picture parameter set of the stream's codec data says
// entropy_coding_sync. The processor then decodes such a stream by rows of
// one picture rather than by whole pictures: 10 to 16 % faster with as much
// processor or less (engine/ffmpeg/README.md, "Les fils du décodeur").
//
// One small ffprobe per HEVC stream, its codec data only (an hvcC record or
// Annex B units, a few hundred bytes). A bonus like readFirstFrame: a failure,
// or codec data without picture parameters (MPEG-TS), leaves WPP false, and the
// stream is decoded by whole pictures as before.
func (p *Prober) readWPP(ctx context.Context, root *storage.Root, rel string, a *ma.Analysis) {
	for i := range a.Streams {
		st := &a.Streams[i]
		if st.Kind != ma.Video || st.Codec != "hevc" {
			continue
		}
		c, cancel := context.WithTimeout(ctx, 30*time.Second)
		args := []string{"-hide_banner", "-v", "error", "-print_format", "json", "-select_streams", strconv.Itoa(st.Index),
			"-show_entries", "stream=extradata", "-show_data"}
		cmd, closeInput, err := p.command(c, root, rel, args)
		if err != nil {
			cancel()
			return
		}
		var stdout limitedBuffer
		stdout.max = 1 << 20
		cmd.Stdout = &stdout
		cmd.WaitDelay = 2 * time.Second
		err = cmd.Run()
		closeInput()
		cancel()
		if err == nil && !stdout.truncated {
			st.WPP = wppOfProbe(stdout.Bytes())
		}
	}
}

// wppOfProbe reads ffprobe's answer: the codec data as a hex dump.
func wppOfProbe(raw []byte) bool {
	var o struct {
		Streams []struct {
			Extradata string `json:"extradata"`
		} `json:"streams"`
	}
	if json.Unmarshal(raw, &o) != nil || len(o.Streams) != 1 {
		return false
	}
	data, ok := unhexdump(o.Streams[0].Extradata)
	return ok && hevcWPP(data)
}

// unhexdump reverses ffprobe's dump: lines "00000010: 0102 2000 ...  ascii".
func unhexdump(s string) ([]byte, bool) {
	var out []byte
	for _, line := range strings.Split(s, "\n") {
		_, rest, found := strings.Cut(line, ": ")
		if !found {
			continue
		}
		// 8 groups of 4 hex digits at most, then two spaces and the text.
		if i := strings.Index(rest, "  "); i >= 0 {
			rest = rest[:i]
		}
		b, err := hex.DecodeString(strings.ReplaceAll(rest, " ", ""))
		if err != nil {
			return nil, false
		}
		out = append(out, b...)
	}
	return out, len(out) > 0
}

// hevcWPP: the codec data holds at least one picture parameter set, and all
// of them set entropy_coding_sync_enabled_flag.
func hevcWPP(data []byte) bool {
	n, all := 0, true
	for _, nal := range hevcNALs(data) {
		if len(nal) < 3 || (nal[0]>>1)&0x3f != 34 { // PPS_NUT
			continue
		}
		wpp, ok := ppsWPP(unescape(nal[2:]))
		n++
		all = all && ok && wpp
	}
	return n > 0 && all
}

// hevcNALs splits an hvcC record (ISO/IEC 14496-15) or Annex B units.
func hevcNALs(d []byte) [][]byte {
	if len(d) >= 4 && (bytes.HasPrefix(d, []byte{0, 0, 1}) || bytes.HasPrefix(d, []byte{0, 0, 0, 1})) {
		var out [][]byte
		for _, u := range bytes.Split(d, []byte{0, 0, 1}) {
			if u = bytes.TrimRight(u, "\x00"); len(u) > 0 {
				out = append(out, u)
			}
		}
		return out
	}
	if len(d) < 23 || d[0] != 1 {
		return nil
	}
	var out [][]byte
	pos, arrays := 23, int(d[22])
	for a := 0; a < arrays; a++ {
		if pos+3 > len(d) {
			return out
		}
		count := int(d[pos+1])<<8 | int(d[pos+2])
		pos += 3
		for k := 0; k < count; k++ {
			if pos+2 > len(d) {
				return out
			}
			size := int(d[pos])<<8 | int(d[pos+1])
			pos += 2
			if pos+size > len(d) {
				return out
			}
			out = append(out, d[pos:pos+size])
			pos += size
		}
	}
	return out
}

// unescape removes the emulation prevention bytes (00 00 03).
func unescape(b []byte) []byte {
	out := make([]byte, 0, len(b))
	zeros := 0
	for _, c := range b {
		if zeros >= 2 && c == 3 {
			zeros = 0
			continue
		}
		if c == 0 {
			zeros++
		} else {
			zeros = 0
		}
		out = append(out, c)
	}
	return out
}

// ppsWPP reads a picture parameter set (H.265 7.3.2.3.1) as far as
// entropy_coding_sync_enabled_flag.
func ppsWPP(b []byte) (wpp, ok bool) {
	r := bitReader{b: b}
	r.ue()              // pps_pic_parameter_set_id
	r.ue()              // pps_seq_parameter_set_id
	r.bits(1)           // dependent_slice_segments_enabled_flag
	r.bits(1)           // output_flag_present_flag
	r.bits(3)           // num_extra_slice_header_bits
	r.bits(1)           // sign_data_hiding_enabled_flag
	r.bits(1)           // cabac_init_present_flag
	r.ue()              // num_ref_idx_l0_default_active_minus1
	r.ue()              // num_ref_idx_l1_default_active_minus1
	r.ue()              // init_qp_minus26 (se: same length)
	r.bits(1)           // constrained_intra_pred_flag
	r.bits(1)           // transform_skip_enabled_flag
	if r.bits(1) == 1 { // cu_qp_delta_enabled_flag
		r.ue() // diff_cu_qp_delta_depth
	}
	r.ue()    // pps_cb_qp_offset (se)
	r.ue()    // pps_cr_qp_offset (se)
	r.bits(1) // pps_slice_chroma_qp_offsets_present_flag
	r.bits(1) // weighted_pred_flag
	r.bits(1) // weighted_bipred_flag
	r.bits(1) // transquant_bypass_enabled_flag
	r.bits(1) // tiles_enabled_flag
	wpp = r.bits(1) == 1
	return wpp, !r.overrun
}

type bitReader struct {
	b       []byte
	pos     int // in bits
	overrun bool
}

func (r *bitReader) bit() uint32 {
	if r.pos >= len(r.b)*8 {
		r.overrun = true
		return 0
	}
	v := r.b[r.pos/8] >> (7 - r.pos%8) & 1
	r.pos++
	return uint32(v)
}

func (r *bitReader) bits(n int) uint32 {
	var v uint32
	for range n {
		v = v<<1 | r.bit()
	}
	return v
}

// ue reads an Exp-Golomb code (its value is not needed, only its length).
func (r *bitReader) ue() uint32 {
	zeros := 0
	for r.bit() == 0 {
		if r.overrun || zeros > 31 {
			r.overrun = true
			return 0
		}
		zeros++
	}
	return 1<<zeros - 1 + r.bits(zeros)
}
