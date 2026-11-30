package ffprobe

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/storage"
)

// needsFirstFrame: a picture of more than 8 bits whose colours the stream does
// not state may well be HDR. Taken for SDR, it would be converted with wrong
// colours and no warning. Some versions of ffprobe (9.0.2) leave them unknown
// at stream level on files whose frames carry them.
//
// HDR10 asks too: its peak often lies in the frames alone.
func needsFirstFrame(st ma.Stream) bool {
	return st.Kind == ma.Video && st.BitDepth > 8 && (st.ColorTransfer == "" || st.ColorTransfer == "smpte2084")
}

// readFirstFrame completes such a stream from its first frame. It is a
// bonus: a failure leaves the stream as it was.
func (p *Prober) readFirstFrame(ctx context.Context, root *storage.Root, rel string, a *ma.Analysis) {
	for i := range a.Streams {
		if !needsFirstFrame(a.Streams[i]) {
			continue
		}
		c, cancel := context.WithTimeout(ctx, 30*time.Second)
		args := []string{"-hide_banner", "-v", "error", "-print_format", "json", "-read_intervals", "%+#1",
			"-select_streams", strconv.Itoa(a.Streams[i].Index), "-show_entries",
			"frame=color_primaries,color_transfer,color_space:frame_side_data=side_data_type,max_content,max_luminance"}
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
			applyFirstFrame(&a.Streams[i], stdout.Bytes())
		}
	}
}

// applyFirstFrame reads ffprobe's answer about one frame. A stream already
// known as Dolby Vision stays so.
func applyFirstFrame(st *ma.Stream, raw []byte) {
	var o struct {
		Frames []struct {
			ColorPrimaries string `json:"color_primaries"`
			ColorTransfer  string `json:"color_transfer"`
			ColorSpace     string `json:"color_space"`
			SideData       []struct {
				MaxContent   float64 `json:"max_content"`
				MaxLuminance string  `json:"max_luminance"`
			} `json:"side_data_list"`
		} `json:"frames"`
	}
	if json.Unmarshal(raw, &o) != nil || len(o.Frames) == 0 {
		return
	}
	f := o.Frames[0]
	if st.ColorPrimaries == "" {
		st.ColorPrimaries = known(f.ColorPrimaries)
	}
	if st.ColorSpace == "" {
		st.ColorSpace = known(f.ColorSpace)
	}
	for _, sd := range f.SideData {
		if sd.MaxContent > 0 {
			st.HDRPeakNits = sd.MaxContent
			break // read first, as FFmpeg's tonemap does
		}
		if nits := fraction(sd.MaxLuminance); nits > 0 {
			st.HDRPeakNits = nits
		}
	}
	if st.ColorTransfer != "" {
		return
	}
	st.ColorTransfer = known(f.ColorTransfer)
	if st.HDR != ma.DolbyVision {
		st.HDR, _ = hdr(st.ColorTransfer, nil)
	}
}

// fraction reads ffprobe's "10000000/10000".
func fraction(s string) float64 {
	n, d, ok := strings.Cut(s, "/")
	if !ok {
		return 0
	}
	num, err1 := strconv.ParseFloat(n, 64)
	den, err2 := strconv.ParseFloat(d, 64)
	if err1 != nil || err2 != nil || den <= 0 {
		return 0
	}
	return num / den
}
