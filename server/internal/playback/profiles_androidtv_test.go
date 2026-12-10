package playback

import (
	"slices"
	"testing"

	ma "protoflix/server/internal/mediaanalysis"
)

func TestAndroidTVPlaysMatroskaAsItIs(t *testing.T) {
	streams := []ma.Stream{
		{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Level: 153, Width: 3840, Height: 2160, BitDepth: 10, HDR: ma.HDR10},
		{Index: 1, Kind: ma.Audio, Codec: "eac3", Channels: 6, Default: true},
	}
	declared := ClientCaps{Profile: "androidtv@1",
		Video: []VideoDecl{{Codec: "h264", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8}},
			{Codec: "hevc", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8, 10}, HDR: []string{"hdr10", "hlg"}}},
		Audio: []AudioDecl{{Codec: "aac", MaxChannels: 6}, {Codec: "eac3", MaxChannels: 6}},
	}
	p := Decide(Input{Container: "matroska", Streams: streams, AllowExperimental: true, CanConvert: true, Client: declared})
	if p.Mode != DirectPlay || p.Delivery.Container != "matroska" {
		t.Fatalf("4K HDR10 E-AC-3 in Matroska should play as it is: mode %s, delivery %+v, reasons %v", p.Mode, p.Delivery, codes(p))
	}

	// A set that does not declare E-AC-3 gets its audio converted, the picture untouched.
	declared.Audio = []AudioDecl{{Codec: "aac", MaxChannels: 6}}
	p = Decide(Input{Container: "matroska", Streams: streams, AllowExperimental: true, CanConvert: true, Client: declared})
	if p.Mode == DirectPlay {
		t.Fatalf("undeclared audio played as it is: %v", codes(p))
	}
	for _, track := range p.Tracks {
		if track.Kind == "video" && track.Action != "copy" {
			t.Fatalf("the picture was converted for an audio reason: %+v", track)
		}
	}
}

func TestAndroidTVNarrowsToWhatTheSetDecodes(t *testing.T) {
	streams := []ma.Stream{
		{Index: 0, Kind: ma.Video, Codec: "av1", Profile: "Main", Width: 1920, Height: 1080, BitDepth: 8, HDR: ma.SDR},
		{Index: 1, Kind: ma.Audio, Codec: "aac", Channels: 2, Default: true},
	}
	caps := ClientCaps{Profile: "androidtv@1", Video: []VideoDecl{{Codec: "h264", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8}}},
		Audio: []AudioDecl{{Codec: "aac", MaxChannels: 2}}}
	p := Decide(Input{Container: "matroska", Streams: streams, AllowExperimental: true, CanConvert: true, Client: caps})
	if p.Mode != Transcode {
		t.Fatalf("AV1 on a set that only declares H.264: mode %s", p.Mode)
	}
}

func TestAndroidTVChoosesItsAudioTrackInTheFile(t *testing.T) {
	second := 2
	streams := []ma.Stream{
		{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Level: 153, Width: 3840, Height: 2160, BitDepth: 10, HDR: ma.HDR10},
		{Index: 1, Kind: ma.Audio, Codec: "ac3", Channels: 6, Default: true},
		{Index: 2, Kind: ma.Audio, Codec: "eac3", Channels: 6},
	}
	caps := ClientCaps{Profile: "androidtv@1",
		Video: []VideoDecl{{Codec: "hevc", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8, 10}, HDR: []string{"hdr10"}}},
		Audio: []AudioDecl{{Codec: "ac3", MaxChannels: 6}, {Codec: "eac3", MaxChannels: 6}},
	}
	p := Decide(Input{Container: "matroska", Streams: streams, Audio: &second, AllowExperimental: true, CanConvert: true, Client: caps})
	if p.Mode != DirectPlay || p.Audio == nil || *p.Audio != 2 {
		t.Fatalf("second audio track on a native player: mode %s, audio %v, reasons %v", p.Mode, p.Audio, codes(p))
	}
	// A browser cannot: the server has to select the track.
	web := Decide(Input{Container: "mp4", Streams: streams, Audio: &second, AllowExperimental: true, CanConvert: true, Client: ClientCaps{Profile: "web-safari@1"}})
	if web.Mode == DirectPlay {
		t.Fatalf("a browser was given a file whose default track is not the chosen one")
	}
}

func TestAndroidTVDolbyVisionWithoutAnHDR10BaseIsNotSentAsIs(t *testing.T) {
	streams := []ma.Stream{
		{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Level: 153, Width: 3840, Height: 2160, BitDepth: 10, HDR: ma.DolbyVision, DVProfile: 5},
		{Index: 1, Kind: ma.Audio, Codec: "eac3", Channels: 6, Default: true},
	}
	caps := ClientCaps{Profile: "androidtv@1",
		Video: []VideoDecl{{Codec: "h264", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8}},
			{Codec: "hevc", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8, 10}, HDR: []string{"hdr10", "hlg"}}},
		Audio: []AudioDecl{{Codec: "eac3", MaxChannels: 6}},
	}
	p := Decide(Input{Container: "matroska", Streams: streams, AllowExperimental: true, CanConvert: true, Client: caps})
	if p.Mode == DirectPlay {
		t.Fatalf("Dolby Vision profile 5 on a set without Dolby Vision would show wrong colours: %v", codes(p))
	}
}

// An XviD AVI is remuxed for the phone, not sent as it is: Media3's
// AviExtractor dates its pictures in decoding order, the B-frames out of place
// (Lost S03E02 on the TV, 2026-12-08). The picture and the MP3 are copied into
// fMP4, where FFmpeg restores their times; in Matroska it plays as it is.
//
// The TV converts it instead: with the right times its Realtek decoder throws
// the B-frames away, two pictures in three (Lost S03E15, 2026-12-10). A Simple
// Profile MPEG-4, without B-frames, still goes to the TV unconverted.
func TestAndroidRemuxesOrConvertsMPEG4FromAVI(t *testing.T) {
	xvid := []ma.Stream{
		{Index: 0, Kind: ma.Video, Codec: "mpeg4", Profile: "Advanced Simple Profile", Width: 608, Height: 336, BitDepth: 8, FrameRate: "25/1"},
		{Index: 1, Kind: ma.Audio, Codec: "mp3", Channels: 2, SampleRate: 48000, Default: true},
	}
	caps := func(profile string) ClientCaps {
		return ClientCaps{Profile: profile,
			Video: []VideoDecl{{Codec: "h264", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8}},
				{Codec: "mpeg4", MaxWidth: 1920, MaxHeight: 1088, BitDepths: []int{8}}},
			Audio: []AudioDecl{{Codec: "aac", MaxChannels: 6}, {Codec: "mp3", MaxChannels: 2}},
		}
	}
	decide := func(profile, container string, streams []ma.Stream) Plan {
		return Decide(Input{Container: container, Streams: streams, AllowExperimental: true, CanConvert: true, CanEncodeVideo: true, Client: caps(profile)})
	}

	p := decide("android-mobile@1", "avi", xvid)
	if p.Mode != Remux || p.Delivery.Protocol != "hls_fmp4" || !slices.ContainsFunc(p.Reasons, func(r Reason) bool { return r.Code == "container_unsupported" }) {
		t.Fatalf("phone, XviD in AVI: mode %s, delivery %+v, reasons %v", p.Mode, p.Delivery, codes(p))
	}
	for _, track := range p.Tracks {
		if track.Action != "copy" {
			t.Fatalf("phone, XviD in AVI: a track is converted, not copied: %+v", track)
		}
	}
	if p := decide("android-mobile@1", "matroska", xvid); p.Mode != DirectPlay {
		t.Fatalf("phone, XviD in Matroska: mode %s, reasons %v", p.Mode, codes(p))
	}

	for _, container := range []string{"avi", "matroska"} {
		p := decide("androidtv@1", container, xvid)
		if p.Mode == DirectPlay || p.Mode == Remux {
			t.Fatalf("TV, XviD in %s: mode %s, its B-frames would be dropped", container, p.Mode)
		}
		for _, track := range p.Tracks {
			if track.Kind == "video" && track.Action == "copy" {
				t.Fatalf("TV, XviD in %s: the picture is copied: %+v", container, track)
			}
		}
	}
	simple := slices.Clone(xvid)
	simple[0].Profile = "Simple Profile"
	if p := decide("androidtv@1", "matroska", simple); p.Mode != DirectPlay {
		t.Fatalf("TV, Simple Profile MPEG-4 in Matroska: mode %s, reasons %v", p.Mode, codes(p))
	}
}
