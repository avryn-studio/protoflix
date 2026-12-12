package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"protoflix/server/internal/playback"
)

// Any account may ask for a forecast: it says what goes out and whether the
// card or the processor makes it, never the encoder nor how the machine works.
func TestPreviewKeepsTheMachineToItself(t *testing.T) {
	b, err := json.Marshal(previewOf(playback.Plan{Mode: playback.Transcode, Tracks: []playback.Track{
		{Kind: "video", Action: "transcode", Codec: "hevc", OutCodec: "hevc", OutHeight: 1080, HWDecode: true, Encoder: "hevc_nvenc",
			ToneMap: true, ToneFilter: true, ToneMapSoftware: true, SliceThreads: true, FasterEncode: 1},
	}}, true))
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	for _, want := range []string{`"video_encoder":"hardware"`, `"out_codec":"hevc"`, `"out_height":1080`, `"playable_now":true`} {
		if !strings.Contains(got, want) {
			t.Errorf("%s missing in %s", want, got)
		}
	}
	for _, leak := range []string{"nvenc", `"encoder"`, "hw_decode", "tone_", "slice_threads", "faster_encode"} {
		if strings.Contains(got, leak) {
			t.Errorf("%s in %s", leak, got)
		}
	}
}
