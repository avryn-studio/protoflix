package ffmpeg

import (
	"strings"
	"testing"

	"protoflix/server/internal/transcoding"
)

// The AAC's rate is the one the decision chose; without one, its channels'.
func TestArgsAudioBitrateFromSpec(t *testing.T) {
	for _, c := range []struct {
		rate int64
		want string
	}{{384000, "-c:a aac -ac 6 -b:a 384000"}, {0, "-c:a aac -ac 6 -b:a 640000"}} {
		a := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "h264", AudioIndex: 1, AudioChannels: 6, AudioBitrate: c.rate}), " ")
		if !strings.Contains(a, c.want) {
			t.Errorf("rate %d: %q lacks %q", c.rate, a, c.want)
		}
	}
}
