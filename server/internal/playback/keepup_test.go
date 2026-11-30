package playback

import (
	"testing"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/transcoding"
)

func keepUpOf(p Plan) []transcoding.Rung {
	for _, t := range p.Tracks {
		if t.Kind == "video" {
			return t.KeepUp
		}
	}
	return nil
}

// A 4K film converted to 1080p on the processor may step down to 720p, then
// 540p, its shape kept, each cheaper by the forecast, at a lower bitrate.
func TestKeepUpRungsOfAConversion(t *testing.T) {
	hw := smallOldServer
	hw.MaxHeight = 0 // the client's 1080p, not the processor's limit
	forrest := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 1600, BitDepth: 10,
		HDR: ma.HDR10, ColorTransfer: "smpte2084", FrameRate: "24000/1001"}
	p := Decide(Input{Container: "matroska", Streams: []ma.Stream{forrest, aac(2)}, CanConvert: true, CanEncodeVideo: true, Hardware: hw,
		AllowExperimental: true, Client: ClientCaps{Profile: "androidtv@1",
			Video: []VideoDecl{{Codec: "h264", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8}}}}})
	r := keepUpOf(p)
	if len(r) != 3 {
		t.Fatalf("rungs %+v (plan %+v)", r, p.Tracks)
	}
	// 720p and 540p as a 16:9 picture would be: a scope film is narrower.
	want := [][2]int{{1920, 800}, {1280, 532}, {960, 400}}
	for i, w := range want {
		if r[i].Width != w[0] || r[i].Height != w[1] {
			t.Errorf("rung %d: %dx%d, want %dx%d", i, r[i].Width, r[i].Height, w[0], w[1])
		}
		if i > 0 && (r[i].Cost <= 0 || r[i].Cost >= r[i-1].Cost || r[i].Bitrate > r[i-1].Bitrate) {
			t.Errorf("rung %d not cheaper: %+v", i, r)
		}
	}
	// The decoding of the 4K stays: 540p is far from a quarter of 1080p's cost.
	if share := r[2].Cost / r[0].Cost; share < 0.3 || share > 0.9 {
		t.Errorf("540p costs %.2f of 1080p", share)
	}

	// Already 720p: only 540p under it. A 1080p film to 540p: nothing.
	p = Decide(Input{Container: "matroska", Streams: []ma.Stream{forrest, aac(2)}, CanConvert: true, CanEncodeVideo: true, Hardware: hw,
		MaxHeight: 720, MaxHeightSource: "quality", AllowExperimental: true, Client: ClientCaps{Profile: "androidtv@1",
			Video: []VideoDecl{{Codec: "h264", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8}}}}})
	if r := keepUpOf(p); len(r) != 2 || r[1].Width != 960 {
		t.Errorf("from 720p: %+v", r)
	}
	tulsa := ma.Stream{Index: 0, Kind: ma.Video, Codec: "h264", Profile: "High", Width: 1920, Height: 1080, BitDepth: 8, HDR: ma.SDR, FrameRate: "24/1"}
	p = Decide(Input{Container: "matroska", Streams: []ma.Stream{tulsa, aac(2)}, CanConvert: true, CanEncodeVideo: true, Hardware: hw,
		MaxHeight: 480, MaxHeightSource: "quality", AllowExperimental: true, Client: ClientCaps{Profile: "androidtv@1",
			Video: []VideoDecl{{Codec: "h264", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8}}}}})
	if r := keepUpOf(p); r != nil {
		t.Errorf("from 480p: %+v", r)
	}
}

// Without a forecast (a card, or a processor not timed), the rungs carry no
// cost: the engine assumes its own share.
func TestKeepUpRungsWithoutForecast(t *testing.T) {
	v := ma.Stream{Index: 0, Kind: ma.Video, Codec: "h264", Profile: "High", Width: 1920, Height: 1080, BitDepth: 8, HDR: ma.SDR, FrameRate: "24/1"}
	in := Input{Hardware: transcoding.Hardware{}}
	r := keepUpRungs(in, v, Track{OutWidth: 1920, OutHeight: 1080, OutBitrate: 8e6}, 1920, 1080)
	if len(r) != 3 || r[1].Width != 1280 || r[1].Height != 720 || r[2].Width != 960 || r[2].Height != 540 {
		t.Fatalf("rungs %+v", r)
	}
	for _, x := range r {
		if x.Cost != 0 {
			t.Errorf("cost without forecast: %+v", r)
		}
	}
	if r[1].Bitrate != 4e6 || r[2].Bitrate != 2e6 {
		t.Errorf("bitrates %+v", r)
	}
	// Never above the planned bitrate (a link limit, a small source).
	r = keepUpRungs(in, v, Track{OutWidth: 1920, OutHeight: 1080, OutBitrate: 3e6}, 1920, 1080)
	if r[1].Bitrate != 3e6 || r[2].Bitrate != 2e6 {
		t.Errorf("capped bitrates %+v", r)
	}
	// A card that cannot bring 4K below a quarter per axis stops there.
	k := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Width: 3840, Height: 2160, BitDepth: 8, FrameRate: "24/1"}
	in.Hardware = transcoding.Hardware{Name: "x", MaxReduction: 3}
	if r := keepUpRungs(in, k, Track{OutWidth: 1920, OutHeight: 1080, OutBitrate: 12e6}, 1920, 1080); len(r) != 2 || r[1].Height != 720 {
		t.Errorf("limited reduction: %+v", r)
	}
}
