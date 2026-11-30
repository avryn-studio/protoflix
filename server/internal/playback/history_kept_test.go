package playback

import "testing"

// The history tells a conversion of the sound alone from one of the picture (V1 review, 5.1).
func TestVideoKept(t *testing.T) {
	sound := Plan{Mode: Transcode, Partial: true, Tracks: []Track{{Kind: "video", Action: "copy"}, {Kind: "audio", Action: "transcode"}}}
	picture := Plan{Mode: Transcode, Tracks: []Track{{Kind: "video", Action: "transcode"}, {Kind: "audio", Action: "copy"}}}
	music := Plan{Mode: Transcode, Partial: true, Tracks: []Track{{Kind: "audio", Action: "transcode"}}}
	if k := videoKept(sound); k == nil || !*k {
		t.Fatalf("sound converted: %v", k)
	}
	if k := videoKept(picture); k == nil || *k {
		t.Fatalf("picture converted: %v", k)
	}
	if k := videoKept(music); k != nil {
		t.Fatalf("no picture: %v", *k)
	}
}
