package ffmpeg

import (
	"strings"
	"testing"

	"protoflix/server/internal/transcoding"
)

// QSV encodes at the end of a chain all on the card; elsewhere, VAAPI.
func TestQSVEncode(t *testing.T) {
	args := func(e transcoding.VideoEncode) (string, string) {
		e.Hardware, e.Width, e.Height, e.Bitrate, e.HWDecode, e.QSV, e.LowPower = vaapiName("/dev/dri/renderD128"), 1920, 800, 4e6, true, true, true
		s := transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}
		return strings.Join(prefix(s), " "), strings.Join(Args(s), " ")
	}
	p, a := args(transcoding.VideoEncode{})
	if !strings.Contains(p, "-init_hw_device vaapi=va:/dev/dri/renderD128 -filter_hw_device va") || strings.Contains(p, "qsv=") ||
		!strings.Contains(a, "scale_vaapi=w=1920:h=800:format=nv12,hwmap=derive_device=qsv,format=qsv -c:v h264_qsv -profile:v high -preset veryfast -low_power 1 -b:v 4000000 -maxrate 4000001") ||
		!strings.Contains(a, "-async_depth 2") {
		t.Errorf("SDR on the card:\n%s\n%s", p, a)
	}
	p, a = args(transcoding.VideoEncode{ToneMap: true, SoftToneMap: true, ToneFilter: true, TonePeakNits: 1000,
		CardTones: true, CardTonesVAAPI: true, CardTonesVAAPIDirect: true})
	if !strings.Contains(p, "-init_hw_device vaapi=va:/dev/dri/renderD128 -filter_hw_device va -hwaccel vaapi") || strings.Contains(p, "vulkan=") || strings.Contains(p, "qsv=") ||
		!strings.Contains(a, "vaapi_out=1,hwmap=derive_device=vaapi,format=vaapi,hwmap=derive_device=qsv,format=qsv -c:v h264_qsv") {
		t.Errorf("our tones on the card:\n%s\n%s", p, a)
	}
	if _, a = args(transcoding.VideoEncode{HEVC: true}); strings.Contains(a, "qsv") {
		t.Errorf("HEVC stays VAAPI's:\n%s", a)
	}
	sub := 1
	if p, a = args(transcoding.VideoEncode{BurnSubtitle: &sub}); strings.Contains(a, "h264_qsv") || strings.Contains(p, "qsv") {
		t.Errorf("a subtitle drawn in memory stays VAAPI's:\n%s\n%s", p, a)
	}
}
