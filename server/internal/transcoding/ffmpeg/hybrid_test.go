package ffmpeg

import (
	"strings"
	"testing"

	"protoflix/server/internal/transcoding"
)

// Hybrid on a VAAPI card: decoded on the processor, uploaded, the card's chain
// as with its own decoder; where that chain decodes through Vulkan, the
// processor's filters as before.
func TestHybridVAAPI(t *testing.T) {
	args := func(e transcoding.VideoEncode) (string, string) {
		e.Hardware, e.Width, e.Height, e.Bitrate, e.Hybrid, e.LowPower = vaapiName("/dev/dri/renderD128"), 1920, 800, 4e6, true, true
		s := transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}
		return strings.Join(prefix(s), " "), strings.Join(Args(s), " ")
	}
	p, a := args(transcoding.VideoEncode{QSV: true})
	if strings.Contains(p, "-hwaccel") || !strings.Contains(p, "-init_hw_device vaapi=va:/dev/dri/renderD128 -filter_hw_device va -threads") ||
		!strings.Contains(a, "-vf format=nv12|p010le,hwupload,scale_vaapi=w=1920:h=800:format=nv12,hwmap=derive_device=qsv,format=qsv -c:v h264_qsv") || !strings.Contains(a, "-async_depth 2") {
		t.Errorf("SDR, QSV:\n%s\n%s", p, a)
	}
	p, a = args(transcoding.VideoEncode{QSV: true, ToneMap: true, SoftToneMap: true, ToneFilter: true, ToneDynamic: true, TonePeakNits: 1000,
		CardTones: true, CardTonesVAAPI: true, CardTonesVAAPIDirect: true})
	if strings.Contains(p, "-hwaccel") ||
		!strings.Contains(a, "-vf format=nv12|p010le,hwupload,scale_vaapi=w=1920:h=800:format=p010,hwmap=derive_device=vulkan,tonemap_protoflix_vulkan=") ||
		!strings.Contains(a, "vaapi_out=1,hwmap=derive_device=vaapi,format=vaapi,hwmap=derive_device=qsv,format=qsv") {
		t.Errorf("HDR10, our tones on the card:\n%s\n%s", p, a)
	}
	// AMD's tones decode through Vulkan: the processor's chain, uploaded at the end.
	_, a = args(transcoding.VideoEncode{ToneMap: true, SoftToneMap: true, ToneFilter: true, TonePeakNits: 1000, CardTones: true})
	if strings.Contains(a, "hwupload,scale_vaapi") || !strings.Contains(a, "format=nv12,hwupload -c:v h264_vaapi") {
		t.Errorf("HDR10, AMD:\n%s", a)
	}
	// Not hybrid: the card's decoder, as before.
	e := transcoding.VideoEncode{Hardware: vaapiName("/dev/dri/renderD128"), Width: 1920, Height: 800, Bitrate: 4e6, HWDecode: true}
	if p := strings.Join(prefix(transcoding.Spec{VideoCodec: "hevc", Encode: &e}), " "); !strings.Contains(p, "-hwaccel vaapi") {
		t.Errorf("the card's decoder:\n%s", p)
	}
}

// Hybrid on a Nvidia card: decoded on the processor, uploaded to CUDA, then
// the card's own chain: scale_cuda, its tones, NVENC.
func TestHybridNvidia(t *testing.T) {
	args := func(e transcoding.VideoEncode) (string, string) {
		e.Hardware, e.Width, e.Height, e.Bitrate, e.Hybrid = hardwareNVIDIA, 1920, 800, 4e6, true
		s := transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}
		return strings.Join(prefix(s), " "), strings.Join(Args(s), " ")
	}
	p, a := args(transcoding.VideoEncode{})
	if strings.Contains(p, "-hwaccel") || !strings.Contains(p, "-init_hw_device cuda=cu -filter_hw_device cu -threads") ||
		!strings.Contains(a, "-vf format=nv12|p010le,hwupload,scale_cuda=1920:800:format=nv12:interp_algo=lanczos -c:v h264_nvenc") {
		t.Errorf("SDR:\n%s\n%s", p, a)
	}
	_, a = args(transcoding.VideoEncode{ToneMap: true, SoftToneMap: true, ToneFilter: true, ToneDynamic: true, TonePeakNits: 1000, CardTones: true})
	if !strings.Contains(a, "-vf format=nv12|p010le,hwupload,scale_cuda=1920:800:format=p010le:interp_algo=lanczos,tonemap_protoflix_cuda=") {
		t.Errorf("HDR10, the card's tones:\n%s", a)
	}
	// Subtitles burnt in stay the processor's chain, as before.
	_, a = args(transcoding.VideoEncode{BurnSubtitle: new(int)})
	if strings.Contains(a, "hwupload,scale_cuda") {
		t.Errorf("burnt subtitles:\n%s", a)
	}
}

// One picture queued (Hardware.FrameQueue1): on a VAAPI or Nvidia card's chain.
func TestFrameQueue1(t *testing.T) {
	for _, c := range []struct {
		e    transcoding.VideoEncode
		want bool
	}{
		{transcoding.VideoEncode{Hardware: vaapiName("/dev/dri/renderD128"), HWDecode: true, FrameQueue1: true}, true},
		{transcoding.VideoEncode{Hardware: vaapiName("/dev/dri/renderD128"), HWDecode: true}, false},
		{transcoding.VideoEncode{Hardware: hardwareNVIDIA, HWDecode: true, FrameQueue1: true}, true},
		{transcoding.VideoEncode{Hardware: hardwareNVIDIA, Hybrid: true, FrameQueue1: true}, true},
		{transcoding.VideoEncode{Hardware: hardwareNVIDIA, HWDecode: true}, false},
		{transcoding.VideoEncode{FrameQueue1: true}, false},
	} {
		c.e.Width, c.e.Height, c.e.Bitrate = 1920, 800, 4e6
		p := strings.Join(prefix(transcoding.Spec{VideoCodec: "hevc", Encode: &c.e}), " ")
		if got := strings.Contains(p, "-frame_queue_size 1"); got != c.want {
			t.Errorf("%+v: %s", c.e, p)
		}
	}
}
