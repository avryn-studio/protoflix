package playback

import (
	"testing"

	ma "protoflix/server/internal/mediaanalysis"
)

func TestAndroidMobileIsKnown(t *testing.T) {
	p, ok := LookupProfile("android-mobile@1")
	if !ok || p.ID() != "android-mobile@1" || !p.SelectsAudio {
		t.Fatalf("android-mobile@1: %+v, known %v", p.ID(), ok)
	}
	if _, ok := LookupProfile("android-mobile@2"); ok {
		t.Fatal("an unknown version must fall back to conservative")
	}
}

// A phone that decodes HEVC 10 bits plays a Matroska as it is; one that does not
// gets the picture converted, and the plan says why.
func TestAndroidMobilePlaysMatroskaHEVCAsItIs(t *testing.T) {
	streams := []ma.Stream{
		{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Level: 150, Width: 1920, Height: 1080, BitDepth: 10, HDR: ma.SDR},
		{Index: 1, Kind: ma.Audio, Codec: "aac", Channels: 2, Default: true},
	}
	declared := ClientCaps{Profile: "android-mobile@1",
		Video: []VideoDecl{{Codec: "h264", MaxWidth: 4096, MaxHeight: 2304, BitDepths: []int{8}},
			{Codec: "hevc", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8, 10}}},
		Audio: []AudioDecl{{Codec: "aac", MaxChannels: 8}, {Codec: "opus", MaxChannels: 8}},
	}
	p := Decide(Input{Container: "matroska", Streams: streams, AllowExperimental: true, CanConvert: true, Client: declared})
	if p.Mode != DirectPlay || p.Delivery.Container != "matroska" {
		t.Fatalf("HEVC 10 bits in Matroska should play as it is: mode %s, reasons %v", p.Mode, codes(p))
	}

	declared.Video = declared.Video[:1] // H.264 only
	p = Decide(Input{Container: "matroska", Streams: streams, AllowExperimental: true, CanConvert: true, Client: declared})
	if p.Mode == DirectPlay {
		t.Fatal("undeclared HEVC played as it is")
	}
	found := false
	for _, c := range codes(p) {
		found = found || c == "video_codec_unsupported"
	}
	if !found {
		t.Fatalf("the plan does not say the picture is why: %v", codes(p))
	}
}

// The app's own FFmpeg (ADR 0042): a phone that declares it plays a DVB recording's
// MPEG-2 and MP2 as they are, and H.264 10 bits; one that does not still gets them
// converted, as before.
func TestAndroidMobileCarriedDecoders(t *testing.T) {
	carried := ClientCaps{Profile: "android-mobile@1",
		Video: []VideoDecl{{Codec: "h264", MaxWidth: 4096, MaxHeight: 2304, BitDepths: []int{8, 10}},
			{Codec: "mpeg2video", MaxWidth: 1920, MaxHeight: 1088, BitDepths: []int{8}},
			{Codec: "mpeg4", MaxWidth: 1920, MaxHeight: 1088, BitDepths: []int{8}},
			{Codec: "vc1", MaxWidth: 1920, MaxHeight: 1088, BitDepths: []int{8}}},
		Audio: []AudioDecl{{Codec: "aac", MaxChannels: 8}, {Codec: "ac3", MaxChannels: 8}, {Codec: "mp2", MaxChannels: 8}, {Codec: "mp3", MaxChannels: 2}},
	}
	without := ClientCaps{Profile: "android-mobile@1",
		Video: []VideoDecl{{Codec: "h264", MaxWidth: 4096, MaxHeight: 2304, BitDepths: []int{8}}},
		Audio: []AudioDecl{{Codec: "aac", MaxChannels: 8}, {Codec: "ac3", MaxChannels: 8}, {Codec: "mp3", MaxChannels: 2}},
	}
	cases := []struct {
		name      string
		container string
		streams   []ma.Stream
	}{
		{"MPEG-2 and MP2 in a transport stream", "mpegts", []ma.Stream{
			{Index: 0, Kind: ma.Video, Codec: "mpeg2video", Profile: "Main", Width: 720, Height: 576, BitDepth: 8},
			{Index: 1, Kind: ma.Audio, Codec: "mp2", Channels: 2, Default: true}}},
		{"MPEG-2 and AC-3 in a program stream", "mpeg", []ma.Stream{
			{Index: 0, Kind: ma.Video, Codec: "mpeg2video", Profile: "Main", Width: 720, Height: 576, BitDepth: 8},
			{Index: 1, Kind: ma.Audio, Codec: "ac3", Channels: 6, Default: true}}},
		{"MPEG-4 Part 2 and MP3 in Matroska", "matroska", []ma.Stream{
			{Index: 0, Kind: ma.Video, Codec: "mpeg4", Profile: "Advanced Simple Profile", Width: 720, Height: 400, BitDepth: 8},
			{Index: 1, Kind: ma.Audio, Codec: "mp3", Channels: 2, Default: true}}},
		{"H.264 10 bits in Matroska", "matroska", []ma.Stream{
			{Index: 0, Kind: ma.Video, Codec: "h264", Profile: "High 10", Level: 41, Width: 1920, Height: 1080, BitDepth: 10, HDR: ma.SDR},
			{Index: 1, Kind: ma.Audio, Codec: "aac", Channels: 2, Default: true}}},
		{"VC-1 in Matroska", "matroska", []ma.Stream{
			{Index: 0, Kind: ma.Video, Codec: "vc1", Profile: "Advanced", Width: 1920, Height: 1080, BitDepth: 8},
			{Index: 1, Kind: ma.Audio, Codec: "ac3", Channels: 6, Default: true}}},
	}
	for _, c := range cases {
		p := Decide(Input{Container: c.container, Streams: c.streams, AllowExperimental: true, CanConvert: true, CanEncodeVideo: true, Client: carried})
		if p.Mode != DirectPlay {
			t.Errorf("%s, declared: mode %s, reasons %v", c.name, p.Mode, codes(p))
		}
		p = Decide(Input{Container: c.container, Streams: c.streams, AllowExperimental: true, CanConvert: true, CanEncodeVideo: true, Client: without})
		if p.Mode == DirectPlay {
			t.Errorf("%s, not declared: played as it is", c.name)
		}
	}
}

// Software decoding stops at 1080p, and VC-1 stays out of transport streams,
// which Media3 does not read it from.
func TestAndroidMobileCarriedDecodersLimits(t *testing.T) {
	carried := ClientCaps{Profile: "android-mobile@1",
		Video: []VideoDecl{{Codec: "mpeg2video", MaxWidth: 1920, MaxHeight: 1088, BitDepths: []int{8}},
			{Codec: "vc1", MaxWidth: 1920, MaxHeight: 1088, BitDepths: []int{8}}},
		Audio: []AudioDecl{{Codec: "ac3", MaxChannels: 8}},
	}
	audio := ma.Stream{Index: 1, Kind: ma.Audio, Codec: "ac3", Channels: 6, Default: true}
	vc1 := []ma.Stream{{Index: 0, Kind: ma.Video, Codec: "vc1", Profile: "Advanced", Width: 1920, Height: 1080, BitDepth: 8}, audio}
	if p := Decide(Input{Container: "mpegts", Streams: vc1, AllowExperimental: true, CanConvert: true, CanEncodeVideo: true, Client: carried}); p.Mode == DirectPlay {
		t.Error("VC-1 in a transport stream played as it is")
	}
	mpeg2 := []ma.Stream{{Index: 0, Kind: ma.Video, Codec: "mpeg2video", Profile: "Main", Width: 3840, Height: 2160, BitDepth: 8}, audio}
	if p := Decide(Input{Container: "mpegts", Streams: mpeg2, AllowExperimental: true, CanConvert: true, CanEncodeVideo: true, Client: carried}); p.Mode == DirectPlay {
		t.Error("MPEG-2 2160p played as it is")
	}
}
