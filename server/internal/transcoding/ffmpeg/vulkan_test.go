package ffmpeg

import (
	"strings"
	"testing"

	"protoflix/server/internal/transcoding"
)

func TestVulkanCardTones(t *testing.T) {
	args := func(e transcoding.VideoEncode) (string, string) {
		e.Hardware, e.Width, e.Height, e.Bitrate = vaapiName("/dev/dri/renderD129"), 1920, 802, 8e6
		e.HWDecode, e.ToneMap, e.SoftToneMap, e.ToneFilter = true, true, true, true
		p := strings.Join(prefix(transcoding.Spec{VideoCodec: "hevc", Encode: &e}), " ")
		return p, strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}), " ")
	}
	p, a := args(transcoding.VideoEncode{CardTones: true, ToneDynamic: true, TonePeakNits: 1000})
	if !strings.Contains(p, "-init_hw_device drm=dr:/dev/dri/renderD129 -init_hw_device vulkan=vk@dr") ||
		!strings.Contains(p, "-hwaccel vulkan") || !strings.Contains(p, "-hwaccel_output_format vulkan") || strings.Contains(p, "vaapi") ||
		strings.Contains(a, "hwdownload") || strings.Contains(a, "hwupload") ||
		!strings.Contains(a, "scale_vulkan=w=1920:h=802,tonemap_protoflix_vulkan=peak=1000:dynamic=1 -c:v h264_vulkan -profile:v high -rc_mode vbr") {
		t.Errorf("HDR10:\n%s\n%s", p, a)
	}
	if _, a = args(transcoding.VideoEncode{CardTones: true, ToneHLG: true, HEVC: true}); !strings.Contains(a, "tonemap_protoflix_vulkan=trc=hlg -c:v hevc_vulkan") {
		t.Errorf("HLG, HEVC:\n%s", a)
	}
	if _, a = args(transcoding.VideoEncode{CardTones: true, CardTonesDoVi: true, ToneDoVi: true, ToneDynamic: true}); !strings.Contains(a, "tonemap_protoflix_vulkan=trc=dovi:dynamic=1 -c:v h264_vulkan") {
		t.Errorf("Dolby Vision 5 on the card:\n%s", a)
	}
	sub := 2
	for name, e := range map[string]transcoding.VideoEncode{
		"dolby vision 5": {CardTones: true, ToneDoVi: true},
		"subtitle":       {CardTones: true, BurnSubtitle: &sub},
		"deinterlaced":   {CardTones: true, Deinterlace: true},
		"not found":      {},
	} {
		p, a := args(e)
		if strings.Contains(p, "vulkan") || strings.Contains(a, "vulkan") || !strings.Contains(a, "tonemap_protoflix") || !strings.Contains(a, "h264_vaapi") {
			t.Errorf("%s:\n%s\n%s", name, p, a)
		}
	}
}

// Intel: VAAPI decodes and encodes, Vulkan maps the tones in between, the
// picture brought back to VAAPI through memory.
func TestVulkanVAAPITones(t *testing.T) {
	args := func(e transcoding.VideoEncode) (string, string) {
		e.Hardware, e.Width, e.Height, e.Bitrate = vaapiName("/dev/dri/renderD128"), 1920, 800, 8e6
		e.HWDecode, e.ToneMap, e.SoftToneMap, e.ToneFilter = true, true, true, true
		p := strings.Join(prefix(transcoding.Spec{VideoCodec: "hevc", Encode: &e}), " ")
		return p, strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}), " ")
	}
	p, a := args(transcoding.VideoEncode{CardTones: true, CardTonesVAAPI: true, ToneDynamic: true, TonePeakNits: 1000})
	if !strings.Contains(p, "-init_hw_device vaapi=va:/dev/dri/renderD128 -filter_hw_device va") || strings.Contains(p, "vulkan=") ||
		!strings.Contains(p, "-hwaccel vaapi -hwaccel_device va -hwaccel_output_format vaapi") ||
		!strings.Contains(a, "scale_vaapi=w=1920:h=800:format=p010,hwmap=derive_device=vulkan,tonemap_protoflix_vulkan=peak=1000:dynamic=1,"+
			"hwdownload,format=nv12,hwupload=derive_device=vaapi -c:v h264_vaapi") || strings.Contains(a, "h264_vulkan") {
		t.Errorf("HDR10:\n%s\n%s", p, a)
	}
	if _, a = args(transcoding.VideoEncode{CardTones: true, CardTonesVAAPI: true, ToneHLG: true}); !strings.Contains(a, "tonemap_protoflix_vulkan=trc=hlg,hwdownload") {
		t.Errorf("HLG:\n%s", a)
	}
	sub := 2
	for name, e := range map[string]transcoding.VideoEncode{
		"dolby vision 5 not on the card": {CardTones: true, CardTonesVAAPI: true, ToneDoVi: true},
		"subtitle":                       {CardTones: true, CardTonesVAAPI: true, BurnSubtitle: &sub},
		"deinterlaced":                   {CardTones: true, CardTonesVAAPI: true, Deinterlace: true},
	} {
		p, a := args(e)
		if strings.Contains(p, "vulkan") || strings.Contains(a, "vulkan") || !strings.Contains(a, "tonemap_protoflix") || !strings.Contains(a, "h264_vaapi") {
			t.Errorf("%s: the processor's tones expected:\n%s\n%s", name, p, a)
		}
	}
}

// Without the copy: our filter writes into VAAPI's surfaces, hwmap gives them back.
func TestVulkanVAAPITonesDirect(t *testing.T) {
	e := transcoding.VideoEncode{Hardware: vaapiName("/dev/dri/renderD128"), Width: 1920, Height: 800, Bitrate: 8e6,
		HWDecode: true, ToneMap: true, SoftToneMap: true, ToneFilter: true, ToneDynamic: true, TonePeakNits: 1000,
		CardTones: true, CardTonesVAAPI: true, CardTonesVAAPIDirect: true, LowPower: true}
	a := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}), " ")
	if !strings.Contains(a, "tonemap_protoflix_vulkan=peak=1000:dynamic=1:vaapi_out=1,hwmap=derive_device=vaapi -c:v h264_vaapi") ||
		strings.Contains(a, "hwdownload") || !strings.Contains(a, "-low_power 1") {
		t.Errorf("direct:\n%s", a)
	}
	e.ToneDynamic, e.TonePeakNits = false, 0
	if a = strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}), " "); !strings.Contains(a, "tonemap_protoflix_vulkan=vaapi_out=1,") {
		t.Errorf("no option before:\n%s", a)
	}
}

// HEVC Main 10 SDR (Q-10) through Vulkan: end to end on AMD, between VAAPI's
// decoder and encoder on Intel, with and without the copy.
func TestVulkanSDR10(t *testing.T) {
	base := transcoding.VideoEncode{Hardware: vaapiName("/dev/dri/renderD128"), Width: 1920, Height: 800, Bitrate: 8e6,
		HWDecode: true, ToneMap: true, SoftToneMap: true, ToneFilter: true, ToneDynamic: true, TonePeakNits: 1000,
		CardTones: true, HEVC: true, SDR10: true, CardTonesP010: true}
	args := func(e transcoding.VideoEncode) string {
		return strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}), " ")
	}
	if a := args(base); !strings.Contains(a, "tonemap_protoflix_vulkan=peak=1000:dynamic=1:p010=1 -c:v hevc_vulkan -profile:v main10") {
		t.Errorf("end to end:\n%s", a)
	}
	copied := base
	copied.CardTonesVAAPI = true
	if a := args(copied); !strings.Contains(a, "tonemap_protoflix_vulkan=peak=1000:dynamic=1:p010=1,hwdownload,format=p010le,hwupload=derive_device=vaapi -c:v hevc_vaapi -profile:v main10") {
		t.Errorf("copied:\n%s", a)
	}
	direct := copied
	direct.CardTonesVAAPIDirect = true
	if a := args(direct); !strings.Contains(a, "tonemap_protoflix_vulkan=peak=1000:dynamic=1:p010=1:vaapi_out=1,hwmap=derive_device=vaapi -c:v hevc_vaapi -profile:v main10") {
		t.Errorf("direct:\n%s", a)
	}
	// Not asked, not able, or not our tones: 8 bits as before.
	for name, f := range map[string]func(*transcoding.VideoEncode){
		"client":   func(e *transcoding.VideoEncode) { e.SDR10 = false },
		"filter":   func(e *transcoding.VideoEncode) { e.CardTonesP010 = false },
		"no tones": func(e *transcoding.VideoEncode) { e.CardTones = false },
	} {
		for _, e := range []transcoding.VideoEncode{base, copied, direct} {
			f(&e)
			if a := args(e); strings.Contains(a, "p010=1") || strings.Contains(a, "main10") {
				t.Errorf("%s: 10 bits where it should not:\n%s", name, a)
			}
		}
	}
}
