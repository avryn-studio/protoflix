package ffmpeg

import (
	"context"
	"strconv"
	"strings"

	"protoflix/server/internal/transcoding"
)

// HDR tones on a VAAPI machine's card, through Vulkan: its decoder, scale_vulkan,
// ProtoFlix's tone filter (tonemap_protoflix_vulkan) and its encoder, the
// picture never leaving the card. VAAPI's own frames cannot be handed to Vulkan
// there (Mesa, AMD: the driver's memory layout is refused), and Vulkan's not
// back to VAAPI's encoder, so such a conversion runs through Vulkan from end
// to end; every other one stays VAAPI's.
//
// On a Ryzen 5 5600H's iGPU (Vega, RADV), the processor's filter took 22 s of
// processor a minute of 4K HDR10 film to 1080p, and limited four conversions at
// once to 1.18× real time each (engine/ffmpeg/README.md, the hybrid laptop).
// Vulkan's encoder is the same block as VAAPI's: the same picture, to 0.2
// VMAF points.

// vulkanDeviceName names the device in FFmpeg's arguments.
const vulkanDeviceName = "vk"

// vulkanCardTones: this conversion maps its tones on the card through Vulkan
// (Hardware.ToneFilterVulkan). Dolby Vision profile 5 too where this build
// reshapes it there (Hardware.CardToneDoVi), else on the processor; subtitles
// are drawn and pictures deinterlaced in memory.
func vulkanCardTones(e transcoding.VideoEncode) bool {
	_, ok := vaapiDevice(e.Hardware)
	return ok && e.HWDecode && e.SoftToneMap && e.ToneFilter && (!e.ToneDoVi || e.CardTonesDoVi) && e.CardTones &&
		!e.CardTonesVAAPI && e.BurnSubtitle == nil && !e.Deinterlace
}

// vulkanVAAPITones: the same filter through Vulkan, but between VAAPI's
// decoder and encoder (Hardware.ToneFilterVulkanVAAPI).
func vulkanVAAPITones(e transcoding.VideoEncode) bool {
	_, ok := vaapiDevice(e.Hardware)
	return ok && e.HWDecode && e.SoftToneMap && e.ToneFilter && (!e.ToneDoVi || e.CardTonesDoVi) && e.CardTones &&
		e.CardTonesVAAPI && e.BurnSubtitle == nil && !e.Deinterlace
}

// vulkanVAAPIDecoderArgs: VAAPI's device on the render node. Vulkan's is
// derived from it by the chain's hwmap (vulkanVAAPIFilters), while the
// decoder already runs: hwmap=derive_device never takes a device derived
// before, so a Vulkan device named here as well was a second one. On an Intel
// N100, without it (and the QSV one, qsv.go): the first segment 32 to 57 ms
// sooner, 10 MB less of the card's memory (2026-11-30, engine/ffmpeg/README.md).
func vulkanVAAPIDecoderArgs(dev string) []string {
	return append(vaapiDeviceArgs(dev), "-hwaccel", "vaapi", "-hwaccel_device", vaapiDeviceName, "-hwaccel_output_format", "vaapi")
}

// vulkanVAAPIFilters: scaled by VAAPI in 10 bits, handed to Vulkan (hwmap),
// mapped there, brought to memory and uploaded to VAAPI again for its
// encoder: 3 MB a 1080p picture, against the wrong picture of a direct map.
func vulkanVAAPIFilters(e transcoding.VideoEncode) []string {
	scale := "scale_vaapi=w=" + strconv.Itoa(e.Width) + ":h=" + strconv.Itoa(e.Height) + ":format=p010"
	tones := strings.Replace(toneFilter(e), "tonemap_protoflix", "tonemap_protoflix_vulkan", 1)
	format := "nv12"
	if sdr10(e) {
		tones, format = withP010(tones), "p010le" // HEVC Main 10 SDR (vaapiCodec)
	}
	if e.CardTonesVAAPIDirect {
		// Written into VAAPI surfaces seen by Vulkan (our filter's vaapi_out),
		// handed back to VAAPI by hwmap: no copy. On an Intel N100, 4K HDR10 to
		// 1080p at 6.2× real time against 4.7× with the copy, and 6.0× for
		// Intel's own tonemap_vaapi (2026-11-28).
		sep := ":"
		if !strings.Contains(tones, "=") {
			sep = "="
		}
		return []string{scale, "hwmap=derive_device=vulkan", tones + sep + "vaapi_out=1", "hwmap=derive_device=vaapi"}
	}
	return []string{scale, "hwmap=derive_device=vulkan", tones, "hwdownload", "format=" + format, "hwupload=derive_device=vaapi"}
}

// vulkanVAAPITonesTry runs that chain on a stream the card made (sample, in
// dir), with each encoder playback may ask of it, and checks the picture is
// lit.
func (e Engine) vulkanVAAPITonesTry(ctx context.Context, dir, dev, sample string, hevc bool, enc transcoding.VideoEncode) bool {
	try := func(enc transcoding.VideoEncode, out string) bool {
		devs, filters, codec := vulkanVAAPIDecoderArgs(dev), vulkanVAAPIFilters(enc), vaapiCodec(enc)
		if enc.QSV && !enc.HEVC {
			// As playback will run it, to QSV's encoder (qsv.go).
			filters, codec = append(filters, qsvFiltersFor(enc)...), qsvCodec(enc)
		}
		if e.selfTestIn(ctx, dir, append(append(devs, "-i", sample, "-frames:v", "5",
			"-vf", "setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc,"+strings.Join(filters, ",")),
			codec...), "-y", out) != nil {
			return false
		}
		return e.selfTestLit(ctx, dir, out)
	}
	// enc: the encoder as the server will use it (LowPower), and the chain
	// (CardTonesVAAPIDirect).
	tones := enc
	tones.Width, tones.Height, tones.Bitrate, tones.Hardware, tones.HWDecode = 320, 240, 5e5, vaapiName(dev), true
	tones.ToneMap, tones.SoftToneMap, tones.ToneFilter, tones.ToneDynamic, tones.TonePeakNits = true, true, true, true, 1000
	tones.CardTones, tones.CardTonesVAAPI = true, true
	// Named by the sample: two samples are tried at once (rextPasses).
	name := strings.TrimSuffix(sample, ".mkv")
	var h264, h265 bool
	together(
		func() { h264 = try(tones, name+"-vk-vaapi.mp4") },
		func() {
			t := tones
			t.HEVC = true
			h265 = !hevc || try(t, name+"-vk-vaapi-hevc.mp4")
		},
	)
	return h264 && h265
}

// vulkanSDR10 tries the chain hw maps its tones with (end to end, or between
// VAAPI's decoder and encoder) giving HEVC Main 10 SDR, and checks the
// picture is lit.
func (e Engine) vulkanSDR10(ctx context.Context, dir, dev, sample string, hw transcoding.Hardware) bool {
	t := transcoding.VideoEncode{Width: 320, Height: 240, Bitrate: 5e5, Hardware: vaapiName(dev), HWDecode: true,
		ToneMap: true, SoftToneMap: true, ToneFilter: true, ToneDynamic: true, TonePeakNits: 1000, CardTones: true,
		HEVC: true, SDR10: true, CardTonesP010: true, LowPower: hw.LowPower, LowPowerHEVC: hw.LowPowerHEVC}
	devs, filters, codec := vulkanDecoderArgs(dev), vulkanFilters(t), vulkanCodec(t)
	if !hw.ToneFilterVulkan {
		t.CardTonesVAAPI, t.CardTonesVAAPIDirect = true, hw.ToneFilterVulkanVAAPIDirect
		devs, filters, codec = vulkanVAAPIDecoderArgs(dev), vulkanVAAPIFilters(t), vaapiCodec(t)
	}
	out := strings.TrimSuffix(sample, ".mkv") + "-sdr10.mp4"
	return e.selfTestIn(ctx, dir, append(append(devs, "-i", sample, "-frames:v", "5",
		"-vf", "setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc,"+strings.Join(filters, ",")),
		codec...), "-y", out) == nil && e.selfTestLit(ctx, dir, out)
}

// cardDoViWords: what the help of a card's tone filter says when it reshapes
// Dolby Vision profile 5 (the processor's says the same).
const cardDoViWords = "Dolby Vision profile 5, reshaped by its RPU"

// vulkanDecoderArgs open Vulkan on the very card of the render node (by its
// DRM device, not by Vulkan's own order, where a laptop's other card may come
// first), for the decoder and the filters.
func vulkanDecoderArgs(dev string) []string {
	return []string{"-init_hw_device", "drm=dr:" + dev, "-init_hw_device", "vulkan=" + vulkanDeviceName + "@dr",
		"-filter_hw_device", vulkanDeviceName,
		"-hwaccel", "vulkan", "-hwaccel_device", vulkanDeviceName, "-hwaccel_output_format", "vulkan"}
}

// vulkanFilters: scaled in 10 bits, then mapped there, as on an Nvidia card.
func vulkanFilters(e transcoding.VideoEncode) []string {
	tones := strings.Replace(toneFilter(e), "tonemap_protoflix", "tonemap_protoflix_vulkan", 1)
	if sdr10(e) {
		tones = withP010(tones) // HEVC Main 10 SDR (vulkanCodec)
	}
	return []string{"scale_vulkan=w=" + strconv.Itoa(e.Width) + ":h=" + strconv.Itoa(e.Height), tones}
}

func vulkanCodec(e transcoding.VideoEncode) []string {
	rate := strconv.FormatInt(e.Bitrate, 10)
	codec := []string{"-c:v", "h264_vulkan", "-profile:v", "high"}
	if e.HEVC {
		// The hvc1 tag: Safari plays HEVC in fMP4 only with it.
		codec = []string{"-c:v", "hevc_vulkan", "-profile:v", "main", "-tag:v", "hvc1"}
		if sdr10(e) {
			codec[3] = "main10"
		}
	}
	// FFmpeg's base of VAAPI's and Vulkan's encoders makes a forced frame an
	// IDR: each segment starts on one.
	return append(codec, "-rc_mode", "vbr",
		"-b:v", rate, "-maxrate", rate, "-bufsize", strconv.FormatInt(e.Bitrate*2, 10),
		"-force_key_frames", keyFrames)
}

// vulkanTones tries the chain of playback on a 10-bit stream the card made
// (sample, in dir), scene peaks measured, with each encoder playback may ask
// of it.
func (e Engine) vulkanTones(ctx context.Context, dir, dev, sample string, hevc bool) bool {
	try := func(enc transcoding.VideoEncode) bool {
		return e.selfTestIn(ctx, dir, append(append(vulkanDecoderArgs(dev), "-i", sample, "-frames:v", "5",
			"-vf", "setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc,"+strings.Join(vulkanFilters(enc), ",")),
			vulkanCodec(enc)...), "-f", "null", "-") == nil
	}
	tones := transcoding.VideoEncode{Width: 320, Height: 180, Bitrate: 5e5, Hardware: vaapiName(dev), HWDecode: true,
		ToneMap: true, SoftToneMap: true, ToneFilter: true, ToneDynamic: true, TonePeakNits: 1000, CardTones: true}
	var h264, h265 bool
	together(
		func() { h264 = try(tones) },
		func() {
			t := tones
			t.HEVC = true
			h265 = !hevc || try(t)
		},
	)
	return h264 && h265
}
