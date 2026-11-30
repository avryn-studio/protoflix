package ffmpeg

import (
	"strings"
	"testing"

	"protoflix/server/internal/transcoding"
)

// An interlaced film stays on the card where it deinterlaces; else the
// processor's bwdif, as before.
func TestVAAPIDeinterlace(t *testing.T) {
	args := func(card bool) (string, string) {
		e := transcoding.VideoEncode{Hardware: vaapiName("/dev/dri/renderD128"), Width: 1280, Height: 720, Bitrate: 4e6,
			HWDecode: true, Deinterlace: true, CardDeinterlace: card, LowPower: true}
		s := transcoding.Spec{VideoIndex: 0, VideoCodec: "h264", AudioIndex: -1, Encode: &e}
		return strings.Join(prefix(s), " "), strings.Join(Args(s), " ")
	}
	p, a := args(true)
	if !strings.Contains(p, "-hwaccel_output_format vaapi") || !strings.Contains(a, "-vf deinterlace_vaapi=rate=frame:auto=1,scale_vaapi=w=1280:h=720:format=nv12 -c:v h264_vaapi") ||
		strings.Contains(a, "bwdif") {
		t.Errorf("on the card:\n%s\n%s", p, a)
	}
	if _, a = args(false); !strings.Contains(a, "bwdif") || strings.Contains(a, "deinterlace_vaapi") {
		t.Errorf("on the processor:\n%s", a)
	}
}
