package playback

import (
	"math"
	"slices"
	"testing"
	"time"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/transcoding"
)

// The small old server (engine/ffmpeg/README.md): an i5 without AVX decodes 4K
// HEVC at about real time, 1080p H.264 at 9×, and x264 holds 720p at 1.5×.
var smallOldServer = transcoding.Hardware{MaxHeight: 720, SoftToneMap: true,
	SoftwareEncode: 1280 * 720 * 24 * 1.5,
	SoftwareDecode: map[string]float64{"hevc": 3840 * 1600 * 24 * 1.0, "h264": 1920 * 1080 * 24 * 9},
	// 4K to 720p: a quarter of a second of zscale per second of film, and
	// nearly half a second of tone filter.
	SoftwareScale: 3840 * 2160 * 24 / 0.25, SoftwareTone: 1280 * 720 * 24 / 0.45}

func TestDecideSaysTheProcessorCannotKeepUp(t *testing.T) {
	plan := func(hw transcoding.Hardware, v ma.Stream) Plan {
		// The quality asked for: 720p, so that 1080p is converted too.
		return Decide(Input{Container: "matroska", Streams: []ma.Stream{v, aac(2)}, CanConvert: true, CanEncodeVideo: true, Hardware: hw,
			MaxHeight: 720, MaxHeightSource: "quality",
			AllowExperimental: true, Client: ClientCaps{Profile: "androidtv@1",
				Video: []VideoDecl{{Codec: "h264", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8}}}}})
	}
	slow := func(p Plan) (float64, bool) {
		i := slices.IndexFunc(p.Reasons, func(r Reason) bool { return r.Code == "server_too_slow" })
		if i < 0 {
			return 0, false
		}
		s, _ := p.Reasons[i].Params["speed"].(float64)
		return s, true
	}
	heart := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main", Width: 3840, Height: 1600, BitDepth: 8, HDR: ma.SDR, FrameRate: "24000/1001"}
	p := plan(smallOldServer, heart)
	if p.Mode != Transcode {
		t.Fatalf("not converted: %+v", p)
	}
	// Measured there: 0.39 to 0.48× to 720p.
	if s, ok := slow(p); !ok || s < 0.4 || s > 0.8 {
		t.Errorf("4K HEVC: %v %v, %+v", s, ok, p.Reasons)
	}
	// 1080p H.264 to 720p keeps up there (1.29× measured): nothing said.
	tulsa := ma.Stream{Index: 0, Kind: ma.Video, Codec: "h264", Profile: "High", Width: 1920, Height: 1080, BitDepth: 8, HDR: ma.SDR, FrameRate: "24/1"}
	if p := plan(smallOldServer, tulsa); p.Mode != Transcode {
		t.Fatalf("tulsa not converted: %+v", p)
	} else if s, ok := slow(p); ok {
		t.Errorf("1080p H.264 said too slow: %v", s)
	}
	// A codec not timed, a processor not timed, a hardware chain: nothing forecast.
	av1 := heart
	av1.Codec, av1.Profile = "av1", "Main"
	if _, ok := slow(plan(smallOldServer, av1)); ok {
		t.Error("AV1 was not timed")
	}
	if _, ok := slow(plan(transcoding.Hardware{MaxHeight: 720, SoftToneMap: true}, heart)); ok {
		t.Error("nothing was timed")
	}
}

// A player waiting where the conversion has not gone yet waits for the server.
func TestConversionBehindThePlayer(t *testing.T) {
	c := convState{speed: 0.6, produced: 70 * time.Second}
	for pos, want := range map[int64]bool{60_000: false, 66_000: false, 66_001: true, 70_000: true, 90_000: true} {
		if got := c.behind(pos); got != want {
			t.Errorf("at %d ms: %v, want %v", pos, got, want)
		}
	}
}

func TestFrameRate(t *testing.T) {
	for in, want := range map[string]float64{"24000/1001": 23.976, "25/1": 25, "30": 30, "": 24, "0/0": 24, "x": 24, "1000/1": 24} {
		if got := frameRate(in); math.Abs(got-want) > 0.001 {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

func TestForecastCountsScalingAndTones(t *testing.T) {
	hdr := ma.Stream{Codec: "hevc", Width: 3840, Height: 2160, FrameRate: "24/1"}
	bare := smallOldServer
	bare.SoftwareScale, bare.SoftwareTone = 0, 0
	plain := softwareSpeed(bare, hdr, 1280, 720, true, 0)
	scaled := softwareSpeed(smallOldServer, hdr, 1280, 720, false, 0)
	toned := softwareSpeed(smallOldServer, hdr, 1280, 720, true, 0)
	if !(plain > scaled && scaled > toned && toned > 0) {
		t.Fatalf("each step should slow it: %v %v %v", plain, scaled, toned)
	}
	// Per second of film: 1.35 decoding, 0.67 encoding, 0.25 scaling, 0.45 tones.
	if math.Abs(toned-1/(3840*2160.0/(3840*1600)+1/1.5+0.25+0.45)) > 0.01 {
		t.Errorf("4K HDR to 720p: %v", toned)
	}
	// Not scaled: no zscale counted.
	if a, b := softwareSpeed(smallOldServer, hdr, 3840, 2160, false, 0), softwareSpeed(bare, hdr, 3840, 2160, false, 0); a != b {
		t.Errorf("same size, scaling counted: %v %v", a, b)
	}
}

// 8-bit HEVC is timed apart, and only used for 8-bit sources.
func TestForecastTakes8BitHEVCApart(t *testing.T) {
	hw := smallOldServer
	hw.SoftwareDecode = map[string]float64{"hevc": 3840 * 1600 * 24, "hevc8": 3840 * 1600 * 24 * 1.5}
	v := ma.Stream{Codec: "hevc", Width: 3840, Height: 1600, BitDepth: 8, FrameRate: "24/1"}
	eight := softwareSpeed(hw, v, 1280, 534, false, 0)
	v.BitDepth = 10
	if ten := softwareSpeed(hw, v, 1280, 534, false, 0); !(eight > ten && ten > 0) {
		t.Errorf("8 bits %v, 10 bits %v", eight, ten)
	}
}

// Forecast too slow with x264's usual setting: the first faster one that
// keeps up is taken, else the fastest, and the warning gives its speed. A
// conversion that keeps up with a margin keeps the usual setting.
func TestDecideTakesAFasterSettingWhenBehind(t *testing.T) {
	// x264 holds 720p at just real time here, 1.6 and 2.5 times faster with
	// the faster settings.
	hw := smallOldServer
	hw.SoftwareEncode = 1280 * 720 * 24
	hw.SoftwareEncodeFaster = [2]float64{hw.SoftwareEncode * 1.6, hw.SoftwareEncode * 2.5}
	plan := func(hw transcoding.Hardware, v ma.Stream) (Plan, Track) {
		p := Decide(Input{Container: "matroska", Streams: []ma.Stream{v, aac(2)}, CanConvert: true, CanEncodeVideo: true, Hardware: hw,
			MaxHeight: 720, MaxHeightSource: "quality", AllowExperimental: true, Client: ClientCaps{Profile: "androidtv@1",
				Video: []VideoDecl{{Codec: "h264", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8}}}}})
		i := slices.IndexFunc(p.Tracks, func(t Track) bool { return t.Kind == "video" })
		if i < 0 || p.Mode != Transcode {
			t.Fatalf("not converted: %+v", p)
		}
		return p, p.Tracks[i]
	}
	slow := func(p Plan) (any, bool) {
		i := slices.IndexFunc(p.Reasons, func(r Reason) bool { return r.Code == "server_too_slow" })
		if i < 0 {
			return nil, false
		}
		return p.Reasons[i].Params["speed"], true
	}
	// 1080p H.264: 0.85× as usual, 1.25× with the first faster setting.
	tulsa := ma.Stream{Index: 0, Kind: ma.Video, Codec: "h264", Profile: "High", Width: 1920, Height: 1080, BitDepth: 8, HDR: ma.SDR, FrameRate: "24/1"}
	p, track := plan(hw, tulsa)
	if s, ok := slow(p); track.FasterEncode != 1 || ok {
		t.Errorf("1080p H.264: setting %d, warning %v %v", track.FasterEncode, s, ok)
	}
	if spec := specOf(p, "/", "a.mkv", 0); spec.Encode == nil || spec.Encode.Faster != 1 {
		t.Errorf("not passed to the engine: %+v", spec.Encode)
	}
	// 4K HEVC: behind even with the fastest, which is taken and whose speed is said.
	heart := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main", Width: 3840, Height: 1600, BitDepth: 8, HDR: ma.SDR, FrameRate: "24/1"}
	p, track = plan(hw, heart)
	fastest := softwareSpeed(hw, heart, track.OutWidth, track.OutHeight, false, 2)
	if s, ok := slow(p); track.FasterEncode != 2 || !ok || s != math.Round(fastest*100)/100 ||
		!(fastest > softwareSpeed(hw, heart, track.OutWidth, track.OutHeight, false, 0)) {
		t.Errorf("4K HEVC: setting %d, warning %v %v, fastest %v", track.FasterEncode, s, ok, fastest)
	}
	// Keeping up with a margin: the usual setting.
	if _, track := plan(smallOldServer, tulsa); track.FasterEncode != 0 {
		t.Errorf("1080p H.264 keeps up: setting %d", track.FasterEncode)
	}
	// The faster settings not timed: the usual one, and its speed said.
	hw.SoftwareEncodeFaster = [2]float64{}
	if p, track := plan(hw, tulsa); track.FasterEncode != 0 {
		t.Error("faster settings not timed, yet taken")
	} else if _, ok := slow(p); !ok {
		t.Error("no warning")
	}
}

// The source's pictures a second and bit depth reach the engine, for what the
// conversion costs the card (transcoding.Hardware.EncodeCost); 0 when unknown.
func TestSourceRateAndDepthReachTheEngine(t *testing.T) {
	for in, want := range map[string]float64{"24000/1001": 24000.0 / 1001, "25/1": 25, "0/0": 0, "": 0, "x": 0} {
		if got := knownFrameRate(in); math.Abs(got-want) > 0.001 {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
	p := Plan{Mode: Transcode, Tracks: []Track{{Kind: "video", Action: "transcode", Codec: "hevc", OutWidth: 1920, OutHeight: 802,
		InWidth: 3840, InHeight: 1604, InFrameRate: 23.976, InBitDepth: 10}}}
	e := specOf(p, "/", "a.mkv", 0).Encode
	if e == nil || e.SourceFrameRate != 23.976 || e.SourceBitDepth != 10 || e.SourceWidth != 3840 {
		t.Fatalf("encode: %+v", e)
	}
}
