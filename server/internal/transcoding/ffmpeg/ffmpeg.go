// Package ffmpeg runs transcoding specs with the ffmpeg binary. It is the
// only place that knows FFmpeg's syntax for files of the libraries
// (docs/security/transcoder-hardening.md):
//
//   - arguments are built from a typed spec, never through a shell;
//   - on Linux and macOS the file is opened by the server through the
//     source's os.Root and handed over as descriptor 3 ("-fd 3 -i fd:",
//     "-protocol_whitelist fd"): ffmpeg sees no path and cannot open
//     anything else as input. On Windows a checked path is used;
//   - outputs have fixed names, relative to the run's directory;
//   - video is encoded with libx264 only after a self-test proves it works;
//   - the process gets a minimal environment, dies with the server on
//     Linux, and its stderr is bounded.
package ffmpeg

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/platform/mediaexec"
	"protoflix/server/internal/platform/readahead"
	"protoflix/server/internal/transcoding"
)

// Segment target: remuxing can only cut on existing keyframes, so real
// segments vary around it. A player waits for a whole first segment, at the
// start and after each seek: short ones answer sooner.
//
// A minute is read at once for the player to have room, then a little faster
// than real time: nothing works for a part of the film nobody may reach.
const (
	segmentSeconds = "2"
	// firstSegmentSeconds: the first segment is shorter (engine/ffmpeg,
	// patch 0020), so the player has its first picture sooner, at the start
	// and after each seek: 0.43 to 0.51 s sooner for a 4K film converted to
	// 1080p by the processor (engine/ffmpeg/README.md, the first segment).
	// An FFmpeg without the patch makes 2 s segments as before.
	firstSegmentSeconds = "1"
	// keyFrames: a keyframe at 0 and 1 s, then every segmentSeconds (2, 4,
	// 6...), where the segments begin.
	keyFrames    = "expr:gte(t,if(lt(n_forced,2),n_forced,2*(n_forced-1)))"
	readRate     = "1.5"
	burstSeconds = "60"
	stopGrace    = 3 * time.Second
)

// Engine runs ffmpeg.
type Engine struct {
	Path string // absolute path of the binary
	// ReadAhead reads in front of a conversion on slow disks (ADR 0029).
	// Nil: off.
	ReadAhead *readahead.Manager
	// ReserveDir: where reserves wait (reserve.go), the conversions' root.
	// Empty: beside the run that makes one, and none from Wake.
	ReserveDir string
	// CacheDir keeps what the Nvidia driver compiled, from a start of the
	// server to the next (cudacache.go). Empty: a temporary folder.
	CacheDir string

	testEnv []string // added to the environment of the self-tests
}

var _ transcoding.Engine = Engine{}

// Args builds the arguments after the input. Exported for tests and
// diagnostics.
func Args(spec transcoding.Spec) []string {
	var a []string
	if spec.VideoIndex >= 0 {
		switch {
		case spec.Encode != nil && spec.Encode.BurnSubtitle != nil && spec.Encode.BurnStyled != nil:
			a = append(a, "-filter_complex", styledGraph(spec.VideoIndex, spec.Seek.Seconds(), *spec.Encode), "-map", "[v]")
			a = append(a, codecArgs(*spec.Encode)...)
		case spec.Encode != nil && cardBurn(*spec.Encode):
			v := "[0:" + strconv.Itoa(spec.VideoIndex) + "]"
			a = append(a, "-filter_complex", cardBurnGraph(v, "[0:"+strconv.Itoa(*spec.Encode.BurnSubtitle)+"]", *spec.Encode), "-map", "[v]")
			a = append(a, cardBurnCodec(*spec.Encode)...)
		case spec.Encode != nil && spec.Encode.BurnSubtitle != nil:
			a = append(a, "-filter_complex", burnGraph(spec.VideoIndex, *spec.Encode), "-map", "[v]")
			a = append(a, codecArgs(*spec.Encode)...)
		case spec.Encode != nil:
			a = append(a, "-map", "0:"+strconv.Itoa(spec.VideoIndex))
			a = append(a, encodeArgs(*spec.Encode)...)
		default:
			a = append(a, "-map", "0:"+strconv.Itoa(spec.VideoIndex))
			a = append(a, "-c:v", "copy")
			if spec.VideoCodec == "hevc" {
				a = append(a, "-tag:v", "hvc1") // required by Safari in fMP4
			}
			if spec.VideoCodec == "mpeg4" {
				// DivX's "packed" B-frames (two pictures in one packet, then an
				// empty one) are not valid in MP4: one picture per packet. The
				// filter leaves an unpacked stream as it is.
				a = append(a, "-bsf:v", "mpeg4_unpack_bframes")
			}
		}
	}
	if spec.AudioIndex >= 0 {
		a = append(a, "-map", "0:"+strconv.Itoa(spec.AudioIndex))
		if spec.AudioCopy {
			a = append(a, "-c:a", "copy")
			if d, ok := soundJoin(spec); ok {
				// Where the previous part's sound ends (Part.SoundEnd), up to
				// a keyframe interval before the picture's start: the packets
				// before that point are dropped, those after it kept. The
				// filter sees the times counted from the seek.
				a = append(a, "-copypriorss:a", "1",
					"-bsf:a", "noise=drop=lt(pts*tb\\,"+strconv.FormatFloat((d-time.Millisecond).Seconds(), 'f', 6, 64)+")")
			} else if (spec.Seek > 0 || startsAtZero(spec)) && spec.Follow == nil && spec.Encode != nil {
				// A seek starts at the keyframe before it: the converted
				// picture is cut to the position, a copied sound was not. A
				// part after a stop ahead then began its sound up to a keyframe
				// interval early (5 s of Forrest on the RTX), over the previous
				// part's: the TV's player reset its sound and the picture stood
				// still 5 s (2026-12-06). Not before the position, as the
				// picture: within one AAC frame. A first part at zero drops
				// what a file has before it, as no time may be negative there.
				a = append(a, "-copypriorss:a", "0")
			}
		} else {
			ch := max(spec.AudioChannels, 2)
			// FFmpeg's own default coder: nmr since 9.1, which beats the two-loop
			// one at 192 kb/s on all five excerpts scored (ViSQOL, up to +0.03 in
			// stereo, +0.04 to +0.10 in 5.1), keeps to its bitrate where two-loop
			// overshoots by up to 15 %, and is no slower, the Pixel's small cores
			// included. Before 9.1 the default is two-loop, chosen at step E
			// (engine/ffmpeg/README.md).
			f := downmixFilter(spec)
			if startsAtZero(spec) {
				f = strings.TrimPrefix(f+","+zeroAudio, ",")
			} else if d, ok := soundJoin(spec); ok {
				// The sound starts where the previous part's ends: silence up
				// to the picture's start, priming first.
				f = strings.TrimPrefix(f+","+fmt.Sprintf("aresample=48000,aresample=async=1:min_hard_comp=0.001:first_pts=%d",
					aacPriming+int64(math.Round(d.Seconds()*48000))), ",")
			}
			if f != "" {
				a = append(a, "-af", f)
			}
			rate := spec.AudioBitrate
			if rate <= 0 {
				rate = transcoding.AACBitrate(ch)
			}
			a = append(a, "-c:a", "aac", "-ac", strconv.Itoa(ch), "-b:a", strconv.FormatInt(rate, 10))
			a = append(a, transcoding.AACRateArgs(spec.AudioSampleRate)...)
			// One thread for the sound when the picture is converted too: the
			// picture sets the pace, and the AAC encoder's threads (patches 0028
			// to 0030) only took the processor from it. On an Intel N100, 30 s of
			// 4K to 1080p with 5.1 sound: 3.68 s either way, 4.71 s of processor
			// against 7.88 s with its own choice (Jellyfin: 4.79). With the
			// picture copied, the sound is what the client waits for: all of
			// them (engine/ffmpeg/README.md, 2026-11-29).
			if spec.VideoIndex >= 0 && spec.Encode != nil {
				a = append(a, "-threads:a", "1")
			}
		}
	}
	a = append(a, "-sn", "-dn", "-map_metadata", "-1", "-map_chapters", "-1")
	if startsAtZero(spec) {
		a = append(a, "-avoid_negative_ts", "disabled")
	}
	a = append(a, partArgs(spec.Part)...)
	a = append(a, resizeArgs(spec)...)
	n := 0
	if spec.Part != nil {
		n = spec.Part.N
	}
	return append(a,
		"-f", "hls", "-hls_time", segmentSeconds, "-hls_init_time", firstSegmentSeconds, "-hls_playlist_type", "event", "-hls_list_size", "0",
		"-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", transcoding.InitPart(n),
		"-hls_segment_filename", "seg%05d.m4s",
		"-hls_flags", "independent_segments+temp_file",
		// Chrome's MSE ignores edit lists: any shift between the tracks must be
		// in the segments' own times. After a seek both start at the keyframe
		// (-noaccurate_seek, in prefix), so there is none left to carry.
		"-hls_segment_options", segmentOptions(spec.Part, resizesInRun(spec) || startsAtZero(spec)),
		transcoding.PlaylistPart(n))
}

// startsAtZero: a converted picture's first part, whose first picture is
// shown and decoded at its start. By default the muxer moves the whole part
// later until no decoding time is negative: by NVENC's B-frames, 3 pictures
// with p4 (0.125 s at 23.976), one with p3. The sound stayed at zero, so the
// first part of every NVENC playback showed its picture about 0.1 s after its
// sound, and the next part, which starts exactly at its place, overlapped it
// (engine/ffmpeg/README.md, 2026-12-06). Written as the parts after it
// (negative_cts_offsets) and not moved (-avoid_negative_ts disabled), its
// first picture is at 0. The sound must not start before zero then: the AAC
// encoder's priming would put it 13 ms early, a time players would read as
// enormous. It starts at zero, priming first, as after a seek (alignAudio).
// Copied sound keeps its own times, from zero (-copypriorss:a 0). It was left
// out at first: its part's picture then started 0.125 s after its sound,
// which Media3 shifts back as a whole to the playlist's zero while the next
// part is not shifted, so at the first join the TV's sound moved by as much
// (2026-12-06).
func startsAtZero(spec transcoding.Spec) bool {
	return spec.Encode != nil && spec.VideoIndex >= 0 && spec.Follow == nil && (spec.Part == nil || spec.Part.N <= 0)
}

// soundJoin: how far from the part's start its sound must start, to follow
// the previous part's (Part.SoundEnd), when known and under a second away.
func soundJoin(spec transcoding.Spec) (time.Duration, bool) {
	p := spec.Part
	if p == nil || p.N <= 0 || p.SoundEnd <= 0 || spec.Encode == nil || spec.Follow != nil {
		return 0, false
	}
	d := p.SoundEnd - p.TimeOffset
	return d, d > -time.Second && d < time.Second && d != 0
}

// zeroAudio starts converted sound at zero, priming first (startsAtZero). The
// first pass fixes the rate: first_pts counts samples at 48 kHz.
var zeroAudio = fmt.Sprintf("aresample=48000,aresample=async=1:min_hard_comp=0.001:first_pts=%d", aacPriming)

// partArgs: a run that continues a playlist at a lower size (the Manager's
// "never pause" setting) numbers its segments after the last one kept, and
// its times follow theirs: shifted by the media time before it, and kept as
// they are by the fMP4 muxer (frag_discont; negative_cts_offsets keeps the
// pictures' times as in the first part, B-frames included). Brought to zero
// instead, they left a gap of two frames at the joint, where hls.js froze the
// picture for 3 s (Chrome, 2026-11-30); continuous, it plays through.
func partArgs(p *transcoding.Part) []string {
	if p == nil || p.N <= 0 {
		return nil
	}
	return []string{"-output_ts_offset", strconv.FormatFloat(p.TimeOffset.Seconds(), 'f', 6, 64),
		"-start_number", strconv.Itoa(p.FirstSegment)}
}

// segmentOptions: the fMP4 muxer's options, those of a part continuing a
// playlist keeping its times (partArgs), or of a run whose size may be
// lowered while it goes on: from its start, so that the times after the
// change follow those before it, as across parts.
func segmentOptions(p *transcoding.Part, inRun bool) string {
	if (p == nil || p.N <= 0) && !inRun {
		return "use_editlist=0"
	}
	return "use_editlist=0:movflags=+frag_discont+negative_cts_offsets"
}

// reinitFile: in the run's folder, the lines that lower its size while it
// runs (engine/ffmpeg patch 0090). Written by the server, read by FFmpeg at
// most every 100 ms; absent until the first change, which is no error.
const reinitFile = "reinit.txt"

// resizeMargin: how far past what the run has written (-progress's out_time)
// its size may change. FFmpeg's filters work ahead of that by the encoder's
// delay (x264's lookahead of 20 pictures, its frame threads, B-frames) and
// the progress comes once a second. A change asked for a time the filters
// have passed applies at the next picture, cutting a shorter segment: still
// correct, off the grid. Every frame until the change is made at the size
// that does not keep up: on the laptop (Parfaits 1080p, 2 threads shared),
// 1.5 s put both changes on the grid and the player waited 7.8 s in 2 min,
// against 10.2 s with 3 s and 11.3 s with the restart (engine/ffmpeg/README.md).
// A variable for the trial (keepup_trial_test.go).
var resizeMargin = 1500 * time.Millisecond

// Segment lengths as durations: firstSegmentSeconds, then segmentSeconds.
const (
	firstSegment  = 1 * time.Second
	segmentLength = 2 * time.Second
)

// resizesInRun: the run is started so that its size can be lowered while it
// goes on (transcoding.KeepUp.InRun): an encode on the processor, whose
// output FFmpeg can scale again. A card's frames cannot be; burnt subtitles
// (a complex graph) are not tried; tones only with the whole chain given
// again (KeepUp.Graph, patch 0103), else they would stay at the planned size
// (transcoding's Manager.inRun).
func resizesInRun(spec transcoding.Spec) bool {
	e := spec.Encode
	return spec.KeepUp != nil && spec.KeepUp.InRun && (spec.Part == nil || spec.Part.N <= 0) && spec.VideoIndex >= 0 &&
		e != nil && e.Hardware == "" && !e.Hybrid && !e.HWDecode && e.BurnSubtitle == nil &&
		(spec.KeepUp.Graph || !e.ToneMap && !e.SoftToneMap)
}

// resizeArgs: the file FFmpeg reads the changes from, and Lanczos for the
// scaling it then adds after our filters. With its default (bicubic), the
// picture reduced twice lost 3 dB of luma against one reduction; with
// Lanczos it gains 2.3 dB (Forrest 4K to 960×400, engine/ffmpeg/README.md,
// P-2). Our own filters name their scaler: only that one is affected.
func resizeArgs(spec transcoding.Spec) []string {
	if !resizesInRun(spec) {
		return nil
	}
	return []string{"-protoflix_reinit_file", reinitFile, "-sws_flags", "lanczos"}
}

// segmentBoundary is the first segment boundary at or after t, in the run's
// own time: 0, firstSegment, then every segmentLength (2, 4, 6...), where
// keyFrames puts the keyframes and the segments begin.
func segmentBoundary(t time.Duration) time.Duration {
	switch {
	case t <= 0:
		return 0
	case t <= firstSegment:
		return firstSegment
	}
	return (t + segmentLength - 1) / segmentLength * segmentLength
}

// processorGraph: the picture's filters on the processor, as -vf, and as a
// change within the run gives them again at its new size (graphLine).
func processorGraph(e transcoding.VideoEncode) string {
	return strings.Join(append(pictureFilters(e), finalFormat(e)), ",")
}

// graphLine gives the change on the next line the whole filter chain
// (engine/ffmpeg patch 0103): taken as is, to the end of the line.
func graphLine(graph string) string { return "@graph " + graph + "\n" }

// reinitLine asks FFmpeg (-protoflix_reinit_file) for a smaller picture from
// the run's own time at: the size, and the bitrate cap as codecArgs gives it
// (maxrate, bufsize twice that; b along, which x264's CRF overrides). The
// encoder is restarted on the frames from there, its other options kept.
func reinitLine(at time.Duration, width, height int, bitrate int64) string {
	return fmt.Sprintf("pts=%d|video_size=%dx%d:b=%d:maxrate=%d:bufsize=%d:force_reinit=1\n",
		at.Microseconds(), width, height, bitrate, bitrate, bitrate*2)
}

// encodeArgs: H.264 High, 8 bits. A keyframe at each segment boundary
// makes every segment start cleanly; a bounded rate protects the client
// (CRF would follow the picture, not the link).
func encodeArgs(e transcoding.VideoEncode) []string {
	if g, ok := hybridCard(e); ok {
		return hybridEncodeArgs(g)
	}
	if nvidiaGPUFrames(e) {
		return append([]string{"-vf", strings.Join(nvidiaFilters(e), ",")}, codecArgs(e)...)
	}
	if nvidiaUploadedTones(e) {
		return append([]string{"-vf", strings.Join(nvidiaUploadedFilters(e), ",")}, codecArgs(e)...)
	}
	if vulkanCardTones(e) {
		return append([]string{"-vf", strings.Join(vulkanFilters(e), ",")}, codecArgs(e)...)
	}
	if qsvEncode(e) {
		f := vaapiFilters(e)
		if vulkanVAAPITones(e) {
			f = vulkanVAAPIFilters(e)
		}
		return append([]string{"-vf", strings.Join(append(f, qsvFiltersFor(e)...), ",")}, qsvCodec(e)...)
	}
	if vulkanVAAPITones(e) {
		return append([]string{"-vf", strings.Join(vulkanVAAPIFilters(e), ",")}, codecArgs(e)...)
	}
	if vaapiGPUFrames(e) {
		return append([]string{"-vf", strings.Join(vaapiFilters(e), ",")}, codecArgs(e)...)
	}
	return append([]string{"-vf", processorGraph(e)}, codecArgs(e)...)
}

// finalFormat: what the encoder takes without a copy. VAAPI's takes pictures
// on the card only.
func finalFormat(e transcoding.VideoEncode) string {
	if _, ok := vaapiDevice(e.Hardware); ok {
		return "format=nv12,hwupload"
	}
	if e.Hardware == hardwareGS101 || e.Hardware == hardwareNVIDIA {
		return "format=nv12"
	}
	return "format=yuv420p"
}

// deinterlace: bwdif rather than yadif, as for live TV. As costly on x86, half
// as costly on ARM, where yadif has no vector code (the Pixel 6, 1080i: 22 s
// of processor for 30 s against 52 s, 2026-11-14); at least as sharp.
const deinterlace = "bwdif=mode=send_frame:deint=interlaced"

func pictureFilters(e transcoding.VideoEncode) []string {
	if e.Hardware == hardwareGS101 && !e.SoftToneMap {
		return gs101Filters(e)
	}
	if vaapiHardTones(e) {
		// Mapped on the card, brought to memory for what is drawn there.
		return append(vaapiFilters(e), "hwdownload", "format=nv12")
	}
	filters := []string{}
	if e.Deinterlace {
		filters = append(filters, deinterlace)
	}
	if e.SoftToneMap {
		// Scaled first: tones cost by the pixel, and a 4K picture has four
		// times those of the output.
		scale := softScale(e, true)
		if nvidiaGPUScaled(e) {
			scale = nvidiaScaleAndDownload(e)
		}
		if vaapiGPUScaled(e) {
			scale = vaapiScaleAndDownload(e)
		}
		if e.ToneFilter {
			return append(filters, scale, toneFilter(e))
		}
		if usesToneTable(e) {
			return append(filters, scale, toneTableFilter)
		}
		return append(filters, scale, toneMapChain)
	}
	return append(filters, softScale(e, e.ZScale))
}

// softScale reduces the picture on the processor. zscale does it about four
// times faster than scale, which works on one core (measured from 4K to
// 1080p: 0.4 s against 1.8 s for 30 s of film), with the same bicubic.
// The tone filters need zscale, so it is there whenever they are.
func softScale(e transcoding.VideoEncode, zscale bool) string {
	if zscale {
		return "zscale=w=" + strconv.Itoa(e.Width) + ":h=" + strconv.Itoa(e.Height) + ":f=bicubic"
	}
	return "scale=" + strconv.Itoa(e.Width) + ":" + strconv.Itoa(e.Height) + ":flags=bicubic"
}

// burnGraph draws a bitmap subtitle track over the picture, once at its
// output size: letters are not scaled twice.
//
// A subtitle canvas keeps the disc's shape while rips crop the picture: 1080
// lines of canvas on a 1920×800 film, cropped equally top and bottom. It is
// fitted to the width, not squeezed. Centred, it would be exact, but text set
// in the disc's black bar would fall off the picture; at the bottom, ordinary
// text rides far too high (seen on real films). Three quarters of the way
// keeps both on the picture, a little higher than on the disc. An SD canvas
// (720×576) is stored anamorphic, and fills the picture.
func burnGraph(video int, e transcoding.VideoEncode) string {
	w, h := strconv.Itoa(e.Width), strconv.Itoa(e.Height)
	return "[0:" + strconv.Itoa(video) + "]" + strings.Join(pictureFilters(e), ",") + "[base];" +
		"[0:" + strconv.Itoa(*e.BurnSubtitle) + "]scale=w=" + w + ":h='if(lt(iw/ih,1.6)," + h + "," + w + "*ih/iw)':flags=bicubic[sub];" +
		"[base][sub]overlay=x=(W-w)/2:y=(H-h)*3/4:eof_action=pass," + finalFormat(e) + "[v]"
}

func codecArgs(e transcoding.VideoEncode) []string {
	if e.Hardware == hardwareGS101 {
		return gs101Codec(e.Bitrate, e.HEVC)
	}
	if e.Hardware == hardwareNVIDIA {
		return nvidiaCodec(e)
	}
	if vulkanCardTones(e) {
		return vulkanCodec(e)
	}
	if _, ok := vaapiDevice(e.Hardware); ok {
		return vaapiCodec(e)
	}
	level := "4.1"
	switch {
	case e.Width > 2560 || e.Height > 1600:
		level = "5.1"
	case e.Width > 1920 || e.Height > 1088:
		level = "5.0"
	}
	// A constant quality under the bitrate the client was given, rather than
	// that bitrate on average: at equal bits, the average starved the hard
	// frames, up to 7 VMAF points lower on the worst 5 % (engine/ffmpeg/README.md,
	// step D, 2026-11-10). CRF 15 under the cap loses nowhere against the former
	// setting and gains up to 2.4 points on the worst frames, at about the same
	// bitrate. subme=4 added up to 2.4 more. Since 2026-11-29, subme=3 with
	// trellis=1 and me=dia instead: +0.44 VMAF on average and +1.07 on the
	// worst 5 % against subme=4 on 12 scenes at their cap, and 3 to 10 % faster
	// (Ryzen 5 5600H; 5 % on an Intel N100); above Jellyfin's own encode on
	// every 4K scene (engine/ffmpeg/README.md, the processor alone at equal
	// VMAF). softwareMaxHeight times it as it is. Since 2026-11-30, rc-lookahead=20
	// instead of veryfast's 10: with 10, the buffer under the cap is spent on easy
	// frames just before a hard passage (heart-50: 18 Mb/s in the first 0.5 s, then
	// starved), and the worst 5 % fell to Jellyfin's level (85.7 against 85.85).
	// With 20, +5.6 there on an Intel N100 (4 threads), nothing lost beyond noise
	// on its 14 other scenes; 12 threads, +1.2 to +2.2 on Heart but up to -1.0 on
	// the first second at a 3.5 Mb/s cap. 15 gained only +2.2 there on the N100
	// and +0.3 at 12 threads. Cost: about 1 % more time, and the first
	// segment about 0.4 s later on the N100 (engine/ffmpeg/README.md, the worst
	// frames of heart-50).
	// Since 2026-12-12, one B-frame at most, no split of a block but the 8x8
	// intra one, and subme=4 paid by what they save: x264 alone 30 % faster,
	// the whole chain 13 to 16 % on Heart 4K (Intel N100, Ryzen 5 5600H), the
	// VMAF level or better on average, at 8 Mb/s in 1080p as at 2 Mb/s in 720p.
	// No B-frame at all was faster still, and lost up to 0.9 under 2 Mb/s
	// (engine/ffmpeg/README.md, Heart on the processor).
	rate := strconv.FormatInt(e.Bitrate, 10)
	s := x264Settings[min(max(e.Faster, 0), len(x264Settings)-1)]
	return []string{"-c:v", "libx264", "-preset", s.preset, "-profile:v", "high", "-level:v", level,
		"-crf", x264CRF, "-maxrate", rate, "-bufsize", strconv.FormatInt(e.Bitrate*2, 10),
		"-threads", strconv.Itoa(encodeThreads()),
		"-force_key_frames", keyFrames,
		"-x264-params", s.params}
}

// x264Settings: the usual setting, then the faster ones (VideoEncode.Faster),
// for a processor that cannot keep up with it. On the Pixel 6's processor,
// 1080p to 720p, the whole conversion: 1.40× real time, 1.80×, 2.73×. Under a
// 2 Mb/s cap in 720p, the first loses 0.1 to 0.7 VMAF points on average and up
// to 3 on the worst images; superfast up to 2.5 and 8 (a fire scene). Behind
// real time, the player waits for the picture: worse than either
// (engine/ffmpeg/README.md, the faster settings).
// Those figures are of the settings before 2026-12-12. The second one was then
// veryfast as it is: slower than the first has become. The same with subme=1
// takes 39 % less time than it did and scores 0.5 VMAF higher on average.
var x264Settings = [...]struct{ preset, params string }{
	{"veryfast", "log-level=error:subme=4:trellis=1:me=dia:rc-lookahead=20:bframes=1:partitions=i8x8"},
	{"veryfast", "log-level=error:subme=1:trellis=1:me=dia:rc-lookahead=20:bframes=1:partitions=i8x8"},
	{"superfast", "log-level=error"},
}

// x264CRF is the quality of a software encode, under its bitrate cap.
const x264CRF = "15"

// encodeThreads: x264's threads for one encode, never x264's own choice.
// On Intel, one a core: on a 6-core, 12-thread Xeon E-2386G, 10 s of 4K HDR
// to 1080p took 3.6 s with 6 threads, and 13 to 17 s with x264's own choice of
// 18 (engine/ffmpeg/README.md, 2026-11-10). Elsewhere every thread: a Ryzen 5
// 5600H (6 cores, 12 threads) encoded 30 s of 4K to 1080p 11 % faster with 12
// than with 6, and never collapsed (2026-11-29). 16 at most.
func encodeThreads() int {
	c := hostCPU()
	n := c.logical
	if c.intel && c.cores > 0 {
		n = c.cores
	}
	return min(max(n, 2), 16)
}

// decodeThreads: the decoder's threads on the processor, half its logical
// processors, 2 to 6.
func decodeThreads() int { return min(max(hostCPU().logical/2, 2), 6) }

type cpuInfo struct {
	intel          bool
	logical, cores int
}

// hostCPU reads /proc/cpuinfo once: its vendor, and its cores as distinct
// (physical id, core id) pairs. Without it (not Linux, or hidden): every
// logical processor, as Go counts them.
var hostCPU = sync.OnceValue(func() cpuInfo {
	c := cpuInfo{logical: runtime.NumCPU()}
	b, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return c
	}
	c.intel, c.cores = parseCPUInfo(string(b))
	return c
})

func parseCPUInfo(s string) (intel bool, cores int) {
	seen := map[[2]string]bool{}
	var phys, core string
	for _, line := range strings.Split(s+"\n", "\n") {
		k, v, ok := strings.Cut(line, ":")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case !ok && strings.TrimSpace(line) == "":
			if core != "" {
				seen[[2]string{phys, core}] = true
			}
			phys, core = "", ""
		case k == "vendor_id":
			intel = intel || v == "GenuineIntel"
		case k == "physical id":
			phys = v
		case k == "core id":
			core = v
		}
	}
	return intel, len(seen)
}

// SelfTest encodes a few frames, to /dev/null equivalent, with the exact
// encoder and filters used for playback.
func (e Engine) SelfTest(ctx context.Context) error {
	if e.Path == "" {
		return transcoding.ErrStart
	}
	// Its version is asked once, here rather than at the first playback, which
	// waited 11 ms for it (Intel N100, 2026-11-30).
	mediaexec.EngineAtLeast(e.Path, 6, 0)
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=24", "-frames:v", "5"}
	args = append(args, encodeArgs(transcoding.VideoEncode{Width: 160, Height: 120, Bitrate: 5e5})...)
	cmd := exec.CommandContext(ctx, e.Path, append(args, "-f", "null", "-")...)
	cmd.Env = environment()
	setProcessOptions(cmd) // tried as it will really run
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: libx264: %s", transcoding.ErrFailed, firstLine(out))
	}
	return nil
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexByte(s, '\n'); i > 0 {
		s = s[:i]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

// prefix holds the options before the input.
func prefix(spec transcoding.Spec) []string {
	a := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-progress", "pipe:1", "-stats_period", "1",
		"-readrate", readRate, "-readrate_initial_burst", burstSeconds}
	var dec []string
	if e := spec.Encode; e != nil && e.Hardware == hardwareGS101 && e.HWDecode {
		if d := gs101Decoder(spec.VideoCodec); d != "" {
			dec = append(dec, "-c:v", d)
			dec = append(dec, gs101DecodeBuffers(spec.VideoCodec, *e)...)
			dec = append(dec, gs101DecoderOptions(spec.VideoCodec, *e)...)
		}
	}
	if e := spec.Encode; e != nil && e.Hardware == hardwareNVIDIA {
		dec = append(dec, nvidiaDecoderArgs(*e)...)
	}
	if e := spec.Encode; e != nil {
		dec = append(dec, vaapiDecoderArgs(*e)...)
	}
	if e := spec.Encode; e != nil && e.FrameQueue1 && (e.HWDecode || e.Hybrid) {
		if _, ok := vaapiDevice(e.Hardware); ok || e.Hardware == hardwareNVIDIA {
			a = append(a, "-frame_queue_size", "1") // Hardware.FrameQueue1
		}
	}
	if slices.Contains(dec, "-hwaccel") {
		// The card decodes: one decoder thread, as Jellyfin passes. With
		// FFmpeg's own choice, each thread holds a decoding context: 30 s of
		// 4K HDR10, the server's chains, 468 MB against 249 MB for FFmpeg on
		// the RTX, 331 against 112 MB on the Vega iGPU, and no slower (1.70
		// against 1.75 s; 5.68 against 5.80 s; engine/ffmpeg/README.md,
		// 2026-11-29).
		dec = append([]string{"-threads", "1"}, dec...)
	}
	if spec.Encode != nil && len(dec) == 0 {
		// Decoded and filtered on the processor: fewer threads than FFmpeg's
		// own choice, which burnt processor without going faster. 30 s of 4K
		// HDR10 to 1080p with x264 beside, Ryzen 5 5600H, median of 5: 10.73 s
		// and 115 s of processor by default, 10.25 s and 108 s with 6 and 2;
		// three at once, 32.2 s against 31.1 s (engine/ffmpeg/README.md,
		// 2026-11-29).
		dec = append(dec, "-threads", strconv.Itoa(decodeThreads()), "-filter_threads", "2")
		dec = append(dec, decoderThreadType(spec.Encode)...)
	}
	if spec.Encode != nil && spec.VideoCodec == "hevc" && !slices.Contains(dec, "-hwaccel") && !slices.Contains(dec, "-c:v") {
		// HEVC decoded on the processor: no deblocking or SAO on the pictures
		// nothing refers to, so the difference never spreads. Samsung 300E,
		// 4K, decode alone: 6.5 % less processor; the whole chain on a 10-bit
		// SDR film, 5 % less processor and 8 % less time. After x264 at the
		// server's settings, VMAF moves by -0.11 to +0.07 and CAMBI is equal or
		// better (engine/ffmpeg/README.md, DEC-1, 2026-12-05).
		dec = append(dec, "-skip_loop_filter", "noref")
	}
	a = append(a, dec...)
	if spec.Encode == nil && spec.VideoIndex >= 0 && spec.VideoCodec == "mpeg4" {
		// An AVI gives its pictures no presentation times: copied as they
		// are, MP4 got them in decoding order, the B-frames out of place
		// (XviD at 25 i/s, 2026-12-08). FFmpeg rebuilds them from the
		// stream's reordering.
		a = append(a, "-fflags", "+genpts")
	}
	if spec.Seek > 0 && spec.Follow == nil {
		if spec.VideoIndex >= 0 && spec.Encode == nil {
			// Copied video starts at the keyframe before the target. Converted
			// audio must start there too, not at the target: without an edit
			// list, the muxer would stretch its first sample over the gap, and
			// players that go by sample counts (Chrome) play it early by as much.
			// alignAudio then cuts it to the keyframe exactly.
			a = append(a, "-noaccurate_seek")
		}
		a = append(a, "-ss", strconv.FormatFloat(spec.Seek.Seconds(), 'f', 3, 64))
	}
	return a
}

// downmixFilter brings more channels to fewer at their standard levels
// (ITU-R BS.775: centre and surrounds at -3 dB into the fronts), "" when
// nothing is folded, and keeps the result from clipping. Into AAC, which takes
// floats, FFmpeg's -ac already folds at those levels (it scales the mix down
// by 7.7 dB only for integer output), but nothing stops a sum above full
// scale: the player would clip it. A limiter at -1 dBFS that compensates its
// own delay keeps a loud film whole and leaves the rest untouched
// (engine/ffmpeg/README.md, step E; same loudness as before on a real film).
func downmixFilter(spec transcoding.Spec) string {
	if !spec.AudioDownmix {
		return ""
	}
	layout := map[int]string{1: "mono", 2: "stereo", 6: "5.1", 8: "7.1"}[max(spec.AudioChannels, 2)]
	if layout == "" {
		return ""
	}
	clev := ""
	if spec.AudioVoiceBoost && layout == "stereo" {
		// The centre at 1.0 instead of 0.707: dialogue 3 LU above the rest,
		// on every extract measured (step E). The limiter still holds the peaks.
		clev = "center_mix_level=1:"
	}
	return "aresample=rematrix_maxval=8:" + clev + "out_chlayout=" + layout + ",alimiter=limit=0.891:level=false:latency=true"
}

// aacPriming is the silence FFmpeg's AAC encoder puts before the first real
// sample. Without an edit list, players play it.
const aacPriming = 1024 // samples

// alignAudio makes converted audio start exactly where the copied video does,
// at the decoding time of its first keyframe. Without an edit list, the muxer
// pulls each track's first sample to zero: audio starting a few hundredths
// later than the video (where the file's interleaving put it) would be played
// that much early by players that count samples (Chrome). So the times are
// the file's own (-copyts), shifted to zero at the keyframe, and the audio is
// padded with silence or cut to that instant, to the sample, minus the
// encoder's priming.
func alignAudio(before, after []string, at time.Duration) ([]string, []string) {
	const rate = 48000
	first := int64(math.Round(at.Seconds()*rate)) + aacPriming
	before = append(before, "-copyts")
	// One -af per stream: a downmix already there goes first in this one.
	chain := ""
	kept := make([]string, 0, len(after))
	for i := 0; i < len(after)-1; i++ {
		if after[i] == "-af" && i+1 < len(after)-1 {
			chain = after[i+1] + ","
			i++
			continue
		}
		kept = append(kept, after[i])
	}
	out := after[len(after)-1]
	after = append(kept,
		"-output_ts_offset", strconv.FormatFloat(-at.Seconds(), 'f', 6, 64),
		// The first pass fixes the rate: first_pts counts samples at 48 kHz.
		"-af", fmt.Sprintf("%saresample=%d,aresample=async=1:min_hard_comp=0.001:first_pts=%d", chain, rate, first),
		out)
	return before, after
}

// Start launches ffmpeg in dir. It lives until ctx ends or Stop.
func (e Engine) Start(ctx context.Context, spec transcoding.Spec, dir string) (transcoding.Run, error) {
	return e.start(ctx, spec, dir, nil)
}

// start: Start, with output, when not nil, in place of the conversion's own
// (the bench's decoding alone, StartDecode).
func (e Engine) start(ctx context.Context, spec transcoding.Spec, dir string, output []string) (transcoding.Run, error) {
	if e.Path == "" {
		return nil, transcoding.ErrStart
	}
	start := spec.Seek
	before, after := prefix(spec), Args(spec)
	if output != nil {
		after = output
	}
	if !mediaexec.EngineAtLeast(e.Path, 6, 1) {
		before = withoutReadRate(before)
	}
	// A conversion on the Nvidia card runs on the reserve when there is one,
	// its card already open (reserve.go); the reserve takes dir's place.
	var res *reserve
	var rs *reserves
	if output == nil && reservable(spec, before) {
		rs = reservesFor(e.Path)
		res = rs.take(e.Path, dir, e.ReserveDir)
	}
	if spec.Follow != nil && spec.Seek > 0 {
		// A pipe cannot be sought: FFmpeg drops what comes before the
		// position, as fast as it reads (no pace: it would take the film's own
		// time to get there). Copied video starts at the first keyframe after
		// it. Matroska is cut by the server to the cluster before it
		// (splice.go): FFmpeg counts from that cluster, and drops the rest.
		fl := *spec.Follow
		splice(spec, &fl)
		spec.Follow = &fl
		before = withoutReadRate(before)
		skip := spec.Seek - fl.At
		after = append([]string{"-ss", strconv.FormatFloat(skip.Seconds(), 'f', 3, 64)}, after...)
	}
	if spec.Follow == nil && spec.Remote == nil && spec.Seek > 0 && spec.VideoIndex >= 0 && spec.Encode == nil {
		if at, ok := e.firstFrame(ctx, spec); ok {
			start = at
			if spec.AudioIndex >= 0 && !spec.AudioCopy {
				before, after = alignAudio(before, after, at)
			}
		}
	}
	if spec.Encode != nil && usesToneTable(*spec.Encode) {
		if err := writeToneTable(dir, spec.Encode.TonePeakNits); err != nil {
			return nil, fmt.Errorf("%w: %v", transcoding.ErrStart, err)
		}
	}
	var fonts string
	if spec.Encode != nil && spec.Encode.BurnStyled != nil {
		err := copyStyled(dir, *spec.Encode.BurnStyled)
		if err == nil {
			fonts, err = fontConfig(dir)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", transcoding.ErrStart, err)
		}
	}
	if res != nil {
		var env []string
		if fonts != "" {
			env = append(env, fonts)
		}
		return e.startReserved(ctx, res, rs, spec, before, after, env, start, dir)
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd, closeInput, err := command(ctx, e.Path, spec, before, after)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("%w: %v", transcoding.ErrUnreadable, err)
	}
	defer closeInput()
	// FFmpeg's descriptor and the server's copy share one position: the
	// read-ahead follows it without asking anything.
	stopReadAhead := func() {}
	if len(cmd.ExtraFiles) > 0 && spec.Follow == nil {
		stopReadAhead = e.ReadAhead.Follow(spec.Root, cmd.ExtraFiles[0])
	}
	cmd.Dir = dir
	cmd.Env = environment()
	if fonts != "" {
		cmd.Env = append(cmd.Env, fonts)
	}
	if spec.Encode != nil && spec.Encode.Hardware == hardwareNVIDIA {
		cmd.Env = append(cmd.Env, seedCUDACache(dir)...)
	}
	if spec.Encode != nil && (vulkanCardTones(*spec.Encode) || vulkanVAAPITones(*spec.Encode)) {
		seedMesaCache(dir)
	}
	cmd.WaitDelay = stopGrace
	setProcessOptions(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		stopReadAhead()
		return nil, err
	}
	r := &run{cancel: cancel, done: make(chan struct{}), start: start}
	if resizesInRun(spec) {
		r.reinit = filepath.Join(dir, reinitFile)
		if spec.KeepUp.Graph {
			r.encode = spec.Encode
		}
	}
	graceful := cmd.Cancel
	cmd.Cancel = func() error {
		if r.replaced.Load() {
			return mediaexec.Kill(cmd)
		}
		return graceful()
	}
	cmd.Stderr = &r.stderr
	cpus, release := claimCPUs(spec)
	if err := mediaexec.StartOn(cmd, cpus); err != nil {
		release()
		cancel()
		stopReadAhead()
		return nil, fmt.Errorf("%w: %v", transcoding.ErrStart, err)
	}
	r.cmd, r.release = cmd, release
	if rs != nil {
		rs.started()
	}
	go func() {
		r.readProgress(stdout)
		err := cmd.Wait()
		stopReadAhead()
		release()
		if rs != nil {
			rs.ended()
		}
		r.finish(err)
	}()
	return r, nil
}

type run struct {
	start   time.Duration
	cancel  context.CancelFunc
	done    chan struct{}
	stopped atomic.Bool
	cmd     *exec.Cmd
	paused  atomic.Bool
	// replaced: another run takes over, nobody will read this output.
	replaced atomic.Bool
	pos      atomic.Int64
	speed    atomic.Uint64 // float64 bits
	stderr   tail
	err      error
	// release: this run no longer counts as under way (claimCPUs).
	release func()
	// reinit: the file its size changes go to; "" when it was not started
	// for them (resizesInRun). resized: the run's own time of the last one.
	reinit string
	// encode: the run's picture, when a change gives FFmpeg its filters
	// again at the new size (KeepUp.Graph); nil: only the size.
	encode   *transcoding.VideoEncode
	resizeMu sync.Mutex
	resized  time.Duration
}

var _ transcoding.Resizer = (*run)(nil)

// Resize lowers the run's picture from the first segment boundary past what
// it has written plus resizeMargin, and past any change already asked
// (transcoding.Resizer). It returns that boundary's media time.
func (r *run) Resize(width, height int, bitrate int64) (time.Duration, error) {
	if r.reinit == "" {
		return 0, errors.New("ffmpeg: this run was not started to be resized")
	}
	if width <= 0 || height <= 0 || bitrate <= 0 {
		return 0, fmt.Errorf("ffmpeg: invalid size %dx%d at %d b/s", width, height, bitrate)
	}
	r.resizeMu.Lock()
	defer r.resizeMu.Unlock()
	at := segmentBoundary(r.Position() + resizeMargin)
	if r.resized > 0 {
		at = max(at, segmentBoundary(r.resized+segmentLength))
	}
	line := reinitLine(at, width, height, bitrate)
	if r.encode != nil {
		e := *r.encode
		e.Width, e.Height, e.Bitrate = width, height, bitrate
		line = graphLine(processorGraph(e)) + line // one write: both or none
	}
	if err := appendLine(r.reinit, line); err != nil {
		return 0, err
	}
	r.resized = at
	return r.start + at, nil
}

// appendLine adds one whole line in one write: FFmpeg leaves a line without
// its end for its next look. Readable by the engine, as the tone table.
func appendLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func (r *run) Done() <-chan struct{} { return r.done }

func (r *run) Err() error {
	<-r.done
	return r.err
}

func (r *run) Stop() {
	r.stopped.Store(true)
	if r.release != nil {
		r.release() // the run that replaces it is alone
	}
	r.Resume() // a stopped process would not hear the signal
	r.cancel()
}

// Pause holds the process: it keeps its memory and its place, and uses nothing.
func (r *run) Pause() {
	if r.paused.CompareAndSwap(false, true) {
		holdProcess(r.cmd)
	}
}

// Resume lets it go on.
func (r *run) Resume() {
	if r.paused.CompareAndSwap(true, false) {
		releaseProcess(r.cmd)
	}
}

// Abandon stops at once: a seek waits for nothing that will not be read.
func (r *run) Abandon() {
	r.replaced.Store(true)
	r.Stop()
}

func (r *run) Position() time.Duration { return time.Duration(r.pos.Load()) }

func (r *run) Offset() time.Duration { return r.start }

func (r *run) Speed() float64 { return math.Float64frombits(r.speed.Load()) }

// readProgress follows "-progress pipe:1": key=value lines.
func (r *run) readProgress(rd io.Reader) {
	sc := bufio.NewScanner(rd)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		switch {
		case !ok:
		case k == "out_time_us":
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
				r.pos.Store(n * int64(time.Microsecond))
			}
		case k == "speed":
			if f, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), "x"), 64); err == nil {
				r.speed.Store(math.Float64bits(f))
			}
		}
	}
}

func (r *run) finish(err error) {
	defer close(r.done)
	defer r.cancel()
	if err == nil || r.stopped.Load() {
		return
	}
	r.err = failure(err, r.cmd, &r.stderr, false)
}

// tail keeps the end of stderr, so a full pipe never blocks ffmpeg.
type tail struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	const keep = 8 << 10
	if t.b.Len()+len(p) > keep {
		rest := append([]byte(nil), t.b.Bytes()...)
		if len(rest) > keep/2 {
			rest = rest[len(rest)-keep/2:]
		}
		t.b.Reset()
		t.b.Write(rest)
	}
	if len(p) > keep/2 {
		t.b.Write(p[len(p)-keep/2:])
	} else {
		t.b.Write(p)
	}
	return len(p), nil
}

// last returns the end of stderr: its last 20 lines, at most 2 KiB.
// all is everything kept.
func (t *tail) all() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.b.String()
}

func (t *tail) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := strings.TrimSpace(t.b.String())
	if len(s) > 2<<10 {
		s = s[len(s)-2<<10:]
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 20 {
		lines = lines[len(lines)-20:]
	}
	return strings.ToValidUTF8(strings.Join(lines, "\n"), "")
}

func (t *tail) first() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := strings.TrimSpace(t.b.String())
	if i := strings.IndexByte(s, '\n'); i > 0 {
		s = s[:i]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

// withoutReadRate is for FFmpeg before 6.1, which has no initial burst: read
// at 1.5× real time from the start, the first picture would wait. It reads as
// fast as it can, held only by the pauses of the Manager.
func withoutReadRate(before []string) []string {
	out := make([]string, 0, len(before))
	for i := 0; i < len(before); i++ {
		if before[i] == "-readrate" || before[i] == "-readrate_initial_burst" {
			i++
			continue
		}
		out = append(out, before[i])
	}
	return out
}
