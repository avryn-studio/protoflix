package playback

import (
	"testing"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/transcoding"
)

// The client's limit holds picture and sound together: on a link measured at
// 2.9 Mb/s, a 720p with 5.1 converted to AAC stalled at its start when only
// the picture was kept under 90 % (the Pixel, 2026-11-27).
func TestTheLimitCountsTheSound(t *testing.T) {
	const limit = 2856812
	for _, audio := range []ma.Stream{
		{Index: 1, Kind: ma.Audio, Codec: "eac3", Channels: 6, Default: true},                                // converted to AAC
		{Index: 1, Kind: ma.Audio, Codec: "aac", Profile: "LC", Channels: 2, Default: true},                  // copied, rate unknown
		{Index: 1, Kind: ma.Audio, Codec: "aac", Profile: "LC", Channels: 2, Default: true, BitRate: 128000}, // copied, known
	} {
		p := Decide(Input{Container: "matroska", AllowExperimental: true, CanConvert: true, CanEncodeVideo: true,
			Streams: []ma.Stream{{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 2160, BitDepth: 10, BitRate: 40e6, HDR: ma.SDR}, audio},
			Client:  ClientCaps{Profile: "web-chromium@1", MaxBitrate: limit}})
		var picture, sound int64
		for _, tr := range p.Tracks {
			switch {
			case tr.Kind == "video" && tr.Action == "transcode":
				picture = tr.OutBitrate
			case tr.Kind == "audio" && tr.Action == "transcode":
				sound = tr.OutBitrate
			case tr.Kind == "audio" && audio.BitRate > 0:
				sound = audio.BitRate
			case tr.Kind == "audio":
				sound = transcoding.AACBitrate(audio.Channels)
			}
		}
		if picture == 0 || picture+sound > limit*9/10 {
			t.Errorf("%s %d ch: picture %d + sound %d over %d", audio.Codec, audio.Channels, picture, sound, limit*9/10)
		}
		// The client is told the whole stream's bitrate, and what goes out.
		if o := p.Output; o == nil || o.BitrateBps != picture+sound || o.VideoCodec != "h264" || o.Height == 0 || o.AudioCodec != "aac" {
			t.Errorf("%s %d ch: output %+v, want %d b/s", audio.Codec, audio.Channels, o, picture+sound)
		}
	}
}

// A 5.1 converted to AAC on a tight link gets the former 384 kb/s, so the
// picture keeps its share; without a limit, 640 kb/s.
func TestTheSoundRateFollowsTheLink(t *testing.T) {
	for _, c := range []struct {
		limit, sound int64
	}{{3_000_000, 384000}, {0, 640000}, {8_000_000, 640000}} {
		p := Decide(Input{Container: "matroska", AllowExperimental: true, CanConvert: true, CanEncodeVideo: true,
			Streams: []ma.Stream{{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 2160, BitDepth: 10, BitRate: 40e6, HDR: ma.SDR},
				{Index: 1, Kind: ma.Audio, Codec: "eac3", Channels: 6, Default: true}},
			Client: ClientCaps{Profile: "web-chromium@1", MaxBitrate: c.limit}})
		var picture, sound int64
		for _, tr := range p.Tracks {
			switch {
			case tr.Kind == "video" && tr.Action == "transcode":
				picture = tr.OutBitrate
			case tr.Kind == "audio" && tr.Action == "transcode" && tr.OutChannels == 6:
				sound = tr.OutBitrate
			}
		}
		if sound != c.sound {
			t.Errorf("limit %d: sound %d, want %d (plan %+v)", c.limit, sound, c.sound, p.Tracks)
		}
		if c.limit > 0 && (picture == 0 || picture != c.limit*9/10-sound) {
			t.Errorf("limit %d: picture %d, want the rest %d", c.limit, picture, c.limit*9/10-sound)
		}
		if spec := specOf(p, "/root", "film.mkv", 0); spec.AudioBitrate != c.sound {
			t.Errorf("limit %d: spec carries %d b/s of sound, want %d", c.limit, spec.AudioBitrate, c.sound)
		}
	}
}
