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
