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

// Above 48 kHz the AAC is made at 48 kHz; at 48 kHz and below, or unknown,
// the source's own rate is kept (PLAN-V2.md, D4).
func TestArgsAudioSampleRate(t *testing.T) {
	for _, c := range []struct {
		rate   int
		capped bool
	}{{192000, true}, {96000, true}, {88200, true}, {48000, false}, {44100, false}, {0, false}} {
		a := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "h264", AudioIndex: 1, AudioChannels: 2, AudioSampleRate: c.rate}), " ")
		if got := strings.Contains(a, "-ar 48000"); got != c.capped {
			t.Errorf("rate %d: -ar 48000 %v, want %v (%q)", c.rate, got, c.capped, a)
		}
	}
	a := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "h264", AudioIndex: 1, AudioCopy: true, AudioSampleRate: 96000}), " ")
	if strings.Contains(a, "-ar") {
		t.Errorf("copied audio resampled: %q", a)
	}
}
