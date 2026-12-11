package playback

import (
	"testing"

	ma "protoflix/server/internal/mediaanalysis"
)

// What a phone declares for a Chromecast up to its third generation: H.264 up to 1080p, AAC.
var castHD = ClientCaps{Profile: "chromecast@1",
	Video: []VideoDecl{{Codec: "h264", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8}}},
	Audio: []AudioDecl{{Codec: "aac", MaxChannels: 2}, {Codec: "mp3", MaxChannels: 2}},
}

func TestChromecastIsKnown(t *testing.T) {
	p, ok := LookupProfile("chromecast@1")
	if !ok || p.ID() != "chromecast@1" || p.SelectsAudio {
		t.Fatalf("chromecast@1: %+v, known %v", p.ID(), ok)
	}
}

// An MP4 of H.264 and AAC goes to the Cast receiver as it is.
func TestChromecastPlaysAnMP4AsItIs(t *testing.T) {
	streams := []ma.Stream{
		{Index: 0, Kind: ma.Video, Codec: "h264", Profile: "High", Level: 41, Width: 1920, Height: 1080, BitDepth: 8, HDR: ma.SDR},
		{Index: 1, Kind: ma.Audio, Codec: "aac", Channels: 2, Default: true},
	}
	p := Decide(Input{Container: "mp4", Streams: streams, AllowExperimental: true, CanConvert: true, Client: castHD})
	if p.Mode != DirectPlay {
		t.Fatalf("mode %s, reasons %v", p.Mode, codes(p))
	}
}

// The receiver opens no Matroska: the same streams are copied into what it reads, not converted.
func TestChromecastGetsAMatroskaRemuxed(t *testing.T) {
	streams := []ma.Stream{
		{Index: 0, Kind: ma.Video, Codec: "h264", Profile: "High", Level: 41, Width: 1920, Height: 1080, BitDepth: 8, HDR: ma.SDR},
		{Index: 1, Kind: ma.Audio, Codec: "aac", Channels: 2, Default: true},
	}
	p := Decide(Input{Container: "matroska", Streams: streams, AllowExperimental: true, CanConvert: true, Client: castHD})
	if p.Mode != Remux {
		t.Fatalf("mode %s, reasons %v", p.Mode, codes(p))
	}
}

// A 4K HEVC film is converted for a Chromecast that did not declare HEVC; AC-3 sound too.
func TestChromecastConvertsWhatItDoesNotDecode(t *testing.T) {
	streams := []ma.Stream{
		{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Level: 153, Width: 3840, Height: 2160, BitDepth: 10, HDR: ma.SDR},
		{Index: 1, Kind: ma.Audio, Codec: "ac3", Channels: 6, Default: true},
	}
	p := Decide(Input{Container: "matroska", Streams: streams, AllowExperimental: true, CanConvert: true, Client: castHD})
	if p.Mode != Transcode {
		t.Fatalf("mode %s, reasons %v", p.Mode, codes(p))
	}
	var video, audio bool
	for _, c := range codes(p) {
		video = video || c == "video_codec_unsupported"
		audio = audio || c == "audio_codec_unsupported"
	}
	if !video || !audio {
		t.Fatalf("the plan does not say why: %v", codes(p))
	}
}
