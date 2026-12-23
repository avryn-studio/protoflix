package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/transcoding"
)

// The Nvidia chain: NVDEC decodes, a shader scales, NVENC encodes, with hardly
// any processor. Only HDR tones stay on the processor: this FFmpeg has no shader
// for them that does not need a GPU API a server rarely has. They come after the
// scaling, and from a table for HDR10: see tonetable.go.
//
// Measured on a GTX 1080, through a Windows driver in Docker: docs/testing/benchmarks.
// Nothing is promised about other cards: every part is used here, at startup.
const (
	hardwareNVIDIA    = "nvidia"
	encoderNVIDIA     = "h264_nvenc"
	encoderNVIDIAHEVC = "hevc_nvenc"
	// Measured on a GTX 1080: six 4K decodes and 1080p encodes hold 1.1× real time
	// with the p5 preset, and p7 costs about 30 % of the speed. Four leave a margin:
	// the count when the card's memory is not known (nvidiaEncodesFor).
	nvidiaMaxEncodes = 4
)

// nvidiaEncodesFor: how many conversions a card of this memory holds. A 4K
// HDR10 conversion takes 539 to 630 MB of it with one decoder thread (RTX
// 3050, Forrest and Interstellar); counted 650, with 400 MB spare for the
// server's own: on its 4 GB, five, where a sixth ran out of memory in the
// server (engine/ffmpeg/README.md, 2026-11-29). Six at most: the GTX 1080 held
// six 4K at 1.1× only. Two at least.
//
// lean (Hardware.LeanCard): 424 to 448 MB, counted 460; on the 4 GB, eight
// (engine/ffmpeg/README.md, 2026-12-05). Eight at most from Pascal on
// (pascal: compute capability 6.0 or more): the RTX 3050 held eight at 1.9×
// real time, the GTX 1080 eight at 1.21× or more on four real 4K films, its
// one NVDEC full (README, « Windows : la GTX 1080 face à la RTX 3050 »,
// 2026-12-06). Eight is also as many NVENC sessions as a GeForce driver
// opens: a ninth fails. Six before Pascal, not measured.
func nvidiaEncodesFor(memMiB int, lean, pascal bool) int {
	if memMiB <= 0 {
		return nvidiaMaxEncodes
	}
	per, most := nvidiaEncodeMiB(lean), 6
	if lean && pascal {
		most = 8
	}
	return min(max((memMiB-400)/per, 2), most)
}

// nvidiaEncodeMiB: what one conversion counts of a card, in MiB.
func nvidiaEncodeMiB(lean bool) int {
	if lean {
		return 460
	}
	return 650
}

// A hybrid conversion (decoded on the processor, encoded by the card) holds
// 157 MB of the card: NVENC and its frames, 1080p (RTX 3050, 2026-11-29).
// Counted about twice that, beside the encodes nvidiaEncodesFor counts at
// 650 MB with 400 spare: on a 4 GB RTX 3050, one beside its five, where a
// second failed, "Cannot allocate memory" (engine/ffmpeg/README.md,
// 2026-11-30). nvidiaHybridFree: the free memory the driver must report for
// one more (nvidiaHybridRoom), the same 300 and 100 spare.
const (
	nvidiaHybridMiB  = 300
	nvidiaHybridFree = nvidiaHybridMiB + 100
)

// nvidiaHybridFor: how many hybrid conversions a card of this memory holds
// beside its encodes (Hardware.HybridMax). One when its memory is not known,
// or leaves less: the free memory, asked before each (nvidiaHybridRoom), then
// sends it to the processor.
func nvidiaHybridFor(memMiB, encodes int, lean bool) int {
	if memMiB <= 0 {
		return 1
	}
	return max((memMiB-400-encodes*nvidiaEncodeMiB(lean))/nvidiaHybridMiB, 1)
}

// nvidiaSessions: the NVENC sessions a GeForce driver opens at once; the
// next fails, "OpenEncodeSessionEx failed: incompatible client key"
// (GTX 1080, driver 582.78, 2026-12-06: the ninth of nine conversions). A
// hybrid conversion is one too: beside the card's own, only what is left.
const nvidiaSessions = 8

// nvidiaHybridMax: the hybrid conversions beside encodes of the card's own,
// by its memory (nvidiaHybridFor) and the sessions left; 0: none.
func nvidiaHybridMax(memMiB, encodes int, lean bool) int {
	return max(min(nvidiaHybridFor(memMiB, encodes, lean), nvidiaSessions-encodes), 0)
}

// nvidiaHybridRoom: the card reports room for one more hybrid conversion
// (Hardware.HybridRoom). Not known (no nvidia-smi, no answer in time): yes,
// nvidiaHybridFor still bounds them.
func nvidiaHybridRoom(ctx context.Context) bool {
	return nvidiaHasRoom(nvidiaQuery(ctx, "memory.free"))
}

// nvidiaHasRoom: this much free memory, in MiB (0: unknown), takes one more
// hybrid conversion.
func nvidiaHasRoom(freeMiB int) bool {
	return freeMiB <= 0 || freeMiB >= nvidiaHybridFree
}

// nvidiaComputeCap: the first card's compute capability, from nvidia-smi;
// 0 if unknown.
func nvidiaComputeCap(ctx context.Context) float64 {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=compute_cap", "--format=csv,noheader").Output()
	if err != nil {
		return 0
	}
	first, _, _ := strings.Cut(string(out), "\n")
	cc, err := strconv.ParseFloat(strings.TrimSpace(first), 64)
	if err != nil {
		return 0
	}
	return cc
}

// nvidiaDecodePlacesFor (Hardware.DecodePlaces): on Pascal holding all the
// NVENC sessions a GeForce opens, six of them decoded on the card and two on
// the processor when hybrid conversions are on. With eight 4K HEVC 10-bit
// films on a GTX 1080 and a Ryzen 7 5700G: 13.6 times real time in all, the
// slowest at 1.29 (six threads decoding each hybrid, decodeThreads; eight,
// 13.9 and 1.35); eight decoded on the card, 10.9 and 1.21; five and three,
// the processor slowed the slowest to 1.04 (engine/ffmpeg/README.md,
// 2026-12-06). Other cards: 0.
func nvidiaDecodePlacesFor(cc float64, encodes int) int {
	if nvidiaPlaybacksFor(cc) > 0 && encodes >= nvidiaSessions {
		return encodes - 2
	}
	return 0
}

// nvidiaPlaybacksFor (Hardware.MaxPlaybacks): on Pascal (compute capability
// 6.x), eleven. Its one NVDEC decodes 4K HEVC 10-bit at about 11 times real
// time in all, at 1683 MHz and no throttling (GTX 1080): eleven viewers on
// eight places waited 3 s in all over 20 minutes, twelve up to 382 s each
// (engine/ffmpeg/README.md, 2026-12-06). Later cards: no bound of their own
// (the RTX 3050 served twelve, never waiting).
func nvidiaPlaybacksFor(cc float64) int {
	if cc >= 6.0 && cc < 7.0 {
		return 11
	}
	return 0
}

// nvidiaMemory: the first card's memory, in MiB, from nvidia-smi (with the
// driver, and in containers by the NVIDIA Container Toolkit); 0 if unknown.
func nvidiaMemory(ctx context.Context) int {
	return nvidiaQuery(ctx, "memory.total")
}

// nvidiaQuery reads one of the first card's figures from nvidia-smi, in MiB
// for memory; 0 if unknown.
func nvidiaQuery(ctx context.Context, what string) int {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu="+what, "--format=csv,noheader,nounits").Output()
	if err != nil {
		return 0
	}
	first, _, _ := strings.Cut(string(out), "\n")
	n, err := strconv.Atoi(strings.TrimSpace(first))
	if err != nil {
		return 0
	}
	return n
}

// nvidiaHardware tries each part on a few frames.
func (e Engine) nvidiaHardware(ctx context.Context) transcoding.Hardware {
	var legacy bool // Hardware.NVENC11
	encodeIn := func(dir string, args ...string) error {
		return e.selfTestIn(ctx, dir, append(args, nvidiaCodec(transcoding.VideoEncode{Width: 320, Height: 240, Bitrate: 5e5, NVENC11: legacy})...), "-f", "null", "-")
	}
	encode := func(args ...string) error { return encodeIn("", args...) }
	first := []string{"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=24", "-frames:v", "5", "-vf", "format=nv12"}
	if encode(first...) != nil {
		// A driver older than 570 refuses the 13.0 API: the encoders built on
		// the 11.1 one, where this FFmpeg has them (patch 0100).
		legacy = true
		if encode(first...) != nil {
			return transcoding.Hardware{}
		}
	}
	h264Name, hevcName := nvencNames(legacy)
	mem := nvidiaMemory(ctx)
	// 0097's option says the whole series is there (Hardware.LeanCard).
	lean := e.selfTestRun(ctx, []string{"-init_hw_device", "cuda=cu", "-filter_hw_device", "cu", "-f", "lavfi", "-i", "testsrc2=size=128x72:rate=24", "-frames:v", "1",
		"-vf", "format=nv12,hwupload,scale_cuda=64:36:interp_algo=lanczos:fused=1"}, "-f", "null", "-") == nil
	cc := nvidiaComputeCap(ctx)
	encodes := nvidiaEncodesFor(mem, lean, cc >= 6.0)
	hw := transcoding.Hardware{Name: hardwareNVIDIA, Encoder: h264Name, NVENC11: legacy, DecodesBeforeSoftToneMap: true, MaxEncodes: encodes, LeanCard: lean,
		MaxPlaybacks: nvidiaPlaybacksFor(cc), HybridMax: nvidiaHybridMax(mem, encodes, lean), HybridRoom: nvidiaHybridRoom}
	hw.DecodePlaces = nvidiaDecodePlacesFor(cc, encodes)
	hw.HybridDecode = hw.HybridMax > 0 || hw.DecodePlaces > 0
	// One picture queued between the threads (Hardware.FrameQueue1), where
	// this FFmpeg has the option: one 4K copy less from NVDEC, 24 MB.
	hw.FrameQueue1 = e.selfTestRun(ctx, []string{"-frame_queue_size", "1", "-f", "lavfi", "-i", "testsrc2=size=64x64:rate=24", "-frames:v", "1"}, "-f", "null", "-") == nil
	dir, err := os.MkdirTemp("", "protoflix-hw")
	if err != nil {
		return hw
	}
	defer os.RemoveAll(dir)
	// The card's filters, compiled once for all these tries.
	e.fillCUDACache(ctx)
	e.testEnv = seedCUDACache(dir)
	// The decoder and the scaler, on streams the encoder itself just made.
	works := func(name string, codecArgs ...string) bool {
		sample := name + ".mkv" // relative: see selfTestIn
		args := append([]string{"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24", "-frames:v", "24"}, codecArgs...)
		if e.selfTestIn(ctx, dir, args, "-y", sample) != nil {
			return false
		}
		return encodeIn(dir, "-hwaccel", "cuda", "-hwaccel_output_format", "cuda", "-i", sample, "-frames:v", "5", "-vf", "scale_cuda=320:240:format=nv12") == nil
	}
	h264 := works("h264", "-pix_fmt", "yuv420p", "-c:v", h264Name)
	hevc := works("hevc", "-pix_fmt", "yuv420p", "-c:v", hevcName)
	hevc10 := hevc && works("hevc10", "-pix_fmt", "p010le", "-c:v", hevcName, "-profile:v", "main10")
	// AV1 (Ampere and after), VP9 (Pascal and after) and MPEG-2, which NVDEC
	// decodes but NVENC seldom encodes: the samples VA-API's test reads,
	// made elsewhere. Asked for the card, FFmpeg takes its own decoder over
	// libdav1d. RTX 3050, 2026-12-05: all four through scale_cuda.
	sample := func(name string, b []byte) bool {
		return writeSample(dir, name, b) == nil &&
			encodeIn(dir, "-hwaccel", "cuda", "-hwaccel_output_format", "cuda", "-i", name, "-frames:v", "5", "-vf", "scale_cuda=320:240:format=nv12") == nil
	}
	var av1, mpeg2, vp9, vp9p2 bool
	together( // each FFmpeg opens the driver: side by side, as VA-API's
		func() { av1 = sample("av1.mkv", av1Sample) },
		func() { mpeg2 = sample("mpeg2.mkv", mpeg2Sample) },
		func() { vp9 = sample("vp9.mkv", vp9Sample); vp9p2 = vp9 && sample("vp9p2.mkv", vp9p2Sample) },
	)
	// HEVC out: the card made it and read it back just above (step C).
	hw.EncodesHEVC = hevc
	if hevc {
		hw.EncoderHEVC = hevcName
		// The exact encoder arguments of playback, B-frames asked for.
		b := transcoding.VideoEncode{Width: 320, Height: 240, Bitrate: 5e5, HEVC: true, HEVCBFrames: true, NVENC11: legacy}
		hw.HEVCBFrames = e.selfTestIn(ctx, dir, append([]string{"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=24", "-frames:v", "12", "-pix_fmt", "yuv420p"}, nvidiaCodec(b)...), "-f", "null", "-") == nil
	}
	// Tones on the card: a 10-bit stream the card made, through the exact
	// chain of playback, scene peaks measured.
	if hevc10 {
		tones := transcoding.VideoEncode{Width: 320, Height: 180, Bitrate: 5e5, Hardware: hardwareNVIDIA, HWDecode: true,
			ToneMap: true, SoftToneMap: true, ToneFilter: true, ToneDynamic: true, TonePeakNits: 1000, CardTones: true, NVENC11: legacy}
		hw.ToneFilterCUDA = e.selfTestIn(ctx, dir, append(append(nvidiaDecoderArgs(tones), "-i", "hevc10.mkv", "-frames:v", "5",
			"-vf", "setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc,"+strings.Join(nvidiaFilters(tones), ",")),
			nvidiaCodec(tones)...), "-f", "null", "-") == nil
		hw.CardToneDoVi = hw.ToneFilterCUDA && e.filterSays(ctx, "tonemap_protoflix_cuda", cardDoViWords)
		// The same in 10 bits, encoded as HEVC Main 10 (VideoEncode.SDR10).
		tones.HEVC, tones.SDR10, tones.CardTonesP010 = true, true, true
		hw.ToneFilterP010 = hw.ToneFilterCUDA && hevc && e.selfTestIn(ctx, dir, append(append(nvidiaDecoderArgs(tones), "-i", "hevc10.mkv", "-frames:v", "5",
			"-vf", "setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc,"+strings.Join(nvidiaFilters(tones), ",")),
			nvidiaCodec(tones)...), "-f", "null", "-") == nil
	}
	// HDR10 kept (step B): an x265 stream with a mastering display through the
	// exact chain of playback, and what comes out must still state its colours,
	// mastering display and light levels.
	if hevc10 && e.selfTestIn(ctx, dir, []string{"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24", "-frames:v", "12", "-vf", "format=yuv420p10le",
		"-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc:" +
			"master-display=G(13250,34500)B(7500,3000)R(34000,16000)WP(15635,16450)L(10000000,1):max-cll=1000,400"}, "-y", "hdr10.mkv") == nil {
		keep := transcoding.VideoEncode{Width: 320, Height: 180, Bitrate: 5e5, Hardware: hardwareNVIDIA, HWDecode: true, HEVC: true, KeepHDR: true, NVENC11: legacy}
		hw.KeepsHDR10 = e.selfTestIn(ctx, dir, append(append(nvidiaDecoderArgs(keep), "-i", "hdr10.mkv", "-frames:v", "5",
			"-vf", strings.Join(nvidiaFilters(keep), ",")), nvidiaCodec(keep)...), "-y", "kept.mp4") == nil &&
			e.selfTestShows(ctx, dir, "kept.mp4", hdr10Signs...)
	}
	// Bitmap subtitles drawn on the card (cardburn.go): the exact graph of
	// playback, a translucent box over a stream the card made.
	hw.OverlayCard = h264 && e.overlayCardWorks(ctx, dir, transcoding.VideoEncode{Hardware: hardwareNVIDIA, NVENC11: legacy})
	if h264 || hevc || av1 || mpeg2 || vp9 {
		// The card decodes: playback scales on it, with scale_cuda (cudacache.go).
		hw.Decodes = func(s transcoding.Source) bool {
			if s.Interlaced {
				return false
			}
			profile := strings.ToLower(s.Profile)
			switch s.Codec {
			case "h264":
				return h264 && s.BitDepth <= 8 && (s.PixFmt == "" || s.PixFmt == "yuv420p")
			case "hevc":
				return (hevc && profile == "main" && (s.PixFmt == "" || s.PixFmt == "yuv420p")) ||
					(hevc10 && profile == "main 10" && (s.PixFmt == "" || s.PixFmt == "yuv420p10le"))
			case "av1":
				return av1 && profile == "main" && (s.PixFmt == "" || s.PixFmt == "yuv420p" || s.PixFmt == "yuv420p10le")
			case "mpeg2video":
				return mpeg2 && (profile == "main" || profile == "simple") && (s.PixFmt == "" || s.PixFmt == "yuv420p")
			case "vp9":
				return (vp9 && profile == "profile 0" && (s.PixFmt == "" || s.PixFmt == "yuv420p")) ||
					(vp9p2 && profile == "profile 2" && (s.PixFmt == "" || s.PixFmt == "yuv420p10le"))
			}
			return false
		}
	}
	return hw
}

// nvidiaGPUFrames: the picture stays on the card from the decoder to the encoder.
// Drawing subtitles needs it in memory, unless the card draws them
// (cardBurn), and so do the tones, unless the card maps them itself
// (nvidiaCardTones).
func nvidiaGPUFrames(e transcoding.VideoEncode) bool {
	return e.Hardware == hardwareNVIDIA && e.HWDecode && (!e.SoftToneMap || nvidiaCardTones(e)) && burnOnCard(e) && !e.Deinterlace
}

// nvidiaCardTones: ProtoFlix's tone filter on the card (tonemap_protoflix_cuda),
// for HDR10 and HLG, and Dolby Vision profile 5 where this build reshapes it
// there (Hardware.CardToneDoVi); else that one stays the processor's.
func nvidiaCardTones(e transcoding.VideoEncode) bool {
	return e.Hardware == hardwareNVIDIA && e.HWDecode && e.SoftToneMap && e.ToneFilter && (!e.ToneDoVi || e.CardTonesDoVi) && e.CardTones
}

// nvidiaUploadedTones: a HDR picture the card does not decode (HEVC on Kepler
// or a GTX 750, 10-bit H.264 on a RTX 3050) but whose tones it maps: decoded and
// scaled on the processor, then sent at the output's size. The tones are most
// of the processor's filters, above all without AVX2: on an old i5 (Sandy
// Bridge, 2 cores) 4K HEVC to 1080p leaves it over a third less to do. Sending
// the 4K picture itself, as hybridCard does, was slower than the processor on a
// RTX 3050 beside two fast cores (engine/ffmpeg/README.md,
// « Vieilles machines », 2026-12-12). Dolby Vision profile 5 is not tried so.
func nvidiaUploadedTones(e transcoding.VideoEncode) bool {
	return e.Hardware == hardwareNVIDIA && !e.HWDecode && !e.Hybrid && e.SoftToneMap && e.ToneFilter && e.CardTones &&
		!e.ToneDoVi && !e.HEVC && e.BurnSubtitle == nil && !e.Deinterlace
}

// nvidiaUploadedFilters: that chain, the picture ending on the card.
func nvidiaUploadedFilters(e transcoding.VideoEncode) []string {
	return []string{softScale(e, true), "format=p010le", "hwupload", nvidiaToneFilter(e)}
}

// nvidiaToneFilter: the processor's filter and its options, on the card.
func nvidiaToneFilter(e transcoding.VideoEncode) string {
	return strings.Replace(toneFilter(e), "tonemap_protoflix", "tonemap_protoflix_cuda", 1)
}

// nvidiaSDR10: those tones in 10 bits, encoded as HEVC Main 10 SDR, for a
// client that plays it (VideoEncode.SDR10). Not with a subtitle drawn: the
// card's overlay works on 8 bits.
func nvidiaSDR10(e transcoding.VideoEncode) bool {
	return nvidiaCardTones(e) && sdr10(e)
}

// sdr10: the client takes HEVC Main 10 SDR, and the card's tone filter gives
// it in 10 bits; whether this chain maps the tones is the caller's.
func sdr10(e transcoding.VideoEncode) bool {
	return e.SDR10 && e.CardTonesP010 && e.HEVC && !e.KeepHDR && e.BurnSubtitle == nil
}

// withP010 asks a tone filter for its SDR in 10 bits.
func withP010(tones string) string {
	if strings.Contains(tones, "=") {
		return tones + ":p010=1"
	}
	return tones + "=p010=1"
}

// nvidiaGPUScaled: HDR tones wait in memory, but the picture is scaled on the card
// before it goes there, a quarter of the pixels to copy and to work on.
func nvidiaGPUScaled(e transcoding.VideoEncode) bool {
	return e.Hardware == hardwareNVIDIA && e.HWDecode && e.SoftToneMap && !nvidiaCardTones(e) && e.BurnSubtitle == nil && !e.Deinterlace
}

// nvidiaScale: the card's scaler, with Lanczos. Its default, bicubic, was
// soft: against a careful reduction on the processor, after NVENC at the
// server's caps, Lanczos scored 2.4 to 5.0 VMAF points higher on average and
// on the worst frames, at 1080p, 720p and 480p, SDR and HDR10; four
// conversions at once lose 6 % of their speed (engine/ffmpeg/README.md, the
// cards' scalers).
func nvidiaScale(e transcoding.VideoEncode, format string) string {
	return "scale_cuda=" + strconv.Itoa(e.Width) + ":" + strconv.Itoa(e.Height) + ":format=" + format + ":interp_algo=lanczos"
}

func nvidiaScaleAndDownload(e transcoding.VideoEncode) string {
	return nvidiaScale(e, "p010le") + ",hwdownload,format=p010le"
}

func nvidiaDecoderArgs(e transcoding.VideoEncode) []string {
	if g, ok := hybridCard(e); ok {
		return hybridDecoderArgs(g)
	}
	if nvidiaUploadedTones(e) {
		// The processor's decoder and scaler, with their usual threads.
		return append([]string{"-init_hw_device", "cuda=cu", "-filter_hw_device", "cu",
			"-threads", strconv.Itoa(decodeThreads()), "-filter_threads", "2"}, decoderThreadType(&e)...)
	}
	if !e.HWDecode {
		return nil
	}
	a := []string{"-hwaccel", "cuda"}
	if cardBurn(e) {
		// The subtitle is sent to the card the decoder uses.
		a = []string{"-init_hw_device", "cuda=cu", "-filter_hw_device", "cu", "-hwaccel", "cuda", "-hwaccel_device", "cu"}
	}
	if nvidiaGPUFrames(e) || nvidiaGPUScaled(e) {
		a = append(a, "-hwaccel_output_format", "cuda")
	}
	return a
}

func nvidiaFilters(e transcoding.VideoEncode) []string {
	if nvidiaCardTones(e) {
		// Scaled in 10 bits, then mapped there: the processor's filter, its
		// options and its picture, on the card.
		tones := nvidiaToneFilter(e)
		if nvidiaSDR10(e) {
			tones = withP010(tones)
		}
		return []string{nvidiaScale(e, "p010le"), tones}
	}
	if e.KeepHDR {
		// Scaled in 10 bits, nothing else touched: the frames keep their colour
		// tags and their mastering display, which the encoder writes again.
		return []string{nvidiaScale(e, "p010le")}
	}
	return []string{nvidiaScale(e, "nv12")}
}

// Wake opens the Nvidia card and lets it go: a laptop's card asleep (runtime
// power management, D3cold) takes 1.8 s to come back, and stays awake 10 to
// 20 s after. Woken when a title's page opens, a playback started 3 s later
// shows its first picture in 0.9 s instead of 2.4 s (engine/ffmpeg/README.md,
// the hybrid laptop). Other hardware does not sleep this way: nothing.
func (e Engine) Wake(ctx context.Context, hardware string) {
	if hardware != hardwareNVIDIA {
		return
	}
	// A reserve wakes it too, and then waits for the seek or the start, its
	// card open (reserve.go).
	if e.ReserveDir != "" && reservesFor(e.Path).wake(ctx, e.Path, e.ReserveDir) {
		return
	}
	_ = e.selfTestRun(ctx, []string{"-init_hw_device", "cuda=cu", "-f", "lavfi", "-i", "color=s=16x16", "-frames:v", "1"}, "-f", "null", "-")
}

var _ transcoding.Waker = Engine{}

// nvencNames: the encoders of the 13.0 API, or those built on the 11.1 one
// for an older driver (Hardware.NVENC11).
func nvencNames(legacy bool) (h264, hevc string) {
	if legacy {
		return encoderNVIDIA + "11", encoderNVIDIAHEVC + "11"
	}
	return encoderNVIDIA, encoderNVIDIAHEVC
}

func nvidiaCodec(e transcoding.VideoEncode) []string {
	rate := strconv.FormatInt(e.Bitrate, 10)
	h264Name, hevcName := nvencNames(e.NVENC11)
	// p4 without spatial AQ (engine/ffmpeg/README.md, the encoder's settings; RTX
	// 3050, VMAF on nine scenes at 4 and 12 Mb/s): as good as p7, 25 to 40 % faster.
	// Spatial AQ cost 0.2 to 0.6 points on every scene; p1 (Jellyfin's) lost up to
	// 6 points on the worst frames at 4 Mb/s.
	// forced-idr: a forced frame that is not an IDR does not start a segment, and
	// they would last the encoder's own 250 frames.
	codec := []string{"-c:v", h264Name, "-profile:v", "high"}
	switch {
	case e.KeepHDR:
		// The hvc1 tag: Safari plays HEVC in fMP4 only with it.
		codec = []string{"-c:v", hevcName, "-profile:v", "main10", "-tag:v", "hvc1"}
	case nvidiaSDR10(e):
		codec = []string{"-c:v", hevcName, "-profile:v", "main10", "-tag:v", "hvc1"}
	case e.HEVC:
		codec = []string{"-c:v", hevcName, "-profile:v", "main", "-tag:v", "hvc1"}
	}
	// p3 for H.264 from 12 Mb/s (the card's 1080p): VMAF level with p4 on 8
	// scenes, worst 5 % of frames within 0.35 or better, and the RTX's chain
	// 12 % faster (30 s of 4K HDR10: 1.77 s against 2.01). Below, at 4 Mb/s,
	// p3 lost 0.8 to 2.5 on the worst frames of four scenes: p4 stays
	// (engine/ffmpeg/README.md, 2026-11-29).
	// p1 with three B-frames for HEVC in SDR, 8 and 10 bits, on a card that
	// takes them: in Main 10 at 3, 5 and 8 Mb/s on three films, level with p4
	// (mean VMAF within 0.1, 0.4 below on the hardest film; worst 5 % of frames
	// within 0.1 or better), the chain 8 to 13 % faster. By itself p1 has no
	// B-frames, and loses up to 2.4 points on the worst frames. Without them
	// (Pascal, the GTX 1650's TU117), and for HDR kept (0.7 below at 3 Mb/s): p4
	// (engine/ffmpeg/README.md, « NVENC HEVC : les images B », 2026-12-12).
	preset, frames := "p4", []string(nil)
	switch {
	case e.HEVC && !e.KeepHDR && e.HEVCBFrames:
		preset, frames = "p1", []string{"-bf", "3"}
	case !e.HEVC && !e.KeepHDR && e.Bitrate >= 12_000_000:
		preset = "p3"
	}
	// -delay 0: NVENC holds no frames ahead of its output. By default it
	// keeps as many as its surfaces less one, 36 MB of the card's memory per
	// conversion on the RTX 3050; the same stream to the bit, the same speed
	// alone and seven at once (engine/ffmpeg/README.md, 2026-12-05).
	codec = append(append(codec, "-forced-idr", "1", "-preset", preset), frames...)
	return append(codec, "-tune", "hq", "-rc", "vbr",
		"-b:v", rate, "-maxrate", rate, "-bufsize", strconv.FormatInt(e.Bitrate*2, 10),
		"-delay", "0", "-force_key_frames", keyFrames)
}
