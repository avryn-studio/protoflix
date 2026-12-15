package playback

import (
	"testing"

	ma "protoflix/server/internal/mediaanalysis"
)

func TestAudioFilesPlayDirectlyWhereTheClientCan(t *testing.T) {
	audio := func(codec string, ch int) []ma.Stream {
		return []ma.Stream{{Index: 0, Kind: ma.Audio, Codec: codec, Channels: ch, SampleRate: 44100}}
	}
	for _, tc := range []struct {
		profile, container, codec string
		channels                  int
		want                      Mode
	}{
		{"web-chromium@1", "mp3", "mp3", 2, DirectPlay},
		{"web-chromium@1", "flac", "flac", 2, DirectPlay},
		{"web-chromium@1", "ogg", "opus", 2, DirectPlay},
		{"web-chromium@1", "ogg", "vorbis", 2, DirectPlay},
		{"web-chromium@1", "mp4", "aac", 2, DirectPlay},
		{"web-chromium@1", "wav", "pcm_s16le", 2, DirectPlay},
		{"web-firefox@1", "flac", "flac", 2, DirectPlay},
		{"web-safari@1", "mp4", "alac", 2, DirectPlay},
		{"web-safari@1", "flac", "flac", 2, DirectPlay},
		// Rewrapped, every bit kept.
		{"web-chromium@1", "matroska", "flac", 2, Remux},
		{"web-chromium@1", "aac", "aac", 2, Remux},
		// Converted: no browser but Safari reads these.
		{"web-chromium@1", "mp4", "alac", 2, Transcode},
		{"web-chromium@1", "asf", "wmav2", 2, Transcode},
		{"web-chromium@1", "ape", "ape", 2, Transcode},
		{"web-safari@1", "ogg", "vorbis", 2, Transcode},
		{"conservative@1", "flac", "flac", 2, Transcode},
	} {
		in := Input{Container: tc.container, Streams: audio(tc.codec, tc.channels), Client: ClientCaps{Profile: tc.profile},
			AllowExperimental: true, CanConvert: true}
		plan := Decide(in)
		if plan.Mode != tc.want || plan.Blocked != "" {
			t.Errorf("%s %s/%s: %s blocked=%q %+v", tc.profile, tc.container, tc.codec, plan.Mode, plan.Blocked, plan.Reasons)
		}
	}
}

func TestACoverIsNotAVideoTrack(t *testing.T) {
	plan := Decide(Input{Container: "mp3", Client: ClientCaps{Profile: "web-chromium@1"}, AllowExperimental: true, CanConvert: true,
		Streams: []ma.Stream{{Index: 0, Kind: ma.Audio, Codec: "mp3", Channels: 2}, {Index: 1, Kind: ma.Attachment, Codec: "mjpeg"}}})
	if plan.Mode != DirectPlay {
		t.Fatalf("%+v", plan)
	}
}

func TestAVideoFileKeepsItsProfile(t *testing.T) {
	plan := Decide(Input{Container: "ogg", Client: ClientCaps{Profile: "web-chromium@1"}, AllowExperimental: true, CanConvert: true,
		Streams: []ma.Stream{{Index: 0, Kind: ma.Video, Codec: "h264", Profile: "High", Width: 1920, Height: 1080, BitDepth: 8}, {Index: 1, Kind: ma.Audio, Codec: "vorbis", Channels: 2}}})
	if plan.Mode == DirectPlay {
		t.Fatalf("a video in Ogg played directly: %+v", plan)
	}
}

// A browser plays MP3 from an MP4 file, not from the pieces of a converted one:
// the XviD + MP3 AVI of a whole season showed no picture at all in Chrome.
func TestMP3LeavesAConvertedStreamForABrowser(t *testing.T) {
	sound := ma.Stream{Index: 1, Kind: ma.Audio, Codec: "mp3", Channels: 2, SampleRate: 48000, Default: true}
	decide := func(profile, container, video string) *Plan {
		p := Decide(Input{Container: container, Client: ClientCaps{Profile: profile}, AllowExperimental: true, CanConvert: true, CanEncodeVideo: true,
			Streams: []ma.Stream{{Index: 0, Kind: ma.Video, Codec: video, Profile: "High", Level: 40, Width: 608, Height: 336, BitDepth: 8}, sound}})
		return &p
	}
	action := func(p *Plan) string {
		for _, tr := range p.Tracks {
			if tr.Kind == "audio" {
				return tr.Action + " " + tr.OutCodec
			}
		}
		return "none"
	}
	for _, profile := range []string{"web-chromium@1", "web-firefox@1", "web-safari@1", "chromecast@1", "conservative@1"} {
		for _, c := range [][2]string{{"avi", "mpeg4"}, {"matroska", "h264"}} {
			if got := action(decide(profile, c[0], c[1])); got != "transcode aac" {
				t.Errorf("%s, %s in %s: sound %q, want AAC", profile, c[1], c[0], got)
			}
		}
		if got := action(decide(profile, "mp4", "h264")); got != "copy " {
			t.Errorf("%s, MP4 played whole: sound %q, want the file's own", profile, got)
		}
	}
}
