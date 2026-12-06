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

// readDetails completes the video streams the main probe leaves short, one
// small ffprobe per stream that needs it: the first frame of a picture that
// may be HDR (needsFirstFrame), and the codec data of HEVC (WPP, wpp.go).
// When a stream needs both, both come from the same run: an HDR HEVC film
// took three ffprobes, it takes two (PLAN-V2.md, A-1). The read interval
// counts packets over all selected streams, so each stream has its own run.
// A bonus: a failure leaves the stream as it was.
func (p *Prober) readDetails(ctx context.Context, root *storage.Root, rel string, a *ma.Analysis) {
	for i := range a.Streams {
		st := &a.Streams[i]
		frame, wpp := needsFirstFrame(*st), st.Kind == ma.Video && st.Codec == "hevc"
		if !frame && !wpp {
			continue
		}
		raw, ok := p.probeStream(ctx, root, rel, st.Index, frame, wpp)
		if !ok {
			return
		}
		if frame {
			applyFirstFrame(st, raw)
		}
		if wpp {
			st.WPP = wppOfProbe(raw)
		}
	}
}

// probeStream runs ffprobe on one stream: its first frame's colours and
// light levels, and/or its codec data as a hex dump. Without frame, no
// picture is decoded: -show_entries frame=... with no read interval would
// read the whole file.
func (p *Prober) probeStream(ctx context.Context, root *storage.Root, rel string, index int, frame, extradata bool) ([]byte, bool) {
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := []string{"-hide_banner", "-v", "error", "-print_format", "json", "-select_streams", strconv.Itoa(index)}
	var entries []string
	if extradata {
		entries = append(entries, "stream=extradata")
	}
	if frame {
		args = append(args, "-read_intervals", "%+#1")
		entries = append(entries, "frame=color_primaries,color_transfer,color_space:frame_side_data=side_data_type,max_content,max_luminance")
	}
	args = append(args, "-show_entries", strings.Join(entries, ":"))
	if extradata {
		args = append(args, "-show_data")
	}
	cmd, closeInput, err := p.command(c, root, rel, args)
	if err != nil {
		return nil, false
	}
	defer closeInput()
	var stdout limitedBuffer
	stdout.max = 1 << 20
	cmd.Stdout = &stdout
	cmd.WaitDelay = 2 * time.Second
	if cmd.Run() != nil || stdout.truncated {
		return nil, true // this stream only: the next may still be read
	}
	return stdout.Bytes(), true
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
