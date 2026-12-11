package playback

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/transcoding"
)

func h264(w, h int) ma.Stream {
	return ma.Stream{Index: 0, Kind: ma.Video, Codec: "h264", Profile: "High", Level: 40, Width: w, Height: h, BitDepth: 8, HDR: ma.SDR}
}

func aac(ch int) ma.Stream {
	return ma.Stream{Index: 1, Kind: ma.Audio, Codec: "aac", Profile: "LC", Channels: ch, Default: true}
}

func TestDecideSubtitles(t *testing.T) {
	i := func(v int) *int { return &v }
	streams := []ma.Stream{h264(1920, 1080), aac(2),
		{Index: 2, Kind: ma.Subtitle, Codec: "subrip", SubtitleFormat: "text", Language: "fre", Forced: true},
		{Index: 3, Kind: ma.Subtitle, Codec: "ass", SubtitleFormat: "text"},
		{Index: 4, Kind: ma.Subtitle, Codec: "webvtt", SubtitleFormat: "text"},
		{Index: 5, Kind: ma.Subtitle, Codec: "hdmv_pgs_subtitle", SubtitleFormat: "bitmap"},
		{Index: 6, Kind: ma.Subtitle, Codec: "dvb_teletext", SubtitleFormat: "text"}}
	for _, c := range []struct {
		name     string
		chosen   *int
		can      bool
		delivery string
		reasons  []string
		offered  int
	}{
		{"nothing chosen: tracks offered", nil, true, "none", []string{}, 3},
		{"srt", i(2), true, "sidecar_webvtt", []string{"subtitle_converted"}, 3},
		{"ass loses its style", i(3), true, "sidecar_webvtt", []string{"subtitle_style_lost"}, 3},
		{"webvtt as it is", i(4), true, "sidecar_webvtt", []string{}, 3},
		{"bitmap without an encoder", i(5), true, "none", []string{"subtitle_burn_in_unavailable"}, 3},
		{"text FFmpeg cannot convert", i(6), true, "none", []string{"subtitle_not_yet_supported"}, 3},
		{"no ffmpeg", i(2), false, "none", []string{"subtitle_not_yet_supported"}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := Decide(Input{Container: "mp4", Streams: streams, Subtitle: c.chosen, CanExtractSubtitles: c.can, CanConvert: c.can,
				AllowExperimental: true, Client: ClientCaps{Profile: "web-chromium@1"}})
			if p.Mode != DirectPlay {
				t.Fatalf("a subtitle changed the picture: %s", p.Mode)
			}
			if p.Subtitles != c.delivery || !slices.Equal(codes(p), c.reasons) || len(p.TextSubtitles) != c.offered {
				t.Fatalf("delivery %s, reasons %v, offered %+v", p.Subtitles, codes(p), p.TextSubtitles)
			}
		})
	}
}

func TestDecideHardware(t *testing.T) {
	hw := transcoding.Hardware{Name: "gs101", Encoder: "h264_v4l2m2m", ToneMap: true, MaxHeight: 1080, MaxReduction: 4,
		Decodes: func(s transcoding.Source) bool { return s.Codec == "hevc" }}
	input := func(v ma.Stream, h transcoding.Hardware) Input {
		return Input{Container: "matroska", Streams: []ma.Stream{v, aac(2)}, CanConvert: true, CanEncodeVideo: true, Hardware: h,
			AllowExperimental: true, Client: ClientCaps{Profile: "web-chromium@1"}}
	}
	video := func(p Plan) Track {
		for _, tr := range p.Tracks {
			if tr.Kind == "video" {
				return tr
			}
		}
		t.Fatalf("no video: %+v", p)
		return Track{}
	}
	hdr10 := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 1604, BitDepth: 10, HDR: ma.HDR10, ColorTransfer: "smpte2084"}
	// HDR10 plays: tones mapped, at 1080p, on the hardware.
	p := Decide(input(hdr10, hw))
	v := video(p)
	if !p.Executable() || p.Mode != Transcode || !v.ToneMap || !v.HWDecode || v.Encoder != "h264_v4l2m2m" || v.OutWidth != 1920 || v.OutHeight != 802 ||
		!slices.Contains(codes(p), "hdr_tone_mapped") {
		t.Fatalf("hdr10: %+v", p)
	}
	// Dolby Vision over HDR10, yes; profile 5 and HLG, no.
	dv8 := hdr10
	dv8.HDR, dv8.DVProfile = ma.DolbyVision, 8
	if q := Decide(input(dv8, hw)); !q.Executable() || !video(q).ToneMap {
		t.Fatalf("dv8: %+v", q)
	}
	dv5 := dv8
	dv5.DVProfile, dv5.ColorTransfer = 5, ""
	hlg := hdr10
	hlg.HDR, hlg.ColorTransfer = ma.HLG, "arib-std-b67"
	// The processor takes over what the hardware cannot, or on a server without any.
	soft := hw
	soft.SoftToneMap = true
	onlySoft := transcoding.Hardware{SoftToneMap: true}
	for name, c := range map[string]struct {
		s ma.Stream
		h transcoding.Hardware
	}{"hlg": {hlg, soft}, "hdr10 without hardware": {hdr10, onlySoft}, "hlg without hardware": {hlg, onlySoft}, "dv8 without hardware": {dv8, onlySoft}} {
		q := Decide(input(c.s, c.h))
		if tr := video(q); !q.Executable() || !tr.ToneMap || !tr.ToneMapSoftware || tr.HWDecode {
			t.Fatalf("%s: %+v, %+v", name, q, tr)
		}
	}
	// The hardware stays first when it can.
	if tr := video(Decide(input(hdr10, soft))); !tr.ToneMap || tr.ToneMapSoftware || !tr.HWDecode {
		t.Fatalf("hardware passed over: %+v", tr)
	}
	// ProtoFlix's own FFmpeg: its tone filter for HDR10 on the processor, with
	// the film's peak when known; HLG keeps the chain unless the filter maps it.
	pf := onlySoft
	pf.ToneFilter, pf.ToneTable = true, true
	peaked := hdr10
	peaked.HDRPeakNits = 1000
	if tr := video(Decide(input(peaked, pf))); !tr.ToneFilter || tr.TonePeakNits != 1000 || !tr.ToneMapSoftware {
		t.Fatalf("tone filter: %+v", tr)
	}
	// HEVC with WPP decoded on the processor: by rows of one picture; on the
	// hardware, as before.
	wpp := peaked
	wpp.WPP = true
	if tr := video(Decide(input(wpp, pf))); !tr.SliceThreads || tr.HWDecode {
		t.Fatalf("WPP on the processor: %+v", tr)
	}
	if tr := video(Decide(input(peaked, pf))); tr.SliceThreads {
		t.Fatalf("without WPP: %+v", tr)
	}
	wppHW := hdr10
	wppHW.WPP = true
	if tr := video(Decide(input(wppHW, soft))); !tr.HWDecode || tr.SliceThreads {
		t.Fatalf("WPP on the hardware: %+v", tr)
	}
	if tr := video(Decide(input(hlg, pf))); tr.ToneFilter || !tr.ToneMapSoftware {
		t.Fatalf("hlg by the tone filter: %+v", tr)
	}
	pf.ToneFilterDynamic = true
	if tr := video(Decide(input(peaked, pf))); !tr.ToneDynamic || tr.TonePeakNits != 1000 {
		t.Fatalf("scene peak: %+v", tr)
	}
	pf.ToneFilterHLG = true
	if tr := video(Decide(input(hlg, pf))); !tr.ToneFilter || !tr.ToneHLG || tr.TonePeakNits != 0 || !tr.ToneMapSoftware {
		t.Fatalf("hlg, filter that maps it: %+v", tr)
	}
	// Dolby Vision profile 5: only by a filter that reshapes it.
	dv5p := hdr10
	dv5p.HDR, dv5p.DVProfile, dv5p.ColorTransfer = ma.DolbyVision, 5, ""
	if q := Decide(input(dv5p, pf)); q.Blocked != "hdr_tonemap_unavailable" {
		t.Fatalf("dv5 without reshaping: %+v", q)
	}
	pf.ToneFilterDoVi = true
	if q := Decide(input(dv5p, pf)); !q.Executable() || !video(q).ToneDoVi || !video(q).ToneFilter || !video(q).ToneMapSoftware || video(q).TonePeakNits != 0 {
		t.Fatalf("dv5 reshaped: %+v", q)
	}
	pq5 := dv5p
	pq5.ColorTransfer = "smpte2084" // tagged PQ: still reshaped, not read as HDR10
	if tr := video(Decide(input(pq5, pf))); !tr.ToneDoVi {
		t.Fatalf("dv5 tagged pq: %+v", tr)
	}
	if tr := video(Decide(input(hlg, pf))); tr.ToneDynamic {
		t.Fatalf("scene peak on hlg: %+v", tr)
	}
	if tr := video(Decide(input(peaked, pf))); tr.ToneHLG {
		t.Fatalf("hdr10 taken for hlg: %+v", tr)
	}
	// Intel's VAAPI maps only a film that states its mastering display.
	intel := soft
	intel.ToneMapNeedsMastering = true
	if tr := video(Decide(input(hdr10, intel))); !tr.ToneMap || !tr.ToneMapSoftware {
		t.Fatalf("no mastering data, on the card: %+v", tr)
	}
	stated := hdr10
	stated.HDRPeakNits = 1000
	if tr := video(Decide(input(stated, intel))); !tr.ToneMap || tr.ToneMapSoftware || !tr.HWDecode {
		t.Fatalf("mastering data, not on the card: %+v", tr)
	}
	// Nothing maps Dolby Vision without its base layer.
	if q := Decide(input(dv5, soft)); q.Blocked != "hdr_tonemap_unavailable" {
		t.Fatalf("dv5: %+v", q)
	}
	for name, s := range map[string]ma.Stream{"dv5": dv5, "hlg": hlg} {
		if q := Decide(input(s, hw)); q.Blocked != "hdr_tonemap_unavailable" {
			t.Fatalf("%s: %+v", name, q)
		}
	}
	// HDR the hardware cannot decode; no tone mapping found; software only.
	noDecode := hw
	noDecode.Decodes = func(transcoding.Source) bool { return false }
	noTone := hw
	noTone.ToneMap = false
	for name, h := range map[string]transcoding.Hardware{"no decoder": noDecode, "no tone map": noTone, "software": {}} {
		if q := Decide(input(hdr10, h)); q.Blocked != "hdr_tonemap_unavailable" {
			t.Fatalf("%s: %+v", name, q)
		}
	}
	// SDR 4K: the hardware holds it to 1080p, software does not.
	sdr := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main", Width: 3840, Height: 2160, BitDepth: 8, HDR: ma.SDR}
	if v := video(Decide(input(sdr, hw))); v.OutHeight != 1080 || v.ToneMap || !v.HWDecode {
		t.Fatalf("sdr: %+v", v)
	}
	if v := video(Decide(input(sdr, transcoding.Hardware{}))); v.OutHeight != 2160 || v.Encoder != "libx264" {
		t.Fatalf("software: %+v", v)
	}
	// Past a quarter per axis, the blitter would fall back to software.
	low := input(sdr, hw)
	low.MaxHeight, low.MaxHeightSource = 480, "quality"
	if v := video(Decide(low)); v.OutWidth != 960 || v.OutHeight != 540 {
		t.Fatalf("480p from 4K: %+v", v)
	}
	// A bitmap subtitle burns into HDR when tones can be mapped.
	sub := 2
	in := input(hdr10, hw)
	in.Streams = append(in.Streams, ma.Stream{Index: 2, Kind: ma.Subtitle, Codec: "hdmv_pgs_subtitle", SubtitleFormat: "bitmap"})
	in.Subtitle = &sub
	if q := Decide(in); q.Subtitles != "burn_in" || !q.Executable() {
		t.Fatalf("burn on hdr: %+v", q)
	}
}

func TestDecideBurnIn(t *testing.T) {
	sub := 2
	pgs := ma.Stream{Index: 2, Kind: ma.Subtitle, Codec: "hdmv_pgs_subtitle", SubtitleFormat: "bitmap"}
	text := ma.Stream{Index: 3, Kind: ma.Subtitle, Codec: "subrip", SubtitleFormat: "text"}
	input := func(v ma.Stream) Input {
		return Input{Container: "mp4", Streams: []ma.Stream{v, aac(2), pgs, text}, Subtitle: &sub, CanConvert: true, CanEncodeVideo: true,
			CanExtractSubtitles: true, AllowExperimental: true, Client: ClientCaps{Profile: "web-chromium@1"}}
	}
	p := Decide(input(h264(1920, 800)))
	if p.Mode != Transcode || p.Subtitles != "burn_in" || !p.Executable() || p.Partial || !slices.Contains(codes(p), "subtitle_burn_in_required") {
		t.Fatalf("plan: %+v", p)
	}
	var video, subtitle Track
	for _, tr := range p.Tracks {
		switch tr.Kind {
		case "video":
			video = tr
		case "subtitle":
			subtitle = tr
		}
	}
	if video.Action != "transcode" || video.OutCodec != "h264" || video.OutWidth != 1920 || video.OutHeight != 800 || subtitle.Action != "burn_in" || subtitle.Stream != 2 {
		t.Fatalf("tracks: %+v", p.Tracks)
	}
	if len(p.TextSubtitles) != 1 || p.TextSubtitles[0].Stream != 3 {
		t.Fatalf("text tracks stay offered: %+v", p.TextSubtitles)
	}
	// No bitmap asked: no encode.
	in := input(h264(1920, 800))
	in.Subtitle = nil
	if q := Decide(in); q.Mode != DirectPlay || q.Subtitles != "none" {
		t.Fatalf("not asked: %+v", q)
	}
	// Plays without it rather than not at all, and says why.
	for name, in := range map[string]Input{
		"hdr_video":  input(ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 2160, BitDepth: 10, HDR: ma.HDR10}),
		"no_encoder": func() Input { i := input(h264(1920, 800)); i.CanEncodeVideo = false; return i }(),
	} {
		q := Decide(in)
		if q.Subtitles != "none" || !slices.Contains(codes(q), "subtitle_burn_in_unavailable") || slices.Contains(codes(q), "subtitle_burn_in_required") {
			t.Fatalf("%s: %+v", name, q)
		}
		found := false
		for _, r := range q.Reasons {
			if r.Code == "subtitle_burn_in_unavailable" && r.Params["cause"] == name {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: cause missing in %+v", name, q.Reasons)
		}
	}
	if q := Decide(input(ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 2160, BitDepth: 10, HDR: ma.HDR10})); !q.Executable() && q.Blocked != "hdr_tonemap_unavailable" {
		t.Fatalf("hdr: %+v", q)
	}
}

func TestDecideExternalSubtitlesNeedNoEngine(t *testing.T) {
	ext := 123456
	streams := []ma.Stream{h264(1920, 1080), aac(2),
		{Index: 2, Kind: ma.Subtitle, Codec: "subrip", SubtitleFormat: "text"},
		{Index: ext, Kind: ma.Subtitle, Codec: "subrip", SubtitleFormat: "text", Language: "fre"}}
	p := Decide(Input{Container: "mp4", Streams: streams, Subtitle: &ext, ExternalSubtitles: map[int]string{ext: "films/Film.fr.srt"},
		AllowExperimental: true, Client: ClientCaps{Profile: "web-chromium@1"}})
	if p.Mode != DirectPlay || p.Subtitles != "sidecar_webvtt" || !slices.Equal(codes(p), []string{"subtitle_converted"}) {
		t.Fatalf("plan: %+v", p)
	}
	// Without FFmpeg, only the file beside the film is offered.
	if len(p.TextSubtitles) != 1 || p.TextSubtitles[0].Stream != ext || p.TextSubtitles[0].External != "films/Film.fr.srt" {
		t.Fatalf("offered: %+v", p.TextSubtitles)
	}
	for _, tr := range p.Tracks {
		if tr.Kind == "subtitle" && tr.Action != "convert" {
			t.Fatalf("track: %+v", tr)
		}
	}
}

func codes(p Plan) []string {
	var out []string
	for _, r := range p.Reasons {
		out = append(out, r.Code)
	}
	return out
}

func TestDecisionTable(t *testing.T) {
	sub, second, firstAudio := 2, 2, 1
	for _, c := range []struct {
		name  string
		in    Input
		mode  Mode
		codes []string
	}{
		{"mp4 h264 aac on chromium", Input{Container: "mp4", Streams: []ma.Stream{h264(1920, 1080), aac(2)},
			Client: ClientCaps{Profile: "web-chromium@1"}}, DirectPlay, nil},
		{"alias web-chrome", Input{Container: "mp4", Streams: []ma.Stream{h264(1920, 1080), aac(2)},
			Client: ClientCaps{Profile: "web-chrome@1"}}, DirectPlay, nil},
		{"mkv: same tracks, other container", Input{Container: "matroska", Streams: []ma.Stream{h264(1920, 1080), aac(2)},
			Client: ClientCaps{Profile: "web-chromium@1"}}, Remux, []string{"container_unsupported"}},
		{"unknown profile falls back", Input{Container: "mp4", Streams: []ma.Stream{h264(1920, 1080), aac(2)},
			Client: ClientCaps{Profile: "smart-tv@9"}}, DirectPlay, []string{"client_profile_fallback"}},
		{"conservative: 4K h264 too big", Input{Container: "mp4", Streams: []ma.Stream{h264(3840, 2160), aac(2)},
			Client: ClientCaps{Profile: "conservative@1"}}, Transcode, []string{"video_resolution_exceeds_limit"}},
		{"hevc hdr10 on chromium", Input{Container: "mp4", Streams: []ma.Stream{{Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 2160, BitDepth: 10, HDR: ma.HDR10}, aac(2)},
			Client: ClientCaps{Profile: "web-chromium@1"}}, Transcode, []string{"video_codec_unsupported", "hdr_tonemap_unavailable"}},
		{"hevc hdr10 on safari", Input{Container: "mp4", Streams: []ma.Stream{{Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Level: 150, Width: 3840, Height: 2160, BitDepth: 10, HDR: ma.HDR10}, aac(2)},
			Client: ClientCaps{Profile: "web-safari@1"}}, DirectPlay, nil},
		{"dolby vision on safari", Input{Container: "mp4", Streams: []ma.Stream{{Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 2160, BitDepth: 10, HDR: ma.DolbyVision, DVProfile: 5}, aac(2)},
			Client: ClientCaps{Profile: "web-safari@1"}}, Transcode, []string{"hdr_unsupported", "hdr_tonemap_unavailable"}},
		{"truehd atmos: audio only", Input{Container: "mp4", Streams: []ma.Stream{h264(1920, 1080), {Index: 1, Kind: ma.Audio, Codec: "truehd", Profile: "Dolby TrueHD + Dolby Atmos", Channels: 8}},
			Client: ClientCaps{Profile: "web-chromium@1"}}, Transcode, []string{"audio_codec_unsupported", "audio_object_metadata_dropped"}},
		{"8 channels aac on chromium", Input{Container: "mp4", Streams: []ma.Stream{h264(1920, 1080), aac(8)},
			Client: ClientCaps{Profile: "web-chromium@1"}}, Transcode, []string{"audio_channels_unsupported"}},
		{"several violations, all reported", Input{Container: "mp4", Streams: []ma.Stream{{Kind: ma.Video, Codec: "h264", Profile: "High 10", Level: 51, Width: 3840, Height: 2160, BitDepth: 10}, aac(2)},
			Client: ClientCaps{Profile: "conservative@1"}}, Transcode, []string{"video_profile_unsupported", "video_resolution_exceeds_limit"}},
		{"quality chosen by the user", Input{Container: "mp4", Streams: []ma.Stream{h264(1920, 1080), aac(2)}, MaxHeight: 720, MaxHeightSource: "quality",
			Client: ClientCaps{Profile: "web-chromium@1"}}, Transcode, []string{"user_requested_quality"}},
		{"remote policy limit", Input{Container: "mp4", Streams: []ma.Stream{h264(1920, 1080), aac(2)}, MaxHeight: 720, MaxHeightSource: "policy",
			Client: ClientCaps{Profile: "web-chromium@1"}}, Transcode, []string{"user_policy_limit"}},
		{"scope film is still 1080p", Input{Container: "mp4", Streams: []ma.Stream{h264(1920, 800), aac(2)}, MaxHeight: 1080, MaxHeightSource: "quality",
			Client: ClientCaps{Profile: "web-chromium@1"}}, DirectPlay, nil},
		{"declared bitrate cap", Input{Container: "mp4", BitRate: 20e6, Streams: []ma.Stream{h264(1920, 1080), aac(2)},
			Client: ClientCaps{Profile: "web-chromium@1", MaxBitrate: 8e6}}, Transcode, []string{"bitrate_exceeds_limit"}},
		{"declaration removes h264", Input{Container: "mp4", Streams: []ma.Stream{h264(1920, 1080), aac(2)},
			Client: ClientCaps{Profile: "web-chromium@1", Video: []VideoDecl{{Codec: "av1"}}}}, Transcode, []string{"video_codec_unsupported"}},
		{"another audio track needs the server", Input{Container: "mp4", Audio: &second,
			Streams: []ma.Stream{h264(1920, 1080), aac(2), {Index: 2, Kind: ma.Audio, Codec: "aac", Channels: 2}},
			Client:  ClientCaps{Profile: "web-chromium@1"}}, Remux, []string{"audio_track_selection", "container_unsupported"}},
		{"the default track chosen stays direct", Input{Container: "mp4", Audio: &firstAudio,
			Streams: []ma.Stream{h264(1920, 1080), aac(2), {Index: 2, Kind: ma.Audio, Codec: "aac", Channels: 2}},
			Client:  ClientCaps{Profile: "web-chromium@1"}}, DirectPlay, nil},
		{"mkv with ac3 on chromium: audio only", Input{Container: "matroska", Streams: []ma.Stream{h264(1920, 1080), {Index: 1, Kind: ma.Audio, Codec: "ac3", Channels: 6}},
			Client: ClientCaps{Profile: "web-chromium@1"}}, Transcode, []string{"audio_codec_unsupported"}},
		{"vorbis cannot be copied into fMP4", Input{Container: "matroska", Streams: []ma.Stream{h264(1920, 1080), {Index: 1, Kind: ma.Audio, Codec: "vorbis", Channels: 2}},
			Client: ClientCaps{Profile: "web-chromium@1"}}, Transcode, []string{"audio_codec_unsupported"}},
		{"interlaced recording", Input{Container: "mp4", Streams: []ma.Stream{{Kind: ma.Video, Codec: "h264", Profile: "High", Level: 40, Width: 1920, Height: 1080, BitDepth: 8, HDR: ma.SDR, Interlaced: true}, aac(2)},
			Client: ClientCaps{Profile: "web-chromium@1"}}, Transcode, []string{"video_interlaced"}},
		{"subtitle chosen: picture and sound still direct", Input{Container: "mp4", Subtitle: &sub,
			Streams: []ma.Stream{h264(1920, 1080), aac(2), {Index: 2, Kind: ma.Subtitle, Codec: "mov_text", SubtitleFormat: "text"}},
			Client:  ClientCaps{Profile: "web-chromium@1"}}, DirectPlay, []string{"subtitle_not_yet_supported"}},
	} {
		c.in.AllowExperimental = true
		p := Decide(c.in)
		if p.Mode != c.mode || !slices.Equal(codes(p), c.codes) {
			t.Errorf("%s: mode %s %v, want %s %v", c.name, p.Mode, codes(p), c.mode, c.codes)
		}
	}
}

func TestExperimentalRulesNeedConsent(t *testing.T) {
	in := Input{Container: "mp4", Streams: []ma.Stream{h264(1920, 1080), aac(2)}, Client: ClientCaps{Profile: "web-chromium@1"}}
	if p := Decide(in); p.Mode == DirectPlay {
		t.Fatal("untested rules used without the admin's consent")
	}
	in.AllowExperimental = true
	if p := Decide(in); p.Mode != DirectPlay || p.Support != Experimental {
		t.Fatalf("plan = %+v", p)
	}
}

// Properties over random inputs (§10).
func TestPlanProperties(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 7))
	codecs := []string{"h264", "hevc", "vp9", "av1", "mpeg2video"}
	acodecs := []string{"aac", "ac3", "eac3", "truehd", "opus", "dts"}
	conts := []string{"mp4", "matroska", "webm", "mpegts"}
	profs := []string{"web-chromium@1", "web-firefox@1", "web-safari@1", "conservative@1", "nope@1"}
	for i := 0; i < 3000; i++ {
		in := Input{Container: conts[rng.IntN(len(conts))], BitRate: int64(rng.IntN(60e6)), AllowExperimental: rng.IntN(4) > 0,
			Streams: []ma.Stream{
				{Index: 0, Kind: ma.Video, Codec: codecs[rng.IntN(len(codecs))], Profile: []string{"High", "Main", "Main 10", "Profile 0"}[rng.IntN(4)],
					Level: rng.IntN(160), Width: []int{1280, 1920, 3840}[rng.IntN(3)], Height: []int{720, 1080, 2160}[rng.IntN(3)],
					BitDepth: []int{8, 10}[rng.IntN(2)], HDR: []ma.HDR{ma.SDR, ma.HDR10, ma.HLG, ma.DolbyVision}[rng.IntN(4)]},
				{Index: 1, Kind: ma.Audio, Codec: acodecs[rng.IntN(len(acodecs))], Channels: []int{2, 6, 8}[rng.IntN(3)]},
			},
			Client: ClientCaps{Profile: profs[rng.IntN(len(profs))]}}
		if rng.IntN(2) == 0 {
			in.Client.MaxBitrate = int64(rng.IntN(40e6))
		}
		p := Decide(in)
		if !reflect.DeepEqual(p, Decide(in)) {
			t.Fatalf("not deterministic: %+v", in)
		}
		copies := true
		for _, tr := range p.Tracks {
			if tr.Kind != "subtitle" && tr.Action != "copy" {
				copies = false
			}
		}
		if p.Mode == DirectPlay && !copies {
			t.Fatalf("direct play with a non-copy track: %+v", p)
		}
		if p.Blocked == "" && !p.Executable() {
			t.Fatalf("not blocked yet not executable: %+v", p)
		}
		if p.Mode != DirectPlay && len(p.Reasons) == 0 {
			t.Fatalf("%s without a reason: %+v", p.Mode, p)
		}
		// A declaration can only narrow, except a decoder a client has proved
		// (TestAClientThatProvedItsDecoderKeepsTheOriginal): adding one never
		// turns a non-direct plan into Direct Play.
		if _, proven := provenCodecs[in.Streams[0].Codec]; proven {
			continue
		}
		in2 := in
		in2.Client.Video = []VideoDecl{{Codec: in.Streams[0].Codec, MaxWidth: 99999, MaxHeight: 99999, BitDepths: []int{8, 10, 12}, HDR: []string{"hdr10", "hlg", "dolby_vision"}}}
		in2.Client.Audio = []AudioDecl{{Codec: in.Streams[1].Codec, MaxChannels: 16}}
		in2.Client.Containers = []string{"mp4", "matroska", "webm", "mpegts"}
		if p.Mode != DirectPlay && Decide(in2).Mode == DirectPlay {
			t.Fatalf("a declaration widened the profile: %+v → %+v", in, Decide(in2))
		}
	}
}

func TestAudioOutputAndExecutable(t *testing.T) {
	p := Decide(Input{Container: "matroska", AllowExperimental: true, CanConvert: true, Client: ClientCaps{Profile: "web-chromium@1"},
		Streams: []ma.Stream{h264(1920, 1080), {Index: 1, Kind: ma.Audio, Codec: "truehd", Channels: 8}}})
	if p.Mode != Transcode || !p.Partial || !p.Executable() || p.Tracks[1].OutCodec != "aac" || p.Tracks[1].OutChannels != 6 {
		t.Fatalf("truehd plan: %+v", p)
	}
	if !p.Tracks[1].Downmix { // 7.1 to 5.1
		t.Fatalf("truehd 7.1 to 5.1 not marked as a downmix: %+v", p.Tracks[1])
	}
	p = Decide(Input{Container: "matroska", AllowExperimental: true, Client: ClientCaps{Profile: "conservative@1"},
		Streams: []ma.Stream{h264(1920, 1080), {Index: 1, Kind: ma.Audio, Codec: "dts", Channels: 6}}})
	if p.Tracks[1].OutChannels != 2 || !p.Tracks[1].Downmix || p.Tracks[1].VoiceBoost {
		t.Fatalf("conservative downmix: %+v", p.Tracks[1])
	}
	// The account's voice boost: only in a fold to stereo.
	in := Input{Container: "matroska", AllowExperimental: true, VoiceBoost: true, Client: ClientCaps{Profile: "conservative@1"},
		Streams: []ma.Stream{h264(1920, 1080), {Index: 1, Kind: ma.Audio, Codec: "dts", Channels: 6}}}
	if p = Decide(in); !p.Tracks[1].VoiceBoost {
		t.Fatalf("voice boost: %+v", p.Tracks[1])
	}
	in.Streams[1].Channels = 2
	if p = Decide(in); p.Tracks[1].VoiceBoost {
		t.Fatalf("voice boost on stereo: %+v", p.Tracks[1])
	}
	in = Input{Container: "matroska", AllowExperimental: true, CanConvert: true, VoiceBoost: true, Client: ClientCaps{Profile: "web-chromium@1"},
		Streams: []ma.Stream{h264(1920, 1080), {Index: 1, Kind: ma.Audio, Codec: "truehd", Channels: 8}}}
	if p = Decide(in); p.Tracks[1].VoiceBoost { // 7.1 to 5.1: the centre keeps its own channel
		t.Fatalf("voice boost to 5.1: %+v", p.Tracks[1])
	}
}

func TestVideoOutput(t *testing.T) {
	hevc := ma.Stream{Kind: ma.Video, Codec: "hevc", Profile: "Main", Width: 3840, Height: 2160, BitDepth: 8, HDR: ma.SDR, BitRate: 30e6}
	base := Input{Container: "mkv", AllowExperimental: true, CanConvert: true, CanEncodeVideo: true,
		Streams: []ma.Stream{hevc, aac(2)}, Client: ClientCaps{Profile: "web-chromium@1"}}
	video := func(in Input) (Plan, Track) {
		p := Decide(in)
		return p, p.Tracks[0]
	}
	if p, tr := video(base); p.Mode != Transcode || p.Partial || !p.Executable() || tr.OutCodec != "h264" || tr.OutWidth != 3840 || tr.OutHeight != 2160 || tr.OutBitrate != 20e6 {
		t.Fatalf("4K keeps its size: %+v", tr)
	}
	in := base
	in.Client.Profile = "conservative@1" // limited to 1080p
	if _, tr := video(in); tr.OutWidth != 1920 || tr.OutHeight != 1080 || tr.OutBitrate != 8e6 {
		t.Fatalf("conservative: %+v", tr)
	}
	in = base
	in.MaxHeight, in.MaxHeightSource = 720, "policy"
	if _, tr := video(in); tr.OutWidth != 1280 || tr.OutHeight != 720 || tr.OutBitrate != 4e6 {
		t.Fatalf("policy 720p: %+v", tr)
	}
	in.Client.MaxBitrate = 2e6
	// 90 % of the limit, less the sound's 192 kb/s (stereo AAC).
	if _, tr := video(in); tr.OutBitrate != 18e5-192000 {
		t.Fatalf("client bitrate: %+v", tr)
	}
	// A scope film keeps its shape; dimensions stay even.
	in = base
	in.MaxHeight, in.MaxHeightSource = 720, "quality"
	in.Streams = []ma.Stream{{Kind: ma.Video, Codec: "hevc", Profile: "Main", Width: 1920, Height: 803, BitDepth: 8, HDR: ma.SDR}, aac(2)}
	if _, tr := video(in); tr.OutWidth != 1280 || tr.OutHeight != 534 {
		t.Fatalf("scope: %+v", tr)
	}
	// A low-bitrate source is not inflated.
	in = base
	in.Streams = []ma.Stream{{Kind: ma.Video, Codec: "mpeg2video", Width: 720, Height: 576, BitDepth: 8, BitRate: 3e6, HDR: ma.SDR}, aac(2)}
	if _, tr := video(in); tr.OutBitrate != 2e6 || tr.OutWidth != 720 {
		t.Fatalf("sd: %+v", tr)
	}
	// Interlaced: deinterlaced, H.264 included.
	in = base
	in.Streams = []ma.Stream{{Kind: ma.Video, Codec: "h264", Profile: "High", Level: 40, Width: 1920, Height: 1080, BitDepth: 8, HDR: ma.SDR, Interlaced: true}, aac(2)}
	if p, tr := video(in); !tr.Deinterlace || tr.Action != "transcode" || !p.Executable() {
		t.Fatalf("interlaced: %+v", tr)
	}
	// HDR never goes to 8-bit H.264 without a validated tone mapping.
	in = base
	in.Streams = []ma.Stream{{Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 2160, BitDepth: 10, HDR: ma.HDR10}, aac(2)}
	if p, _ := video(in); p.Executable() || p.Blocked != "hdr_tonemap_unavailable" {
		t.Fatalf("hdr: %+v", p)
	}
	// No encoder, or no FFmpeg at all.
	in = base
	in.CanEncodeVideo = false
	if p, _ := video(in); p.Blocked != "transcoder_unavailable" {
		t.Fatalf("no encoder: %+v", p)
	}
	in = base
	in.Container = "matroska"
	in.CanEncodeVideo, in.CanConvert = false, false
	in.Streams = []ma.Stream{h264(1920, 1080), aac(2)}
	if p, _ := video(in); p.Mode != Remux || p.Blocked != "transcoder_unavailable" {
		t.Fatalf("no ffmpeg: %+v", p)
	}
}

func TestAClientThatProvedItsDecoderKeepsTheOriginal(t *testing.T) {
	hdr10 := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 2160, BitDepth: 10, HDR: ma.HDR10, ColorTransfer: "smpte2084"}
	dv8 := hdr10
	dv8.HDR, dv8.DVProfile = ma.DolbyVision, 8
	dv5 := dv8
	dv5.DVProfile, dv5.ColorTransfer = 5, ""
	sdr := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main", Width: 1920, Height: 1080, BitDepth: 8, HDR: ma.SDR}
	aac := ma.Stream{Index: 1, Kind: ma.Audio, Codec: "aac", Channels: 2}
	h264 := VideoDecl{Codec: "h264", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8}}
	run := func(v ma.Stream, decl ...VideoDecl) Plan {
		return Decide(Input{Container: "matroska", Streams: []ma.Stream{v, aac}, CanConvert: true, CanEncodeVideo: true, AllowExperimental: true,
			Hardware: transcoding.Hardware{SoftToneMap: true}, Client: ClientCaps{Profile: "web-chromium@1", Video: decl}})
	}
	copied := func(p Plan) bool {
		for _, tr := range p.Tracks {
			if tr.Kind == "video" {
				return tr.Action == "copy"
			}
		}
		return false
	}
	proven := VideoDecl{Codec: "hevc", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8, 10}, HDR: []string{"hdr10"}}

	// Said nothing: a browser is not promised HEVC.
	if copied(run(hdr10)) {
		t.Fatal("HEVC sent to a browser that did not prove it")
	}
	// 4K HDR kept, in a container a browser reads.
	p := run(hdr10, h264, proven)
	if !copied(p) || p.Mode != Remux || p.Delivery.Protocol != "hls_fmp4" {
		t.Fatalf("hdr10: %+v", p)
	}
	if !copied(run(sdr, h264, proven)) {
		t.Fatal("sdr")
	}
	// Dolby Vision plays its HDR10 base; without one, it cannot.
	if !copied(run(dv8, h264, proven)) {
		t.Fatal("dv8")
	}
	if copied(run(dv5, h264, proven)) {
		t.Fatal("dv5")
	}
	// What was not proved goes on being converted.
	for name, d := range map[string]VideoDecl{
		"no HDR":    {Codec: "hevc", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8, 10}},
		"8 bits":    {Codec: "hevc", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8}, HDR: []string{"hdr10"}},
		"1080p":     {Codec: "hevc", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8, 10}, HDR: []string{"hdr10"}},
		"no size":   {Codec: "hevc", BitDepths: []int{8, 10}, HDR: []string{"hdr10"}},
		"not known": {Codec: "vvc", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{10}, HDR: []string{"hdr10"}},
	} {
		if q := run(hdr10, h264, d); copied(q) {
			t.Errorf("%s: %+v", name, q)
		}
	}
}

func TestASizeTheServerCannotHoldIsSaid(t *testing.T) {
	v := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main", Width: 3840, Height: 2160, BitDepth: 8, HDR: ma.SDR}
	run := func(limit, asked int) (Track, bool) {
		q := Decide(Input{Container: "matroska", Streams: []ma.Stream{v, {Index: 1, Kind: ma.Audio, Codec: "aac", Channels: 2}}, CanConvert: true, CanEncodeVideo: true,
			AllowExperimental: true, MaxHeight: asked, Hardware: transcoding.Hardware{MaxHeight: limit}, Client: ClientCaps{Profile: "web-chromium@1"}})
		said := slices.ContainsFunc(q.Reasons, func(r Reason) bool { return r.Code == "output_limited_by_server" })
		return q.Tracks[0], said
	}
	if tr, said := run(1080, 0); tr.OutHeight != 1080 || !said {
		t.Fatalf("limited: %+v, %v", tr, said)
	}
	if tr, said := run(0, 0); tr.OutHeight != 2160 || said {
		t.Fatalf("no limit: %+v, %v", tr, said)
	}
	// A hardware encoder gets more for the same picture.
	q := Decide(Input{Container: "matroska", Streams: []ma.Stream{v, {Index: 1, Kind: ma.Audio, Codec: "aac", Channels: 2}}, CanConvert: true, CanEncodeVideo: true,
		AllowExperimental: true, Hardware: transcoding.Hardware{Name: "gs101", MaxHeight: 1080}, Client: ClientCaps{Profile: "web-chromium@1"}})
	if tr := q.Tracks[0]; tr.OutHeight != 1080 || tr.OutBitrate != 12e6 {
		t.Fatalf("hardware rate: %+v", tr)
	}
	// Asked lower than the server allows: the server is not the reason.
	if tr, said := run(1080, 720); tr.OutHeight != 720 || said {
		t.Fatalf("asked lower: %+v, %v", tr, said)
	}
}

// A player that draws picture subtitles keeps them in the file sent as it is;
// when the file must be converted anyway, they are burnt in as before.
func TestDecideDrawnSubtitleStaysInTheFile(t *testing.T) {
	sub := 2
	hdr := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 2160, BitDepth: 10,
		HDR: ma.HDR10, ColorTransfer: "smpte2084"}
	pgs := ma.Stream{Index: 2, Kind: ma.Subtitle, Codec: "hdmv_pgs_subtitle", SubtitleFormat: "bitmap"}
	eac3 := ma.Stream{Index: 1, Kind: ma.Audio, Codec: "eac3", Channels: 6}
	input := func(profile string, v ma.Stream) Input {
		return Input{Container: "matroska", Streams: []ma.Stream{v, eac3, pgs}, Subtitle: &sub, CanConvert: true, CanEncodeVideo: true,
			CanExtractSubtitles: true, AllowExperimental: true, Client: ClientCaps{Profile: profile, Subtitles: []string{"pgs"}}}
	}
	p := Decide(input("androidtv@1", hdr))
	if p.Mode != DirectPlay || p.Subtitles != "in_stream" || p.Subtitle == nil || *p.Subtitle != 2 || slices.Contains(codes(p), "subtitle_burn_in_required") {
		t.Fatalf("drawn by the player: %+v", p)
	}
	if tr := p.Tracks[len(p.Tracks)-1]; tr.Kind != "subtitle" || tr.Action != "copy" || tr.Stream != 2 {
		t.Fatalf("subtitle track: %+v", p.Tracks)
	}
	// A picture the player cannot take: the conversion carries the subtitle.
	old := ma.Stream{Index: 0, Kind: ma.Video, Codec: "wmv3", Profile: "Main", Width: 1920, Height: 1080, BitDepth: 8}
	if q := Decide(input("androidtv@1", old)); q.Mode != Transcode || q.Subtitles != "burn_in" {
		t.Fatalf("converted anyway: %+v", q)
	}
	// An older TV app, which does not say it draws them: as before (here, HDR
	// without a tone mapping chain, so no burn-in either).
	older := input("androidtv@1", hdr)
	older.Client.Subtitles = nil
	if q := Decide(older); q.Subtitles == "in_stream" || !slices.Contains(codes(q), "subtitle_burn_in_unavailable") {
		t.Fatalf("older app: %+v", q)
	}
	// A browser does not draw them.
	if q := Decide(input("web-chromium@1", h264(1920, 1080))); q.Subtitles != "burn_in" {
		t.Fatalf("web: %+v", q)
	}
}

// Step B of engine/ffmpeg/PLAN.md: an HDR screen gets HDR when the picture
// has to be converted, not a picture mapped to SDR.
func TestDecideKeepsHDRForAnHDRScreen(t *testing.T) {
	hw := transcoding.Hardware{Name: "vaapi:/dev/dri/renderD128", Encoder: "h264_vaapi", ToneMap: true, SoftToneMap: true, KeepsHDR10: true,
		Decodes: func(s transcoding.Source) bool { return s.Codec == "hevc" }}
	hdr10 := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 1604, BitDepth: 10,
		HDR: ma.HDR10, ColorTransfer: "smpte2084", BitRate: 40e6}
	hdrTV := []VideoDecl{{Codec: "h264", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8}},
		{Codec: "hevc", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8, 10}, HDR: []string{"hdr10"}}}
	// Too much for the link: converted, the HDR kept.
	input := func(v ma.Stream, h transcoding.Hardware, profile string, decl []VideoDecl) Input {
		return Input{Container: "matroska", Streams: []ma.Stream{v, aac(2)}, CanConvert: true, CanEncodeVideo: true, Hardware: h,
			AllowExperimental: true, Client: ClientCaps{Profile: profile, Video: decl, MaxBitrate: 12e6}}
	}
	video := func(p Plan) Track {
		for _, tr := range p.Tracks {
			if tr.Kind == "video" {
				return tr
			}
		}
		t.Fatalf("no video: %+v", p)
		return Track{}
	}
	p := Decide(input(hdr10, hw, "androidtv@1", hdrTV))
	v := video(p)
	if !p.Executable() || v.Action != "transcode" || v.OutCodec != "hevc" || !v.KeepHDR || v.ToneMap || v.ToneMapSoftware || !v.HWDecode ||
		v.Encoder != "hevc_vaapi" || slices.Contains(codes(p), "hdr_tone_mapped") || !slices.Contains(codes(p), "bitrate_exceeds_limit") || v.OutBitrate > 12e6 {
		t.Fatalf("kept: %+v", p)
	}
	// On an Nvidia card, its own HEVC encoder.
	nv := hw
	nv.Name, nv.Encoder, nv.EncoderHEVC, nv.EncodesHEVC = "nvidia", "h264_nvenc", "hevc_nvenc", true
	if v := video(Decide(input(hdr10, nv, "androidtv@1", hdrTV))); !v.KeepHDR || v.Encoder != "hevc_nvenc" {
		t.Errorf("nvidia: %+v", v)
	}
	// Dolby Vision over an HDR10 base goes as that base.
	dv8 := hdr10
	dv8.HDR, dv8.DVProfile = ma.DolbyVision, 8
	if v := video(Decide(input(dv8, hw, "androidtv@1", hdrTV))); !v.KeepHDR || v.OutCodec != "hevc" {
		t.Errorf("dv8: %+v", v)
	}
	// Mapped to SDR H.264, as before, wherever HDR cannot be kept or shown.
	sdrTV := []VideoDecl{hdrTV[0], {Codec: "hevc", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8, 10}}}
	noKeep := hw
	noKeep.KeepsHDR10 = false
	noDecode := hw
	noDecode.Decodes = nil
	hlg := hdr10
	hlg.HDR, hlg.ColorTransfer = ma.HLG, "arib-std-b67"
	interlaced := hdr10
	interlaced.Interlaced = true
	for name, in := range map[string]Input{
		"sdr screen":         input(hdr10, hw, "androidtv@1", sdrTV),
		"chromium":           input(hdr10, hw, "web-chromium@1", nil),
		"card cannot keep":   input(hdr10, noKeep, "androidtv@1", hdrTV),
		"card cannot decode": input(hdr10, noDecode, "androidtv@1", hdrTV),
		"hlg":                input(hlg, hw, "androidtv@1", hdrTV),
		"interlaced":         input(interlaced, hw, "androidtv@1", hdrTV),
	} {
		p := Decide(in)
		if v := video(p); v.KeepHDR || v.OutCodec != "h264" || !v.ToneMap {
			t.Errorf("%s: %+v", name, p)
		}
	}
	// A picture subtitle is drawn in memory: tones mapped there.
	in := input(hdr10, hw, "androidtv@1", hdrTV)
	in.Streams = append(in.Streams, ma.Stream{Index: 2, Kind: ma.Subtitle, Codec: "hdmv_pgs_subtitle", SubtitleFormat: "bitmap"})
	in.Client.Profile = "web-safari@1"
	sub := 2
	in.Subtitle = &sub
	if p := Decide(in); video(p).KeepHDR || !video(p).ToneMap || !slices.Contains(codes(p), "subtitle_burn_in_required") {
		t.Errorf("burnt subtitle: %+v", p)
	}
}

// Step C: the card's HEVC, for a client that reads it, in place of its H.264.
func TestDecideHEVCFromTheCard(t *testing.T) {
	hw := transcoding.Hardware{Name: "vaapi:/dev/dri/renderD128", Encoder: "h264_vaapi", ToneMap: true, SoftToneMap: true, EncodesHEVC: true,
		Decodes: func(s transcoding.Source) bool { return s.Codec == "hevc" }}
	sdr := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main", Width: 3840, Height: 2160, BitDepth: 8, HDR: ma.SDR, BitRate: 40e6}
	hdr10 := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 2160, BitDepth: 10,
		HDR: ma.HDR10, ColorTransfer: "smpte2084", BitRate: 40e6}
	decl := []VideoDecl{{Codec: "h264", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8}},
		{Codec: "hevc", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8, 10}}}
	input := func(v ma.Stream, h transcoding.Hardware, profile string, rate int64) Input {
		return Input{Container: "matroska", Streams: []ma.Stream{v, aac(2)}, CanConvert: true, CanEncodeVideo: true, Hardware: h,
			AllowExperimental: true, Client: ClientCaps{Profile: profile, Video: decl, MaxBitrate: rate}}
	}
	video := func(p Plan) Track {
		for _, tr := range p.Tracks {
			if tr.Kind == "video" {
				return tr
			}
		}
		t.Fatalf("no video: %+v", p)
		return Track{}
	}
	if v := video(Decide(input(sdr, hw, "androidtv@1", 12e6))); v.OutCodec != "hevc" || !v.HEVC || v.KeepHDR || v.Encoder != "hevc_vaapi" {
		t.Errorf("sdr: %+v", v)
	}
	// HDR on an SDR screen: mapped, then HEVC.
	if v := video(Decide(input(hdr10, hw, "androidtv@1", 12e6))); v.OutCodec != "hevc" || !v.HEVC || !v.ToneMap || v.KeepHDR || !v.SDR10 {
		t.Errorf("hdr mapped: %+v", v)
	}
	// SDR in 10 bits only for HDR mapped, and only to a client that plays
	// 10-bit HEVC.
	if v := video(Decide(input(sdr, hw, "androidtv@1", 12e6))); v.SDR10 {
		t.Errorf("sdr source in 10 bits: %+v", v)
	}
	in8 := input(hdr10, hw, "androidtv@1", 12e6)
	in8.Client.Video = []VideoDecl{decl[0], {Codec: "hevc", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8}}}
	if v := video(Decide(in8)); !v.HEVC || v.SDR10 {
		t.Errorf("8-bit HEVC client: %+v", v)
	}
	// A client without HEVC, or a card without it: H.264.
	noHEVC := hw
	noHEVC.EncodesHEVC = false
	for name, in := range map[string]Input{"chromium": input(sdr, hw, "web-chromium@1", 12e6), "card": input(sdr, noHEVC, "androidtv@1", 12e6)} {
		in.Client.Video = nil
		if name == "card" {
			in.Client.Video = decl
		}
		if v := video(Decide(in)); v.OutCodec != "h264" || v.HEVC || v.Encoder != "h264_vaapi" {
			t.Errorf("%s: %+v", name, v)
		}
	}
	// On a slow link, HEVC keeps a larger picture than the card's H.264.
	h := video(Decide(input(sdr, hw, "androidtv@1", 4e6)))
	a := video(Decide(input(sdr, noHEVC, "androidtv@1", 4e6)))
	if h.OutHeight <= a.OutHeight || h.OutBitrate > 4e6 {
		t.Errorf("slow link: hevc %dp %d, h264 %dp", h.OutHeight, h.OutBitrate, a.OutHeight)
	}
}

// The Pixel's MFC: its HEVC only when the stream is held to 6 Mb/s or less
// (engine/ffmpeg/README.md, step C on the Pixel); at full rate, its H.264.
func TestDecideHEVCFromThePixelOnlyAtLowRates(t *testing.T) {
	hw := transcoding.Hardware{Name: "gs101", Encoder: "h264_v4l2m2m", ToneMap: true, EncodesHEVC: true, EncoderHEVC: "hevc_v4l2m2m",
		HEVCMaxBitrate: 6e6, MaxHeight: 1080, Decodes: func(s transcoding.Source) bool { return s.Codec == "hevc" }}
	decl := []VideoDecl{{Codec: "h264", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8}},
		{Codec: "hevc", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8, 10}}}
	video := func(v ma.Stream, limit int64) Track {
		p := Decide(Input{Container: "matroska", Streams: []ma.Stream{v, aac(2)}, CanConvert: true, CanEncodeVideo: true, Hardware: hw,
			AllowExperimental: true, Client: ClientCaps{Profile: "androidtv@1", Video: decl, MaxBitrate: limit}})
		for _, tr := range p.Tracks {
			if tr.Kind == "video" {
				return tr
			}
		}
		t.Fatalf("no video: %+v", p)
		return Track{}
	}
	// 4K for a 1080p client: converted.
	sdr := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main", Width: 3840, Height: 2160, BitDepth: 8, HDR: ma.SDR, BitRate: 40e6}
	if v := video(sdr, 0); v.OutCodec != "h264" || v.HEVC || v.Encoder != "h264_v4l2m2m" || v.OutBitrate != 12e6 {
		t.Errorf("full rate: %+v", v)
	}
	if v := video(sdr, 20e6); v.OutCodec != "h264" || v.HEVC {
		t.Errorf("held to 18 Mb/s: %+v", v)
	}
	v := video(sdr, 5e6)
	if v.OutCodec != "hevc" || !v.HEVC || v.Encoder != "hevc_v4l2m2m" || v.OutBitrate > 45e5 {
		t.Errorf("held to 4.5 Mb/s: %+v", v)
	}
	// A source of little bits holds the stream as well.
	small := sdr
	small.BitRate = 5e6
	if v := video(small, 0); v.OutCodec != "hevc" || v.Encoder != "hevc_v4l2m2m" {
		t.Errorf("5 Mb/s source: %+v", v)
	}
}

// NVENC's HEVC goes out at the H.264's full rate, for the better picture: a
// quarter less lost up to 0.5 VMAF (engine/ffmpeg/README.md, « NVENC sur la
// RTX »).
func TestDecideHEVCKeepsTheFullRateOnNvidia(t *testing.T) {
	rtx := transcoding.Hardware{Name: "nvidia", Encoder: "h264_nvenc", EncoderHEVC: "hevc_nvenc", EncodesHEVC: true,
		ToneMap: true, SoftToneMap: true, Decodes: func(s transcoding.Source) bool { return s.Codec == "hevc" }}
	hd := []VideoDecl{{Codec: "h264", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8}},
		{Codec: "hevc", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8, 10}}}
	hd8 := []VideoDecl{hd[0], {Codec: "hevc", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8}}}
	sdr := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main", Width: 3840, Height: 2160, BitDepth: 8, HDR: ma.SDR, BitRate: 40e6}
	hdr10 := ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", Width: 3840, Height: 2160, BitDepth: 10,
		HDR: ma.HDR10, ColorTransfer: "smpte2084", BitRate: 40e6}
	video := func(v ma.Stream, hw transcoding.Hardware, profile string, decl []VideoDecl, limit int64) Track {
		p := Decide(Input{Container: "matroska", Streams: []ma.Stream{v, aac(2)}, CanConvert: true, CanEncodeVideo: true, Hardware: hw,
			AllowExperimental: true, Client: ClientCaps{Profile: profile, Video: decl, MaxBitrate: limit}})
		for _, tr := range p.Tracks {
			if tr.Kind == "video" {
				return tr
			}
		}
		t.Fatalf("no video: %+v", p)
		return Track{}
	}
	// 4K to a 1080p client: 12 Mb/s, in HEVC as in H.264.
	if v := video(sdr, rtx, "androidtv@1", hd, 0); v.OutCodec != "hevc" || v.Encoder != "hevc_nvenc" || v.OutHeight != 1080 || v.OutBitrate != 12e6 {
		t.Errorf("rtx hevc: %+v", v)
	}
	if v := video(sdr, rtx, "androidtv@1", hd[:1], 0); v.OutCodec != "h264" || v.OutBitrate != 12e6 {
		t.Errorf("rtx h264: %+v", v)
	}
	// HDR mapped: Main 10 SDR or 8-bit HEVC, the same rate.
	if v := video(hdr10, rtx, "androidtv@1", hd, 0); !v.SDR10 || v.OutBitrate != 12e6 {
		t.Errorf("main 10 sdr: %+v", v)
	}
	if v := video(hdr10, rtx, "androidtv@1", hd8, 0); v.SDR10 || !v.HEVC || v.OutBitrate != 12e6 {
		t.Errorf("8-bit hevc from hdr: %+v", v)
	}
	// Under a client's limit, the HEVC stays below it.
	if v := video(sdr, rtx, "androidtv@1", hd, 8e6); v.OutCodec != "hevc" || v.OutBitrate > 72e5 {
		t.Errorf("limit: %+v", v)
	}
}

// ADR 0048: a file still downloading goes through the server, which reads no
// further than what has arrived; never as it is.
func TestDecideAFileStillDownloadingGoesThroughTheServer(t *testing.T) {
	in := Input{Container: "matroska", Streams: []ma.Stream{h264(1920, 1080), aac(2)}, CanConvert: true, CanEncodeVideo: true,
		AllowExperimental: true, Client: ClientCaps{Profile: "androidtv@1"}}
	if p := Decide(in); p.Mode != DirectPlay {
		t.Fatalf("whole: %+v", p)
	}
	in.Arriving = true
	p := Decide(in)
	if p.Mode != Remux || p.Delivery.Protocol != "hls_fmp4" || !slices.Contains(codes(p), "file_arriving") || slices.Contains(codes(p), "container_unsupported") {
		t.Fatalf("arriving: %+v", p)
	}
	// Converted anyway: said too.
	in.Client = ClientCaps{Profile: "web-chromium@1", MaxBitrate: 2e6}
	in.Streams[0].BitRate = 8e6
	if p := Decide(in); p.Mode != Transcode || !slices.Contains(codes(p), "file_arriving") {
		t.Fatalf("arriving, converted: %+v", p)
	}
	// No engine: blocked rather than read as it is.
	in.CanConvert, in.CanEncodeVideo = false, false
	in.Client = ClientCaps{Profile: "androidtv@1"}
	if p := Decide(in); p.Executable() {
		t.Fatalf("no engine: %+v", p)
	}
}

func TestReachableIsWhatHasArrivedLessAMinute(t *testing.T) {
	a := catalog.Arrival{Total: 1000, Done: 500}
	if got := reachableMs(a, 2*3600*1000); got != 3600*1000-60_000 {
		t.Fatalf("%d", got)
	}
	if got := reachableMs(catalog.Arrival{Total: 1000, Done: 1}, 3600*1000); got != 0 {
		t.Fatalf("start: %d", got)
	}
}

// An XviD converted for its codec, not its rate, under a limit that holds
// nothing: automatic quality must not advise a higher one, which would give
// the same plan and only reload the picture. The file's rate counts its MP3,
// so the rate sent stays under 90 % of it (the Pixel, 2026-12-08: up every
// 70 s, to the same plan).
func TestNoClimbWhenTheLimitHoldsNothing(t *testing.T) {
	hw := transcoding.Hardware{Name: "gs101", Encoder: "h264_v4l2m2m", ToneMap: true, EncodesHEVC: true, EncoderHEVC: "hevc_v4l2m2m",
		HEVCMaxBitrate: 6e6, MaxHeight: 1080, Decodes: func(s transcoding.Source) bool { return s.Codec == "hevc" }}
	decl := []VideoDecl{{Codec: "h264", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8}},
		{Codec: "hevc", MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8, 10}}}
	xvid := ma.Stream{Index: 0, Kind: ma.Video, Codec: "mpeg4", Profile: "Advanced Simple Profile", Width: 624, Height: 352, BitDepth: 8, HDR: ma.SDR, BitRate: 1_080_154}
	mp3 := ma.Stream{Index: 1, Kind: ma.Audio, Codec: "mp3", Channels: 2, SampleRate: 48000, BitRate: 172_071, Default: true}
	const file = 1_252_225
	plan := func(limit int64) Plan {
		return Decide(Input{Container: "avi", Streams: []ma.Stream{xvid, mp3}, BitRate: file, CanConvert: true, CanEncodeVideo: true, Hardware: hw,
			AllowExperimental: true, Client: ClientCaps{Profile: "androidtv@1", Video: decl, MaxBitrate: limit}})
	}
	p := plan(2e6)
	if got := currentRate(p); got != 1_080_154 {
		t.Fatalf("rate sent %d, plan %+v", got, p.Tracks)
	}
	if limitHolds(p) {
		t.Fatalf("a limit of 2 Mb/s said to hold the XviD: %+v", p.Tracks)
	}
	// What a higher limit would give: the same.
	if q := plan(0); !reflect.DeepEqual(q.Tracks, p.Tracks) {
		t.Fatalf("unlimited differs:\n%+v\n%+v", q.Tracks, p.Tracks)
	}
	// Ten minutes of heartbeats, every 10 s, a good link and a full buffer. The
	// TV opens a new session on each advice, and that session comes back with
	// a limit again, as on the Pixel: a new session every 60 to 70 s for the
	// first ten minutes of each Lost S03 AVI (S03E10, 2026-12-09).
	restarts := func(limit int64) []time.Duration {
		s := newAdaptSim()
		start, last := s.now, s.now
		var gaps []time.Duration
		for s.now.Sub(start) < 10*time.Minute {
			s.now = s.now.Add(10 * time.Second)
			a := s.a.observe(s.k, s.now, currentRate(p), file, limit, Observation{Moving: true, ThroughputBps: 20e6, BufferMs: 60000})
			if a == nil {
				continue
			}
			if a.Direction != "up" || a.MaxBitrateBps != 0 {
				t.Fatalf("advised %+v", a)
			}
			gaps = append(gaps, s.now.Sub(last))
			s.now = s.now.Add(time.Second) // the new session, same plan
			s.a.started(s.k, s.now)
			last = s.now
		}
		return gaps
	}
	limit := p.ClientLimit // what session.go passes
	if !limitHolds(p) {
		limit = 0
	}
	if gaps := restarts(limit); len(gaps) > 0 {
		t.Fatalf("%d restarts to the same plan: %v", len(gaps), gaps)
	}
	// Before: the limit passed as it is, the same numbers restarted every
	// 60 to 70 s.
	gaps := restarts(2e6)
	if len(gaps) < 8 {
		t.Fatalf("the reproduction no longer reproduces: %v", gaps)
	}
	for _, g := range gaps {
		if g < 60*time.Second || g > 70*time.Second {
			t.Fatalf("restarts every %v, not 60 to 70 s: %v", g, gaps)
		}
	}

	// A limit that does hold it: 1.2 Mb/s lowers the rate, and the climb stays.
	if h := plan(12e5); !limitHolds(h) || currentRate(h) >= 1_080_154 {
		t.Errorf("1.2 Mb/s: rate %d, tracks %+v", currentRate(h), h.Tracks)
	}
}

// A styled ASS track that brings its fonts is drawn into the picture where
// the engine has libass; plain ones, or without libass, go as WebVTT.
func TestDecideBurnsStyledSubtitles(t *testing.T) {
	sub := 2
	ass := ma.Stream{Index: 2, Kind: ma.Subtitle, Codec: "ass", SubtitleFormat: "text"}
	font := func(i int, codec string) ma.Stream { return ma.Stream{Index: i, Kind: ma.Attachment, Codec: codec} }
	input := func(streams ...ma.Stream) Input {
		in := Input{Container: "mp4", Streams: append([]ma.Stream{h264(1920, 1080), aac(2), ass}, streams...), Subtitle: &sub,
			CanConvert: true, CanEncodeVideo: true, CanExtractSubtitles: true, AllowExperimental: true, Client: ClientCaps{Profile: "web-chromium@1"}}
		in.Hardware.StyledSubtitles = true
		return in
	}
	p := Decide(input(font(3, "ttf"), font(4, "otf"), ma.Stream{Index: 5, Kind: ma.Attachment, Codec: "png"}))
	if p.Mode != Transcode || p.Subtitles != "burn_in" || !p.Executable() || !slices.Contains(codes(p), "subtitle_burn_in_required") ||
		slices.Contains(codes(p), "subtitle_style_lost") {
		t.Fatalf("plan: %+v", p)
	}
	i := slices.IndexFunc(p.Tracks, func(t Track) bool { return t.Kind == "subtitle" })
	if i < 0 || p.Tracks[i].Action != "burn_in" || p.Tracks[i].Codec != "ass" || !slices.Equal(p.Tracks[i].Fonts, []int{3, 4}) {
		t.Fatalf("tracks: %+v", p.Tracks)
	}
	if len(p.TextSubtitles) != 1 || p.TextSubtitles[0].Stream != 2 {
		t.Fatalf("still offered as WebVTT: %+v", p.TextSubtitles)
	}
	// Played the same way after a jump: the plan is what specOf reads.
	if s := specOf(p, "/r", "f.mkv", time.Minute); s.Encode == nil || s.Encode.BurnSubtitle == nil || *s.Encode.BurnSubtitle != 2 {
		t.Fatalf("spec: %+v", s.Encode)
	}
	for name, in := range map[string]Input{
		"no fonts":   input(),
		"no libass":  func() Input { i := input(font(3, "ttf")); i.Hardware.StyledSubtitles = false; return i }(),
		"no encoder": func() Input { i := input(font(3, "ttf")); i.CanEncodeVideo = false; return i }(),
		"arriving":   func() Input { i := input(font(3, "ttf")); i.CanExtractSubtitles = false; return i }(),
		"as text":    func() Input { i := input(font(3, "ttf")); i.StyledAsText = true; return i }(),
	} {
		q := Decide(in)
		if q.Subtitles == "burn_in" || slices.Contains(codes(q), "subtitle_burn_in_required") {
			t.Errorf("%s: %+v", name, q)
		}
		if (name == "no fonts" || name == "as text") && (q.Mode != DirectPlay || q.Subtitles != "sidecar_webvtt" || !slices.Contains(codes(q), "subtitle_style_lost")) {
			t.Errorf("%s: %+v", name, q)
		}
	}
	// A file beside the film has no fonts of its own: WebVTT.
	side := input(font(3, "ttf"))
	side.ExternalSubtitles = map[int]string{2: "film.ass"}
	if q := Decide(side); q.Subtitles != "sidecar_webvtt" {
		t.Errorf("sidecar: %+v", q)
	}
}
