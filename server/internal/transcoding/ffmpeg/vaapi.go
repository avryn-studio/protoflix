package ffmpeg

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"protoflix/server/internal/transcoding"
)

// The VAAPI chain, for the graphics built into Intel and AMD processors, the
// usual home server's: the media block decodes, scales and encodes, with hardly
// any processor. Intel's also maps HDR10 tones (tonemap_vaapi), for a film
// that states its mastering display: 4.5 times faster than the processor's
// table on four cores. Elsewhere, ProtoFlix's filter maps them on the card
// through Vulkan when it can (vulkan.go), or on the processor, after the
// scaling: see tonetable.go.
//
// Measured on an Intel UHD 750 (Xeon E-2386G): docs/testing/benchmarks. AMD
// is untested on real hardware: every part is used here, at startup, and one
// that fails leaves the processor's chain in place.
const (
	hardwareVAAPI = "vaapi"
	encoderVAAPI  = "h264_vaapi"
	// Measured on a UHD 750: six 4K HEVC 10 bits to 1080p conversions hold
	// 1.13× real time each, four 1.7×. Four leave a margin.
	vaapiMaxEncodes = 4
	// With the low-power encoder (Hardware.LowPower), on an Intel N100: 4K
	// HDR10 to 1080p with our tones on the card, five at 1.34× each, six at
	// 1.11×; 1080p to 720p, ten at 1.42× (2026-11-28). Five leave a margin.
	vaapiMaxEncodesLowPower = 5
)

// The chain's name carries the render node it was found on: the arguments are
// built from it alone.
func vaapiName(device string) string { return hardwareVAAPI + ":" + device }

// vaapiDriver names the kernel driver of a render node (amdgpu, i915, xe),
// "" when unknown.
func vaapiDriver(device string) string {
	d, err := filepath.EvalSymlinks(filepath.Join("/sys/class/drm", filepath.Base(device), "device", "driver"))
	if err != nil {
		return ""
	}
	return filepath.Base(d)
}

// amdHEVCMaxBitrate: an AMD card's HEVC against its H.264, same bits, 9 scenes
// scored by VMAF on a Ryzen 5 5600H's iGPU (VCN 2.0, engine/ffmpeg/README.md,
// the hybrid laptop): behind at 12 Mb/s on 8 of them, by up to 1.3 points on
// the worst frames; ahead at 4 Mb/s, by up to 4.5 points on average. Above
// this, H.264 (HDR10 kept still goes in HEVC, the only way to keep it).
const amdHEVCMaxBitrate = 6e6

func vaapiDevice(name string) (string, bool) {
	return strings.CutPrefix(name, hardwareVAAPI+":")
}

// renderNodes lists the machine's graphics, by their render node: the one a
// process may use without being the display's master.
var renderNodes = func() []string {
	nodes, _ := filepath.Glob("/dev/dri/renderD*")
	return nodes
}

// vaapiHardware tries each render node, then each part on the first one that
// encodes, on a few frames.
func (e Engine) vaapiHardware(ctx context.Context) transcoding.Hardware {
	for _, dev := range renderNodes() {
		if hw := e.vaapiOn(ctx, dev); hw.Name != "" {
			return hw
		}
	}
	return transcoding.Hardware{}
}

func (e Engine) vaapiOn(ctx context.Context, dev string) transcoding.Hardware {
	useVulkanDriver(dev)
	name := vaapiName(dev)
	test := transcoding.VideoEncode{Width: 320, Height: 240, Bitrate: 5e5, Hardware: name}
	encodeIn := func(dir string, args ...string) error {
		return e.selfTestIn(ctx, dir, append(append(vaapiDeviceArgs(dev), args...), vaapiCodec(test)...), "-f", "null", "-")
	}
	// The low-power encoder first (Hardware.LowPower), then the full one.
	pattern := []string{"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=24", "-frames:v", "5", "-vf", "format=nv12,hwupload"}
	test.LowPower = true
	if encodeIn("", pattern...) != nil {
		test.LowPower = false
		if encodeIn("", pattern...) != nil {
			return transcoding.Hardware{}
		}
	}
	// HybridDecode: once it holds MaxEncodes, conversions decoded on the
	// processor can still use its encoder (hybrid.go), if the administrator
	// turned it on.
	hw := transcoding.Hardware{Name: name, Encoder: encoderVAAPI, MaxEncodes: vaapiMaxEncodes, LowPower: test.LowPower, HybridDecode: true}
	if test.LowPower {
		hw.MaxEncodes = vaapiMaxEncodesLowPower
		if isAlderLakeN(dev) {
			// Its one video engine is the limit: viewers by what each film
			// costs it, eight at most (n100.go).
			hw.MaxEncodes, hw.EncodeCost = n100MaxEncodes, n100Cost
		}
	}
	// QSV's encoder (Hardware.EncoderQSV), where this FFmpeg has libvpl and
	// Intel's runtime is found: the same pattern, handed to QSV.
	{
		q := test
		q.QSV, q.HWDecode, q.Width, q.Height = true, true, 320, 240
		args := append(vaapiDeviceArgs(dev),
			"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=24", "-frames:v", "5",
			"-vf", strings.Join(append([]string{"format=nv12", "hwupload"}, qsvFilters...), ","))
		hw.EncoderQSV = e.selfTestIn(ctx, "", append(args, qsvCodec(q)...), "-f", "null", "-") == nil
	}
	// One picture queued between the threads (Hardware.FrameQueue1), where
	// this FFmpeg has the option.
	hw.FrameQueue1 = e.selfTestRun(ctx, []string{"-frame_queue_size", "1", "-f", "lavfi", "-i", "testsrc2=size=64x64:rate=24", "-frames:v", "1"}, "-f", "null", "-") == nil
	if test.LowPower {
		h := test
		h.HEVC, h.LowPowerHEVC = true, true
		hw.LowPowerHEVC = e.selfTestIn(ctx, "", append(append(vaapiDeviceArgs(dev), pattern...), vaapiCodec(h)...), "-f", "null", "-") == nil
		test.LowPowerHEVC = hw.LowPowerHEVC
	}
	dir, err := os.MkdirTemp("", "protoflix-hw")
	if err != nil {
		return hw
	}
	defer os.RemoveAll(dir)
	// The decoder and the scaler, on streams the encoder itself just made.
	made := func(sample, format string, codecArgs ...string) bool {
		args := append(vaapiDeviceArgs(dev), "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24", "-frames:v", "24", "-vf", "format="+format+",hwupload")
		return e.selfTestIn(ctx, dir, append(args, codecArgs...), "-y", sample) == nil
	}
	decodes := func(sample, filters string) bool {
		return encodeIn(dir, "-hwaccel", "vaapi", "-hwaccel_device", vaapiDeviceName, "-hwaccel_output_format", "vaapi",
			"-i", sample, "-frames:v", "5", "-vf", filters) == nil
	}
	const toGPU = "scale_vaapi=w=320:h=240:format=nv12"
	hdr := test
	hdr.ToneMap, hdr.HWDecode = true, true
	tones := strings.Join(vaapiFilters(hdr), ",")
	// The card's tones must give a picture, not only succeed: on an Intel N100
	// (iHD 26.1, kernel 7.0, 2026-11-28), tonemap_vaapi runs and every picture
	// comes out black, so HDR10 played black. The pattern is bright: the mean
	// of its luma, brought to memory, is far above black's 16.
	lit := func(sample string) bool {
		out := sample + ".yuv"
		if e.selfTestIn(ctx, dir, append(vaapiDeviceArgs(dev), "-hwaccel", "vaapi", "-hwaccel_device", vaapiDeviceName,
			"-hwaccel_output_format", "vaapi", "-i", sample, "-frames:v", "3", "-vf", tones+",hwdownload,format=nv12"),
			"-f", "rawvideo", "-y", out) != nil {
			return false
		}
		return meanLuma(filepath.Join(dir, out), test.Width*test.Height) > litLuma
	}
	// Each FFmpeg opens the card's driver, which takes a while: the tries
	// that do not depend on one another run together, in two rounds, or the
	// whole detection overran its 30 s at a server's startup (seen on the
	// UHD 750 at low priority).
	var h264, hevc, hevc10, hdrMade, bareMade, av1, mpeg2, vp9, vp9p2, hevc12Made, hevc422Made bool
	sample := func(name string, b []byte) bool {
		return os.WriteFile(filepath.Join(dir, name), b, 0o600) == nil && decodes(name, toGPU)
	}
	// HEVC Main 12 and Main 4:2:2 10, which the card decodes but does not
	// encode: x265 makes them, as HDR10, so that the tones are tried on them
	// too (rextPasses). Without libx265 in this FFmpeg, none.
	rext := func(name, format string) bool {
		return e.selfTestIn(ctx, dir, []string{"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24", "-frames:v", "12", "-vf", "format=" + format,
			"-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc:" +
				"master-display=G(13250,34500)B(7500,3000)R(34000,16000)WP(15635,16450)L(10000000,1):max-cll=1000,400"}, "-y", name) == nil
	}
	together(
		func() { hevc12Made = rext("hevc12.mkv", "yuv420p12le") },
		func() { hevc422Made = rext("hevc422.mkv", "yuv422p10le") },
		// MPEG-2 (DVD, TNT) and VP9, which the cards decode (an Intel N100 does,
		// 2026-11-28): samples made elsewhere.
		func() { mpeg2 = sample("mpeg2.mkv", mpeg2Sample) },
		func() { vp9 = sample("vp9.mkv", vp9Sample); vp9p2 = vp9 && sample("vp9p2.mkv", vp9p2Sample) },
		// AV1, which these cards decode but do not encode: a stream made
		// elsewhere (av1Sample), 10 bits (2026-11-28: Ubuntu 26.04's Intel
		// driver offered none on an N100, ours does, ADR 0054).
		func() {
			av1 = os.WriteFile(filepath.Join(dir, "av1.mkv"), av1Sample, 0o600) == nil && decodes("av1.mkv", toGPU)
		},
		func() { h264 = made("h264.mkv", "nv12", "-c:v", encoderVAAPI) && decodes("h264.mkv", toGPU) },
		func() { hevc = made("hevc.mkv", "nv12", "-c:v", "hevc_vaapi") && decodes("hevc.mkv", toGPU) },
		func() {
			hevc10 = made("hevc10.mkv", "p010", "-c:v", "hevc_vaapi", "-profile:v", "main10") && decodes("hevc10.mkv", toGPU)
		},
		// An HDR10 stream with its mastering display, which the card's encoder
		// does not write: x265 makes it.
		func() {
			hdrMade = e.selfTestIn(ctx, dir, []string{"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24", "-frames:v", "12", "-vf", "format=yuv420p10le",
				"-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc:" +
					"master-display=G(13250,34500)B(7500,3000)R(34000,16000)WP(15635,16450)L(10000000,1):max-cll=1000,400"}, "-y", "hdr10.mkv") == nil
		},
		// The card's own stream, tagged PQ, states no mastering display.
		func() {
			bareMade = made("bare.mkv", "p010", "-bsf:v", "hevc_metadata=transfer_characteristics=16:colour_primaries=9:matrix_coefficients=9",
				"-c:v", "hevc_vaapi", "-profile:v", "main10")
		},
	)
	hevc10 = hevc10 && hevc
	// The pictures must come out at their size: 360 lines are not a multiple
	// of 16. Else HEVC only at heights that are (Hardware.HEVCHeight16).
	hw.HEVCHeight16 = hevc && !e.selfTestShows(ctx, dir, "hevc.mkv", "s:640x360")
	hw.EncodesHEVC = hevc
	if hevc {
		hw.EncoderHEVC = "hevc_vaapi"
		if vaapiDriver(dev) == "amdgpu" {
			hw.HEVCMaxBitrate = amdHEVCMaxBitrate
		}
	}
	var bareMapped bool
	keep := test
	keep.KeepHDR, keep.HWDecode = true, true
	together(
		// HDR10 kept: the x265 stream through the exact chain of playback, and
		// what comes out must still state its colours, mastering display and
		// light levels, or a television would show it as SDR or guess.
		func() {
			hw.KeepsHDR10 = hevc10 && hdrMade && e.selfTestIn(ctx, dir, append(append(vaapiDeviceArgs(dev),
				"-hwaccel", "vaapi", "-hwaccel_device", vaapiDeviceName, "-hwaccel_output_format", "vaapi",
				"-i", "hdr10.mkv", "-frames:v", "5", "-vf", strings.Join(vaapiFilters(keep), ",")), vaapiCodec(keep)...), "-y", "kept.mp4") == nil &&
				e.selfTestShows(ctx, dir, "kept.mp4", hdr10Signs...)
		},
		// HDR tones: scaled on the card in 10 bits, brought to memory.
		func() {
			hw.DecodesBeforeSoftToneMap = hevc10 && decodes("hevc10.mkv", vaapiScaleAndDownload(test)+",format=nv12,hwupload")
		},
		// Or mapped on the card (Intel).
		func() { hw.ToneMap = hevc10 && hdrMade && lit("hdr10.mkv") },
		// FFmpeg's tonemap_vaapi refuses a film that does not state its
		// mastering display; ProtoFlix's own FFmpeg maps it as 1000 nits
		// (engine/ffmpeg, patch 0002).
		func() { bareMapped = hevc10 && bareMade && lit("bare.mkv") },
		// Or with ProtoFlix's filter, through Vulkan (vulkan.go).
		func() { hw.ToneFilterVulkan = hevc10 && e.vulkanTones(ctx, dir, dev, "hevc10.mkv", hw.EncodesHEVC) },
	)
	hw.ToneMapNeedsMastering = hw.ToneMap && !bareMapped
	// Where Vulkan cannot carry the whole conversion (Intel: its encoder
	// offers constant quality only), its filter between VAAPI's decoder and
	// encoder (Hardware.ToneFilterVulkanVAAPI).
	if hevc10 && !hw.ToneFilterVulkan {
		enc := transcoding.VideoEncode{LowPower: hw.LowPower, LowPowerHEVC: hw.LowPowerHEVC, CardTonesVAAPIDirect: true}
		hw.ToneFilterVulkanVAAPIDirect = e.vulkanVAAPITonesTry(ctx, dir, dev, "hevc10.mkv", hw.EncodesHEVC, enc)
		enc.CardTonesVAAPIDirect = false
		hw.ToneFilterVulkanVAAPI = hw.ToneFilterVulkanVAAPIDirect || e.vulkanVAAPITonesTry(ctx, dir, dev, "hevc10.mkv", hw.EncodesHEVC, enc)
	}
	// Those tones in 10 bits, encoded as HEVC Main 10 SDR (VideoEncode.SDR10).
	if hw.EncodesHEVC && (hw.ToneFilterVulkan || hw.ToneFilterVulkanVAAPI) {
		hw.ToneFilterP010 = e.vulkanSDR10(ctx, dir, dev, "hevc10.mkv", hw)
	}
	// Our curve over Intel's where it costs no speed: without the copy, as
	// fast as tonemap_vaapi, and far closer to libplacebo (on Forrest 45.6
	// to 47.1 dB against 27.9 to 28.7, N100, 2026-11-28).
	if hw.ToneFilterVulkanVAAPIDirect {
		hw.ToneMap, hw.ToneMapNeedsMastering = false, false
	}
	hw.CardToneDoVi = (hw.ToneFilterVulkan || hw.ToneFilterVulkanVAAPI) && e.filterSays(ctx, "tonemap_protoflix_vulkan", cardDoViWords)
	// Deinterlacing on the card, on a stream the card made: auto=1 treats only
	// the frames marked interlaced, as the processor's bwdif (deint=interlaced).
	hw.DeinterlaceCard = h264 && decodes("h264.mkv", vaapiDeinterlace+","+toGPU)
	// Bitmap subtitles drawn on the card (cardburn.go), before QSV is tried:
	// the graph takes VAAPI's encoder here.
	hw.OverlayCard = h264 && e.overlayCardWorks(ctx, dir, transcoding.VideoEncode{Hardware: hw.Name, LowPower: hw.LowPower})
	// QSV after the chains that will hand it their pictures: our tones on the
	// card, Intel's, the deinterlacing. One that fails leaves VAAPI's encoder
	// everywhere: QSV is only a few per cent faster.
	// HEVC Main 12 and Main 4:2:2 10 (Rext): decoded on the card when each
	// chain this card was found to run takes their pictures, not only the
	// scaler to 8 bits. An Intel N100 does (iHD, 2026-12-10,
	// engine/ffmpeg/README.md).
	rextPasses := func(sample string) bool {
		var tries []func() bool
		tries = append(tries, func() bool { return decodes(sample, toGPU) })
		if hw.KeepsHDR10 {
			tries = append(tries, func() bool {
				return e.selfTestIn(ctx, dir, append(append(vaapiDeviceArgs(dev),
					"-hwaccel", "vaapi", "-hwaccel_device", vaapiDeviceName, "-hwaccel_output_format", "vaapi",
					"-i", sample, "-frames:v", "5", "-vf", strings.Join(vaapiFilters(keep), ",")), vaapiCodec(keep)...), "-f", "null", "-") == nil
			})
		}
		if hw.DecodesBeforeSoftToneMap {
			tries = append(tries, func() bool { return decodes(sample, vaapiScaleAndDownload(test)+",format=nv12,hwupload") })
		}
		if hw.ToneMap {
			tries = append(tries, func() bool { return lit(sample) })
		}
		if hw.ToneFilterVulkan {
			tries = append(tries, func() bool { return e.vulkanTones(ctx, dir, dev, sample, hw.EncodesHEVC) })
		}
		if hw.ToneFilterVulkanVAAPI {
			tries = append(tries, func() bool {
				enc := transcoding.VideoEncode{LowPower: hw.LowPower, LowPowerHEVC: hw.LowPowerHEVC, CardTonesVAAPIDirect: hw.ToneFilterVulkanVAAPIDirect}
				return e.vulkanVAAPITonesTry(ctx, dir, dev, sample, hw.EncodesHEVC, enc)
			})
		}
		if hw.DeinterlaceCard {
			tries = append(tries, func() bool { return decodes(sample, vaapiDeinterlace+","+toGPU) })
		}
		if hw.OverlayCard {
			tries = append(tries, func() bool {
				return e.overlayCardWorksOn(ctx, dir, sample, transcoding.VideoEncode{Hardware: hw.Name, LowPower: hw.LowPower})
			})
		}
		ok := make([]bool, len(tries))
		fns := make([]func(), len(tries))
		for i, try := range tries {
			fns[i] = func() { ok[i] = try() }
		}
		together(fns...)
		return !slices.Contains(ok, false)
	}
	var hevc12, hevc422 bool
	together(
		func() { hevc12 = hevc10 && hevc12Made && rextPasses("hevc12.mkv") },
		func() { hevc422 = hevc10 && hevc422Made && rextPasses("hevc422.mkv") },
	)
	if hw.EncoderQSV {
		q := test
		q.QSV, q.HWDecode = true, true
		qsvAfter := func(sample, filters string) bool {
			args := append(vaapiDeviceArgs(dev),
				"-hwaccel", "vaapi", "-hwaccel_device", vaapiDeviceName, "-hwaccel_output_format", "vaapi",
				"-i", sample, "-frames:v", "5", "-vf", filters+","+strings.Join(qsvFilters, ","))
			return e.selfTestIn(ctx, dir, append(args, qsvCodec(q)...), "-f", "null", "-") == nil
		}
		ok := true
		if hw.ToneFilterVulkanVAAPI {
			enc := transcoding.VideoEncode{LowPower: hw.LowPower, CardTonesVAAPIDirect: hw.ToneFilterVulkanVAAPIDirect, QSV: true}
			ok = e.vulkanVAAPITonesTry(ctx, dir, dev, "hevc10.mkv", false, enc)
		}
		if ok && hw.ToneMap {
			ok = qsvAfter("hdr10.mkv", tones)
		}
		if ok && hw.DeinterlaceCard {
			ok = qsvAfter("h264.mkv", vaapiDeinterlace+","+toGPU)
		}
		hw.EncoderQSV = ok
	}
	if hw.ToneFilterVulkan || hw.ToneFilterVulkanVAAPI {
		keepMesaCache(dir) // the shaders those chains compiled (mesacache.go)
	}
	if h264 || hevc || av1 || mpeg2 || vp9 {
		hw.Decodes = vaapiDecoders{h264: h264, hevc: hevc, hevc10: hevc10, hevc12: hevc12, hevc422: hevc422,
			av1: av1, mpeg2: mpeg2, vp9: vp9, vp9p2: vp9p2, deinterlace: hw.DeinterlaceCard}.decodes
	}
	return hw
}

// vaapiDecoders: what a VAAPI card was seen decoding on the card, each
// stream through the chains it runs.
type vaapiDecoders struct {
	h264, hevc, hevc10, av1, mpeg2, vp9, vp9p2 bool
	// hevc12, hevc422: HEVC Main 12 (yuv420p12le) and Main 4:2:2 10
	// (yuv422p10le), which ffprobe names "Rext" alike: told by their pixels.
	hevc12, hevc422 bool
	deinterlace     bool // Hardware.DeinterlaceCard
}

func (d vaapiDecoders) decodes(s transcoding.Source) bool {
	if s.Interlaced && !d.deinterlace {
		return false
	}
	profile := strings.ToLower(s.Profile)
	switch s.Codec {
	case "h264":
		return d.h264 && s.BitDepth <= 8 && (s.PixFmt == "" || s.PixFmt == "yuv420p")
	case "hevc":
		return (d.hevc && profile == "main" && (s.PixFmt == "" || s.PixFmt == "yuv420p")) ||
			(d.hevc10 && profile == "main 10" && (s.PixFmt == "" || s.PixFmt == "yuv420p10le")) ||
			(d.hevc12 && profile == "rext" && s.PixFmt == "yuv420p12le") ||
			(d.hevc422 && profile == "rext" && s.PixFmt == "yuv422p10le")
	case "av1":
		return d.av1 && profile == "main" && (s.PixFmt == "" || s.PixFmt == "yuv420p" || s.PixFmt == "yuv420p10le")
	case "mpeg2video":
		return d.mpeg2 && (profile == "main" || profile == "simple") && (s.PixFmt == "" || s.PixFmt == "yuv420p")
	case "vp9":
		return (d.vp9 && profile == "profile 0" && (s.PixFmt == "" || s.PixFmt == "yuv420p")) ||
			(d.vp9p2 && profile == "profile 2" && (s.PixFmt == "" || s.PixFmt == "yuv420p10le"))
	}
	return false
}

// litLuma: a mean luma above this (8 bits, video range: black is 16) is a
// picture. testsrc2's, tone-mapped, is far above.
const litLuma = 32

// meanLuma is the mean of the first picture's luma in a raw NV12 file of
// pictures of n pixels; 0 when it cannot be read.
func meanLuma(path string, n int) float64 {
	b, err := os.ReadFile(path)
	if err != nil || n <= 0 || len(b) < n {
		return 0
	}
	var sum int
	for _, v := range b[:n] {
		sum += int(v)
	}
	return float64(sum) / float64(n)
}

// selfTestLit: the first picture of a file a self-test made, decoded on the
// processor, is lit (litLuma), not black.
func (e Engine) selfTestLit(ctx context.Context, dir, file string) bool {
	out := file + ".gray"
	if e.selfTestIn(ctx, dir, []string{"-i", file, "-frames:v", "1", "-vf", "format=gray"}, "-f", "rawvideo", "-y", out) != nil {
		return false
	}
	st, err := os.Stat(filepath.Join(dir, out))
	if err != nil {
		return false
	}
	return meanLuma(filepath.Join(dir, out), int(st.Size())) > litLuma
}

// together runs the functions at once and waits for all of them.
func together(fns ...func()) {
	var wg sync.WaitGroup
	for _, f := range fns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f()
		}()
	}
	wg.Wait()
}

// vaapiDeviceName names the device in FFmpeg's arguments.
const vaapiDeviceName = "va"

// vaapiDeviceArgs open the device for the decoder and for hwupload alike: a
// picture decoded or drawn in memory goes to the card to be encoded.
func vaapiDeviceArgs(dev string) []string {
	return []string{"-init_hw_device", "vaapi=" + vaapiDeviceName + ":" + dev, "-filter_hw_device", vaapiDeviceName}
}

// vaapiGPUFrames: the picture stays on the card from the decoder to the encoder.
// Mapping tones needs it in memory, and so does drawing subtitles, unless the
// card draws them (cardBurn).
func vaapiGPUFrames(e transcoding.VideoEncode) bool {
	_, ok := vaapiDevice(e.Hardware)
	return ok && e.HWDecode && !e.SoftToneMap && burnOnCard(e) && (!e.Deinterlace || e.CardDeinterlace)
}

// vaapiHardTones: HDR tones mapped on the card.
func vaapiHardTones(e transcoding.VideoEncode) bool {
	_, ok := vaapiDevice(e.Hardware)
	return ok && e.HWDecode && e.ToneMap && !e.SoftToneMap
}

// vaapiGPUScaled: HDR tones wait in memory, but the picture is scaled on the card
// before it goes there, a quarter of the pixels to copy and to work on.
func vaapiGPUScaled(e transcoding.VideoEncode) bool {
	_, ok := vaapiDevice(e.Hardware)
	return ok && e.HWDecode && e.SoftToneMap && !vulkanCardTones(e) && !vulkanVAAPITones(e) && e.BurnSubtitle == nil && !e.Deinterlace
}

func vaapiScaleAndDownload(e transcoding.VideoEncode) string {
	return "scale_vaapi=w=" + strconv.Itoa(e.Width) + ":h=" + strconv.Itoa(e.Height) + ":format=p010,hwdownload,format=p010le"
}

func vaapiDecoderArgs(e transcoding.VideoEncode) []string {
	dev, ok := vaapiDevice(e.Hardware)
	if !ok {
		return nil
	}
	if g, ok := hybridCard(e); ok {
		return hybridDecoderArgs(g)
	}
	if vulkanCardTones(e) {
		return vulkanDecoderArgs(dev)
	}
	if vulkanVAAPITones(e) {
		return vulkanVAAPIDecoderArgs(dev)
	}
	a := vaapiDeviceArgs(dev)
	if !e.HWDecode {
		return a
	}
	a = append(a, "-hwaccel", "vaapi", "-hwaccel_device", vaapiDeviceName)
	if vaapiGPUFrames(e) || vaapiGPUScaled(e) || vaapiHardTones(e) {
		a = append(a, "-hwaccel_output_format", "vaapi")
	}
	return a
}

// vaapiDeinterlace: deinterlace_vaapi, the driver's best method, one picture
// per frame (the processor's bwdif sends a frame per frame too), only the
// frames marked interlaced.
const vaapiDeinterlace = "deinterlace_vaapi=rate=frame:auto=1"

func vaapiFilters(e transcoding.VideoEncode) []string {
	if e.Deinterlace && e.CardDeinterlace {
		d := e
		d.Deinterlace = false
		return append([]string{vaapiDeinterlace}, vaapiFilters(d)...)
	}
	size := "scale_vaapi=w=" + strconv.Itoa(e.Width) + ":h=" + strconv.Itoa(e.Height)
	if e.KeepHDR {
		// Scaled in 10 bits, nothing else touched: the frames keep their colour
		// tags and their mastering display, which the encoder writes again.
		return []string{size + ":format=p010"}
	}
	if vaapiHardTones(e) {
		// Scaled in 10 bits, then mapped to BT.709 in 8. Alone, the card's
		// mapping leaves the picture a quarter darker than the processor's
		// table; brightened by 16, as Jellyfin does, the two average the same
		// to one or two levels (two films, three scenes each).
		//
		// On a UHD 750, the encoder fails after some seconds ("Failed to map
		// output buffers") on what the mapping gives at a size that is not a
		// multiple of 16, 1920×802 here, or hangs when it is resized as it is.
		// Mapped at the next multiple, then brought to the size: whole clips
		// pass, 1088→1080 and 816→802.
		w16, h16 := (e.Width+15)/16*16, (e.Height+15)/16*16
		tones := []string{"procamp_vaapi=b=16", "tonemap_vaapi=format=nv12:p=bt709:t=bt709:m=bt709"}
		if w16 == e.Width && h16 == e.Height {
			return append([]string{size}, tones...)
		}
		return append(append([]string{"scale_vaapi=w=" + strconv.Itoa(w16) + ":h=" + strconv.Itoa(h16)}, tones...), size+":format=nv12")
	}
	return []string{size + ":format=nv12"}
}

func vaapiCodec(e transcoding.VideoEncode) []string {
	rate := strconv.FormatInt(e.Bitrate, 10)
	codec := []string{"-c:v", encoderVAAPI, "-profile:v", "high"}
	switch {
	case e.KeepHDR:
		// The hvc1 tag: Safari plays HEVC in fMP4 only with it.
		codec = []string{"-c:v", "hevc_vaapi", "-profile:v", "main10", "-tag:v", "hvc1"}
	case vulkanVAAPITones(e) && sdr10(e):
		// Our tones in 10 bits between VAAPI's decoder and encoder (vulkan.go).
		codec = []string{"-c:v", "hevc_vaapi", "-profile:v", "main10", "-tag:v", "hvc1"}
	case e.HEVC:
		codec = []string{"-c:v", "hevc_vaapi", "-profile:v", "main", "-tag:v", "hvc1"}
	}
	if (e.KeepHDR || e.HEVC) && e.LowPowerHEVC || !(e.KeepHDR || e.HEVC) && e.LowPower {
		codec = append(codec, "-low_power", "1") // Hardware.LowPower
	}
	// A forced frame is an IDR with this encoder: each segment starts on one.
	return append(codec, "-rc_mode", "VBR",
		"-b:v", rate, "-maxrate", rate, "-bufsize", strconv.FormatInt(e.Bitrate*2, 10),
		"-force_key_frames", keyFrames)
}
