package playback

import (
	"testing"

	"protoflix/server/internal/transcoding"
)

// The bench times what a browser's playback runs: the 4K HDR10 film to
// 1080p H.264, its tones mapped on the card where it can; the 1080p one at
// 1080p, held to a lower bitrate.
func TestBenchPlan(t *testing.T) {
	hw := transcoding.Hardware{Name: "nvidia", Encoder: "h264_nvenc", SoftToneMap: true, ToneFilter: true, ToneFilterDynamic: true,
		ToneFilterCUDA: true, DecodesBeforeSoftToneMap: true, Decodes: func(transcoding.Source) bool { return true }}
	s, ok := BenchPlan(hw, transcoding.Bench4K, "/bench", "4k.mkv")
	if !ok || s.Root != "/bench" || s.RelPath != "4k.mkv" || s.VideoIndex != 0 || s.AudioIndex != -1 {
		t.Fatalf("4K: %+v", s)
	}
	if e := s.Encode; e.Height != 1080 || !e.ToneMap || !e.ToneFilter || !e.HWDecode || e.KeepHDR || e.SourceHeight != 2160 {
		t.Fatalf("4K encode: %+v", e)
	}
	s, ok = BenchPlan(hw, transcoding.Bench1080, "/bench", "hd.mkv")
	if !ok || s.Encode.Height != 1080 || s.Encode.ToneMap || !s.Encode.HWDecode || s.Encode.Bitrate > 6e6 || s.Encode.Bitrate < 4e6 {
		t.Fatalf("1080p: %+v %+v", s, s.Encode)
	}
	// The processor alone maps the tones too.
	if s, ok := BenchPlan(transcoding.Hardware{SoftToneMap: true, ToneFilter: true}, transcoding.Bench4K, "/bench", "4k.mkv"); !ok || s.Encode.HWDecode || !s.Encode.ToneMap {
		t.Fatalf("processor: %+v", s.Encode)
	}
}
