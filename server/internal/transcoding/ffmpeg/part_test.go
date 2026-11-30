package ffmpeg

import (
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/transcoding"
)

// A part that continues a playlist ("never pause") writes its own init
// segment and playlist, numbers its segments on, and keeps its times after
// those of the parts before it; a run of its own is as before.
func TestArgsOfAPart(t *testing.T) {
	enc := transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4e6}
	s := strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, Encode: &enc,
		Part: &transcoding.Part{N: 2, FirstSegment: 42, TimeOffset: 84084 * time.Millisecond}}), " ")
	for _, want := range []string{"-output_ts_offset 84.084000 -start_number 42", "-hls_fmp4_init_filename init2.mp4",
		"-hls_segment_options use_editlist=0:movflags=+frag_discont+negative_cts_offsets", "-hls_segment_filename seg%05d.m4s"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
	if !strings.HasSuffix(s, " part2.m3u8") {
		t.Errorf("playlist: %s", s)
	}
	s = strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, Encode: &enc}), " ")
	if strings.Contains(s, "-start_number") || strings.Contains(s, "-output_ts_offset") || strings.Contains(s, "frag_discont") ||
		!strings.Contains(s, "-hls_fmp4_init_filename init.mp4") || !strings.HasSuffix(s, " index.m3u8") {
		t.Errorf("a run of its own: %s", s)
	}
}
