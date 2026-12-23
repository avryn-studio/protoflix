package ffmpeg

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/transcoding"
)

// The hardware chain of the Pixel 6 (gs101, Pixel Server): the MFC block
// decodes HEVC and H.264 and encodes H.264 and HEVC Main, the G2D blitter scales and maps
// HDR10 tones, with no GPU and hardly any CPU. It needs Pixel Server's ffmpeg,
// which adds the scale_g2d filter. Measured on real films: 4K HDR10 and Dolby
// Vision to 1080p at nearly 5× real time, against 0.31× for libx264 in 4K.
const (
	hardwareGS101    = "gs101"
	encoderGS101     = "h264_v4l2m2m"
	encoderGS101HEVC = "hevc_v4l2m2m"
	// The MFC's HEVC against its H.264, same bits, 8 scenes scored by VMAF
	// (engine/ffmpeg/README.md, step C on the Pixel): ahead everywhere at 6
	// Mb/s and less, by up to 5.5 points on the worst frames; at 8 and 12 it
	// falls behind on grain (Heart, up to 1.9 points on the worst frames).
	gs101HEVCMaxBitrate = 6e6
	// 4K H.264 from the MFC runs under real time (Pixel Server's notes).
	gs101MaxHeight = 1080
	// Four 4K films at once, three minutes each, none interrupted over six
	// runs; the block decodes 104 to 121 4K pictures a second, and a fifth at
	// 24 would need them all (engine/ffmpeg/README.md, 2026-12-13). As many
	// playbacks in all: one stopped ahead needs its share again later.
	gs101MaxEncodes   = 4
	gs101MaxPlaybacks = 4
	// Past a quarter per axis, scale_g2d falls back to software, frame by frame.
	gs101MaxReduction = 4
	// Largest picture the MFC decodes.
	gs101MaxWidth, gs101MaxHeightDecode = 4096, 2304
)

// Hardware finds what this machine really runs: listing an encoder proves
// nothing (drivers, permissions), so each part is used on a few frames. A part
// that fails leaves the software chain in place. It is the first of Chains.
func (e Engine) Hardware(ctx context.Context) transcoding.Hardware {
	chains := e.Chains(ctx)
	if len(chains) == 0 {
		return transcoding.Hardware{}
	}
	return chains[0].Hardware
}

// Chains finds every chain that works here (ADR 0061), the one a server with
// a single chain uses first: gs101 alone, else Nvidia, then every VA-API
// render node. Without any, the processor alone, timed.
func (e Engine) Chains(ctx context.Context) []transcoding.Chain {
	if e.Path == "" {
		return nil
	}
	// The processor's filters are tried while the hardware is: they do not
	// depend on it, and the hardware's tries can take most of the budget.
	var chains []transcoding.Chain
	var f softFlags
	together(
		func() { chains = e.hardwareChains(ctx) },
		func() { f = e.softFlags(ctx) },
	)
	for i := range chains {
		f.apply(&chains[i].Hardware)
	}
	if len(chains) == 0 {
		var hw transcoding.Hardware
		f.apply(&hw)
		e.timeProcessor(ctx, &hw, f.filterDynamic)
		chains = append(chains, transcoding.Chain{Hardware: hw, Kind: transcoding.ChainProcessor, Label: transcoding.ChainProcessor})
	}
	return chains
}

// Processor times the processor as a chain of its own, beside the cards
// (transcoding.ProcessorTimer): what a machine without a card would use.
func (e Engine) Processor(ctx context.Context) transcoding.Hardware {
	if e.Path == "" {
		return transcoding.Hardware{}
	}
	f := e.softFlags(ctx)
	var hw transcoding.Hardware
	f.apply(&hw)
	e.timeProcessor(ctx, &hw, f.filterDynamic)
	return hw
}

var _ transcoding.ChainDetector = Engine{}
var _ transcoding.ProcessorTimer = Engine{}

// hardwareChains tries the cards: the Pixel's chip is the whole machine;
// elsewhere Nvidia and the VA-API nodes are tried together, each on its own
// device.
func (e Engine) hardwareChains(ctx context.Context) []transcoding.Chain {
	if hw := e.gs101Hardware(ctx); hw.Name != "" {
		return []transcoding.Chain{{Hardware: hw, Kind: hardwareGS101, Label: "Google Tensor (gs101)", Integrated: true, SystemMemory: true}}
	}
	var nv transcoding.Chain
	var va []transcoding.Chain
	together(
		func() {
			if hw := e.nvidiaHardware(ctx); hw.Name != "" {
				nv = e.nvidiaChain(ctx, hw)
			}
		},
		func() {
			// Our VA drivers first (ADR 0054); where they find no card
			// (a kernel too old for them), the system's alone.
			bundled := bundledDrivers(e.Path)
			useDrivers(bundled)
			va = e.vaapiChains(ctx)
			if len(va) == 0 && bundled != "" {
				useDrivers("")
				va = e.vaapiChains(ctx)
			}
			for i := range va {
				va[i].Hardware.VADrivers = "system"
				if driversEnv() != nil {
					va[i].Hardware.VADrivers = "protoflix"
				}
			}
		},
	)
	var out []transcoding.Chain
	if nv.Hardware.Name != "" {
		out = append(out, nv)
	}
	return append(out, va...)
}

// softFlags: the processor's filters, as tried at startup.
type softFlags struct {
	soft, table, filter, filterHLG, filterDynamic, filterDoVi bool
	resize, styled, graph                                     bool
}

func (f softFlags) apply(hw *transcoding.Hardware) {
	hw.SoftToneMap, hw.ToneTable, hw.ToneFilter, hw.ToneFilterHLG, hw.ToneFilterDynamic, hw.ToneFilterDoVi = f.soft, f.table, f.filter, f.filterHLG, f.filterDynamic, f.filterDoVi
	hw.ResizeInRun, hw.StyledSubtitles = f.resize, f.styled
	hw.ResizeGraph = f.resize && f.graph
}

func (e Engine) softFlags(ctx context.Context) softFlags {
	var f softFlags
	together(
		func() { f.resize = e.resizeWorks(ctx) },
		func() { f.graph = e.helpSays(ctx, "full", resizeGraphWords) },
		func() { f.styled = e.styledWorks(ctx) },
		func() {
			// The filters used for playback, on a picture marked HDR10: the
			// chain stays for HLG even beside ProtoFlix's tone filter.
			f.soft = e.selfTestRun(ctx, []string{"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24", "-frames:v", "3",
				"-vf", "format=yuv420p10le,setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc," + toneMapChain}, "-f", "null", "-") == nil
		},
		func() {
			// ProtoFlix's own FFmpeg (engine/ffmpeg): its tone filter, tried as
			// used. The table it replaces is only tried without it: loading the
			// table took FFmpeg 8.1 over 20 s at a server's startup.
			f.filter = e.selfTestRun(ctx, []string{"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24", "-frames:v", "3",
				"-vf", "format=yuv420p10le,setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc," + toneFilter(transcoding.VideoEncode{TonePeakNits: 1000})}, "-f", "null", "-") == nil
			f.table = !f.filter && e.toneTableWorks(ctx)
			f.filterDynamic = f.filter && e.selfTestRun(ctx, []string{"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24", "-frames:v", "3",
				"-vf", "format=yuv420p10le,setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc," + toneFilter(transcoding.VideoEncode{TonePeakNits: 1000, ToneDynamic: true})}, "-f", "null", "-") == nil
			// No test picture carries an RPU: the filter says it reshapes one.
			f.filterDoVi = f.filter && e.filterSays(ctx, "tonemap_protoflix", "Dolby Vision profile 5")
			f.filterHLG = f.filter && e.selfTestRun(ctx, []string{"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24", "-frames:v", "3",
				"-vf", "format=yuv420p10le,setparams=color_trc=arib-std-b67:color_primaries=bt2020:colorspace=bt2020nc," + toneFilter(transcoding.VideoEncode{ToneHLG: true})}, "-f", "null", "-") == nil
		},
	)
	f.table = f.table && f.soft
	return f
}

// resizeWorks tries a size change within a run, as "never pause" asks it
// (transcoding.Hardware.ResizeInRun): 2 s of a test picture, x264, HLS fMP4,
// the change asked at 1 s before the start. Both halves must be there:
// FFmpeg takes the option (patch 0090) and its playlist names a second init
// segment (0091). An FFmpeg without them, ProtoFlix 1.0.0's included, keeps
// the server's restart.
func (e Engine) resizeWorks(ctx context.Context) bool {
	dir, err := os.MkdirTemp("", "protoflix-resize")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	if appendLine(filepath.Join(dir, reinitFile), reinitLine(time.Second, 32, 32, 2e5)) != nil {
		return false
	}
	// Relative names (selfTestIn); a keyframe each half second.
	if e.selfTestIn(ctx, dir, []string{"-f", "lavfi", "-i", "testsrc2=size=64x64:rate=24", "-frames:v", "48",
		"-protoflix_reinit_file", reinitFile, "-sws_flags", "lanczos",
		"-vf", "format=yuv420p", "-c:v", "libx264", "-preset", "ultrafast", "-g", "12", "-x264-params", "log-level=error",
		"-f", "hls", "-hls_time", "1", "-hls_playlist_type", "event", "-hls_list_size", "0",
		"-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", transcoding.InitName, "-hls_segment_filename", "seg%05d.m4s",
		"-hls_segment_options", segmentOptions(nil, true)}, transcoding.PlaylistName) != nil {
		return false
	}
	return resizedPlaylist(dir)
}

// resizedPlaylist: the playlist in dir names the second init segment, after
// a discontinuity, and that segment is there.
func resizedPlaylist(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, transcoding.PlaylistName))
	if err != nil {
		return false
	}
	s := string(b)
	i := strings.Index(s, `#EXT-X-MAP:URI="`+transcoding.InitPart(1)+`"`)
	if i < 0 || !strings.Contains(s[:i], "#EXT-X-DISCONTINUITY") {
		return false
	}
	_, err = os.Stat(filepath.Join(dir, transcoding.InitPart(1)))
	return err == nil
}

// timeProcessor times x264, the decoders and the filters on this machine.
func (e Engine) timeProcessor(ctx context.Context, hw *transcoding.Hardware, filterDynamic bool) {
	var fps1080 float64
	hw.MaxHeight, fps1080 = e.softwareMaxHeight(ctx)
	hw.SoftwareEncode = fps1080 * 1920 * 1080 * encodeFilmFactor
	if fps1080 > 0 {
		for i := range hw.SoftwareEncodeFaster {
			hw.SoftwareEncodeFaster[i] = e.encodeRate(ctx, i+1) * 1920 * 1080 * encodeFilmFactor
		}
	}
	hw.SoftwareDecode = e.softwareDecode(ctx)
	hw.SoftwareScale, hw.SoftwareTone = e.softwareFilters(ctx, filterDynamic)
}

// softwareMaxHeight times the software encoder on this machine, so that a
// server does not take on a size it cannot hold: a picture that falls behind
// real time cannot be watched, however good it is. It gives the 1080p images
// a second too (0: not timed).
func (e Engine) softwareMaxHeight(ctx context.Context) (int, float64) {
	fps := e.encodeRate(ctx, 0)
	if fps == 0 {
		if ctx.Err() != nil {
			return 720, 0 // so slow that the timing itself ran out
		}
		return 0, 0
	}
	return heightForSpeed(fps), fps
}

// encodeRate times x264 as the server runs it, in 1080p images a second
// (0: failed), with one of its faster settings (VideoEncode.Faster).
func (e Engine) encodeRate(ctx context.Context, faster int) float64 {
	const frames = 120
	// A few images looped: drawing them must not be what is timed.
	args := append([]string{"-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=24", "-frames:v", strconv.Itoa(frames), "-vf", "loop=loop=-1:size=8:start=0"},
		codecArgs(transcoding.VideoEncode{Width: 1920, Height: 1080, Bitrate: 8e6, Faster: faster})...)
	start := time.Now()
	if e.selfTestRun(ctx, args, "-f", "null", "-") != nil {
		return 0
	}
	return frames / time.Since(start).Seconds()
}

// A test picture is easier than a film, for the encoder as for the decoder:
// these bring the timings to films, measured on a 2-core i5 without AVX
// (engine/ffmpeg/README.md, the small old server). There, the samples decode
// at 684 (H.264) and 243 (HEVC 10-bit) million pixels a second, the films at
// 426 (Tulsa) and 147 to 249 (Heart, Forrest, Interstellar): 0.6, the
// heaviest. x264 holds 720p of a film at 33, the timing says 57. The
// forecast only has to tell a conversion that keeps up from one far behind.
const (
	encodeFilmFactor = 0.5
	decodeFilmFactor = 0.6
)

// softwareDecode times FFmpeg's decoders on a sample of each codec it made
// itself, in pixels a second as for a film. A codec it cannot make is left
// out: nothing is forecast for it. HEVC is timed in 10 bits ("hevc") and in
// 8 ("hevc8"): Heart, 8-bit, decodes 1.5 times faster than the 10-bit films
// on the Pixel 6. About 4 s on the small old server.
func (e Engine) softwareDecode(ctx context.Context) map[string]float64 {
	dir, err := os.MkdirTemp("", "protoflix-dec")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	// Looped, so that starting FFmpeg is not what is timed.
	const w, h, frames, loops = 1280, 720, 48, 8
	rates := map[string]float64{}
	for _, c := range []struct{ codec, encoder, pixFmt string }{{"h264", "libx264", "yuv420p"}, {"hevc", "libx265", "yuv420p10le"}, {"hevc8", "libx265", "yuv420p"}} {
		sample := c.codec + ".mkv" // relative: see selfTestIn
		if e.selfTestIn(ctx, dir, []string{"-f", "lavfi", "-i", "testsrc2=size=" + strconv.Itoa(w) + "x" + strconv.Itoa(h) + ":rate=24",
			"-frames:v", strconv.Itoa(frames), "-pix_fmt", c.pixFmt, "-c:v", c.encoder,
			"-preset", "ultrafast", "-crf", "20"}, "-y", sample) != nil {
			continue
		}
		start := time.Now()
		if e.selfTestIn(ctx, dir, []string{"-stream_loop", strconv.Itoa(loops - 1), "-i", sample}, "-f", "null", "-") != nil {
			continue
		}
		rates[c.codec] = float64(w*h*frames*loops) / time.Since(start).Seconds() * decodeFilmFactor
	}
	if len(rates) == 0 {
		return nil
	}
	return rates
}

// softwareFilters times what a conversion on the processor does between
// decoder and encoder, in images like a film's: zscale bringing 4K down to
// 720p (in source pixels a second), then ProtoFlix's tone filter with its
// scene peaks on 10-bit 720p (in output pixels a second; only when dynamic:
// what playback uses). Each chain runs on few then on more images looped:
// only the difference is kept, so that starting FFmpeg and drawing the images
// are not what is timed. A smaller 10-bit picture made zscale look 3.5 times
// slower than in films on the Pixel 6: 8-bit 4K is what a film scaled on the
// processor mostly is (engine/ffmpeg/README.md, the small old server).
func (e Engine) softwareFilters(ctx context.Context, tone bool) (scale, toneRate float64) {
	const ow, oh, few, more = 1280, 720, 8, 56
	// Seconds for the images between few and more; 0: failed. The best of
	// two tries: whatever else the machine runs only ever slows a try.
	run := func(source, chain string) float64 {
		took := [2]float64{math.Inf(1), math.Inf(1)}
		for range 2 {
			for i, frames := range []int{few, more} {
				start := time.Now()
				if e.selfTestRun(ctx, []string{"-f", "lavfi", "-i", source, "-frames:v", strconv.Itoa(frames),
					"-vf", chain}, "-f", "null", "-") != nil {
					return 0
				}
				took[i] = min(took[i], time.Since(start).Seconds())
			}
		}
		return max(took[1]-took[0], 0)
	}
	// A flat picture: zscale costs the same whatever it shows, and drawing
	// 4K test images would be most of the time.
	if s := run("color=c=gray:size=3840x2160:rate=24", "format=yuv420p,loop=loop=-1:size=8:start=0,"+
		softScale(transcoding.VideoEncode{Width: ow, Height: oh}, true)); s > 0 {
		scale = float64(3840*2160*(more-few)) / s
	}
	if !tone {
		return scale, 0
	}
	if s := run("testsrc2=size="+strconv.Itoa(ow)+"x"+strconv.Itoa(oh)+":rate=24", "format=yuv420p10le,loop=loop=-1:size=8:start=0,"+
		"setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc,"+
		toneFilter(transcoding.VideoEncode{TonePeakNits: 1000, ToneDynamic: true})); s > 0 {
		toneRate = float64(ow*oh*(more-few)) / s
	}
	return scale, toneRate
}

// softwareMargin leaves room for what the timing does not do: decoding a real
// film, a harder picture, the audio, whatever else the machine runs.
const softwareMargin = 2.5

// heightForSpeed is the largest usual height encoded at 24 images a second,
// from the speed measured in 1080p.
func heightForSpeed(fps1080 float64) int {
	budget := fps1080 * 1920 * 1080 / softwareMargin
	for _, s := range []struct{ w, h int }{{3840, 2160}, {2560, 1440}, {1920, 1080}} {
		if float64(s.w*s.h*24) <= budget {
			return s.h
		}
	}
	return 720
}

func (e Engine) gs101Hardware(ctx context.Context) transcoding.Hardware {
	for _, dev := range []string{"/dev/g2d", "/dev/video6"} {
		if _, err := os.Stat(dev); err != nil {
			return transcoding.Hardware{}
		}
	}
	gs101 := func(filters string) error {
		return e.selfTestRun(ctx, append([]string{"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=24", "-frames:v", "5", "-vf", filters},
			gs101Codec(5e5, false)...), "-f", "null", "-")
	}
	if err := gs101("format=nv12,scale_g2d=w=160:h=120:format=nv12"); err != nil {
		return transcoding.Hardware{}
	}
	hw := transcoding.Hardware{Name: hardwareGS101, Encoder: encoderGS101, MaxHeight: gs101MaxHeight, MaxEncodes: gs101MaxEncodes, MaxPlaybacks: gs101MaxPlaybacks, SharedTurns: true, MaxReduction: gs101MaxReduction}
	// The decoder, on a stream its own encoder just made.
	dir, err := os.MkdirTemp("", "protoflix-hw")
	if err != nil {
		return hw
	}
	defer os.RemoveAll(dir)
	const sample = "sample.mkv"
	if e.selfTestIn(ctx, dir, []string{"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24", "-frames:v", "24", "-vf", "format=nv12",
		"-c:v", "hevc_v4l2m2m", "-num_capture_buffers", "16", "-b:v", "1000000"}, "-y", sample) != nil {
		return hw
	}
	if e.selfTestIn(ctx, dir, []string{"-c:v", "hevc_v4l2m2m", "-i", sample, "-frames:v", "5"}, "-f", "null", "-") != nil {
		return hw
	}
	hw.Decodes = gs101Decodes
	// Pictures left to the G2D without cache maintenance, where this FFmpeg
	// knows the option (Hardware.MFCDeviceOnly).
	hw.MFCDeviceOnly = e.selfTestIn(ctx, dir, []string{"-c:v", "hevc_v4l2m2m", "-capture_cpu", "0", "-i", sample, "-frames:v", "5"}, "-f", "null", "-") == nil
	// AV1 on the BigOcean block, through Pixel Server's p6-av1d daemon
	// (av1_bigocean, patch 0013), when it answers: without its fallback to
	// libdav1d, the sample fails where the daemon is absent. The same pictures
	// as libdav1d, to the bit (Forrest 4K HDR10, 720 pictures, Pixel 6 Pro,
	// engine/ffmpeg/README.md, 2026-12-11). Pixel Server's Jellyfin wrapper
	// already takes it.
	if writeSample(dir, "av1.mkv", av1Sample) == nil &&
		e.selfTestIn(ctx, dir, []string{"-c:v", decoderGS101AV1, "-bigocean_repli", "0", "-i", "av1.mkv", "-frames:v", "5"}, "-f", "null", "-") == nil {
		hw.Decodes = func(s transcoding.Source) bool { return gs101Decodes(s) || gs101DecodesAV1(s) }
	}
	// It encoded that sample, and decodes it.
	hw.EncodesHEVC, hw.EncoderHEVC, hw.HEVCMaxBitrate = true, encoderGS101HEVC, gs101HEVCMaxBitrate
	// HDR10 tones on the G2D, the exact filter used for playback.
	if gs101("format=p010le,setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc,scale_g2d=w=160:h=120:format=nv12:tonemap=bt2390") == nil {
		hw.ToneMap = true
	}
	// Its output left to the MFC encoder alone, where this FFmpeg knows the
	// option (Hardware.G2DDeviceOnly).
	hw.G2DDeviceOnly = gs101("format=nv12,scale_g2d=w=160:h=120:format=nv12:output_cpu=0") == nil
	return hw
}

func (e Engine) selfTestRun(ctx context.Context, args []string, output ...string) error {
	return e.selfTestIn(ctx, "", args, output...)
}

// writeSample writes one of the program's own samples for a self-test. Readable
// by all: the media service runs FFmpeg under another account, and a sample kept
// to the server's made every decoder tried on it fail there (the AV1 block of
// the Pixel 6, 1.3.0 and 1.3.1). Chmod, as the umask may be strict.
func writeSample(dir, name string, b []byte) error {
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o644)
}

// selfTestIn runs a self-test in a folder of its own, by relative names: the
// engine may run under another account, that reaches no other folder of ours.
func (e Engine) selfTestIn(ctx context.Context, dir string, args []string, output ...string) error {
	all := append([]string{"-nostdin", "-hide_banner", "-loglevel", "error"}, args...)
	cmd := exec.CommandContext(ctx, e.Path, append(all, output...)...)
	cmd.Env = append(environment(), e.testEnv...)
	cmd.Dir = dir
	setProcessOptions(cmd) // tried as it will really run
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", transcoding.ErrFailed, firstLine(out))
	}
	return nil
}

// selfTestShows reads the first picture of a file a self-test made, through
// FFmpeg's showinfo, and says whether its report holds every one of the signs.
func (e Engine) selfTestShows(ctx context.Context, dir, file string, signs ...string) bool {
	cmd := exec.CommandContext(ctx, e.Path, "-nostdin", "-hide_banner", "-loglevel", "info",
		"-i", file, "-frames:v", "1", "-vf", "showinfo", "-f", "null", "-")
	cmd.Env = append(environment(), e.testEnv...)
	cmd.Dir = dir
	setProcessOptions(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false
	}
	for _, s := range signs {
		if !strings.Contains(string(out), s) {
			return false
		}
	}
	return true
}

// resizeGraphWords: what FFmpeg's help says of -protoflix_reinit_file when a
// change takes the whole filter chain with it (engine/ffmpeg patch 0103).
const resizeGraphWords = `a line "@graph <filters>" before one gives it new filters`

// helpSays reads FFmpeg's help on topic ("full": every option) and says
// whether it holds the words.
func (e Engine) helpSays(ctx context.Context, topic, words string) bool {
	cmd := exec.CommandContext(ctx, e.Path, "-hide_banner", "-h", topic)
	cmd.Env = append(environment(), e.testEnv...)
	setProcessOptions(cmd)
	out, err := cmd.Output()
	return err == nil && strings.Contains(string(out), words)
}

// filterSays reads FFmpeg's help for a filter and says whether it holds the
// words: for a capability no test picture can show.
func (e Engine) filterSays(ctx context.Context, filter, words string) bool {
	cmd := exec.CommandContext(ctx, e.Path, "-hide_banner", "-h", "filter="+filter)
	cmd.Env = append(environment(), e.testEnv...)
	setProcessOptions(cmd)
	out, err := cmd.CombinedOutput()
	return err == nil && strings.Contains(string(out), words)
}

// hdr10Signs: what showinfo writes for a picture that is fully HDR10.
var hdr10Signs = []string{"color_trc:smpte2084", "color_primaries:bt2020", "Mastering display", "MaxCLL"}

// gs101Decodes: what the MFC decodes, as Pixel Server's own wrapper has it.
func gs101Decodes(s transcoding.Source) bool {
	if s.Interlaced || s.Width > gs101MaxWidth || s.Height > gs101MaxHeightDecode {
		return false
	}
	profile := strings.ToLower(s.Profile)
	switch s.Codec {
	case "hevc":
		return (profile == "main" && (s.PixFmt == "" || s.PixFmt == "yuv420p")) || (profile == "main 10" && (s.PixFmt == "" || s.PixFmt == "yuv420p10le"))
	case "h264":
		return s.BitDepth <= 8 && (s.PixFmt == "" || s.PixFmt == "yuv420p")
	}
	return false
}

// gs101DecodesAV1: what the BigOcean block decodes, as Pixel Server's own
// wrapper has it: AV1 Main, 4:2:0, 8 or 10 bits.
func gs101DecodesAV1(s transcoding.Source) bool {
	if s.Codec != "av1" || s.Interlaced || s.Width > gs101MaxWidth || s.Height > gs101MaxHeightDecode {
		return false
	}
	return strings.EqualFold(s.Profile, "main") && (s.PixFmt == "" || s.PixFmt == "yuv420p" || s.PixFmt == "yuv420p10le")
}

// gs101DecodeBuffers: fewer capture buffers than FFmpeg's 20 for HEVC above
// 1080p. Each holds a whole decoded picture, mapped into FFmpeg: 25 MB in 4K
// P010, 12 MB in 8 bits. HEVC's levels cap the references of a 4K picture at
// 6 (MaxDpbSize); 10 leave 4 to spare, one more than the 3 our 4K films kept
// at 8. At 10, 30 s of 4K to 1080p on the Pixel 6 took 238 MB less in HDR10
// (Interstellar, 662 to 424 MB) and 88 MB less in 8-bit SDR (Heart), at the
// same speed, every picture identical (engine/ffmpeg/README.md, 2026-11-30). With 4 the decoder blocked. Not H.264: a 1080p film with 5
// references blocked at 8 and needed between 9 and 12; nor smaller pictures,
// which may keep up to 16 references.
func gs101DecodeBuffers(codec string, e transcoding.VideoEncode) []string {
	if codec == "hevc" && (e.SourceWidth > 1920 || e.SourceHeight > 1088) {
		return []string{"-num_capture_buffers", "10"}
	}
	return nil
}

func gs101Decoder(codec string) string {
	switch codec {
	case "hevc":
		return "hevc_v4l2m2m"
	case "h264":
		return "h264_v4l2m2m"
	case "av1":
		return decoderGS101AV1
	}
	return ""
}

// decoderGS101AV1: the BigOcean block of the Pixel 6, through p6-av1d. Should
// the daemon refuse a session (busy) or go away, the decoder goes on with
// libdav1d by itself, without a gap.
const decoderGS101AV1 = "av1_bigocean"

// gs101DecoderOptions: the BigOcean and MFC pictures go to the G2D as they
// are when scale_g2d is the first filter: no cache maintenance for the
// processor, which never reads them (Pixel Server's wrapper does the same for
// BigOcean). Burnt subtitles are drawn after scale_g2d, on its own pictures.
func gs101DecoderOptions(codec string, e transcoding.VideoEncode) []string {
	if e.SoftToneMap || e.Deinterlace {
		return nil
	}
	switch {
	case codec == "av1":
		return []string{"-bigocean_cpu", "0"}
	case (codec == "hevc" || codec == "h264") && e.MFCDeviceOnly:
		return []string{"-capture_cpu", "0"}
	}
	return nil
}

func gs101Filters(e transcoding.VideoEncode) []string {
	filters := []string{}
	if e.Deinterlace {
		filters = append(filters, deinterlace)
	}
	scale := "scale_g2d=w=" + strconv.Itoa(e.Width) + ":h=" + strconv.Itoa(e.Height) + ":format=nv12"
	if e.ToneMap {
		scale += ":tonemap=bt2390"
	}
	// Only the encoder reads the output, unless subtitles are drawn on it.
	if e.G2DDeviceOnly && e.BurnSubtitle == nil {
		scale += ":output_cpu=0"
	}
	return append(filters, scale)
}

// gs101Codec: the MFC needs more capture buffers than ffmpeg's default, or it
// loses frames.
func gs101Codec(bitrate int64, hevc bool) []string {
	rate := strconv.FormatInt(bitrate, 10)
	if hevc {
		// The hvc1 tag: Safari plays HEVC in fMP4 only with it.
		return []string{"-c:v", encoderGS101HEVC, "-tag:v", "hvc1", "-num_capture_buffers", "16", "-b:v", rate, "-maxrate", rate,
			"-bufsize", strconv.FormatInt(bitrate*2, 10), "-force_key_frames", keyFrames}
	}
	return []string{"-c:v", encoderGS101, "-num_capture_buffers", "16", "-b:v", rate, "-maxrate", rate, "-bufsize", strconv.FormatInt(bitrate*2, 10),
		"-force_key_frames", keyFrames}
}
