// Package playback decides how a version is played on a client: the
// Playback Plan (docs/media/playback-decision.md). Decide is a pure
// function: no clock, disk, network or database; the same input always
// gives the same plan, with a stable reason code for every compromise.
//
// Everything a plan asks for is executed, except what it marks Blocked:
// no way to encode for this client, or HDR that would need tone mapping
// (phase 5: no colours we have not validated).
package playback

import (
	"cmp"
	"math"
	"slices"
	"strings"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/transcoding"
)

// PlanVersion changes when the plan's shape changes.
const PlanVersion = 1

// Mode of a plan.
type Mode string

// Modes.
const (
	DirectPlay Mode = "direct_play"
	Remux      Mode = "remux"
	Transcode  Mode = "transcode"
)

// Reason is a stable code with structured parameters (§8).
type Reason struct {
	Code   string         `json:"code"`
	Track  string         `json:"track"` // container, video, audio, subtitle
	Params map[string]any `json:"params,omitempty"`
}

// Track is the decision for one stream.
type Track struct {
	Kind   string `json:"kind"`
	Stream int    `json:"stream"`
	Action string `json:"action"` // copy, transcode, extract, convert, burn_in, none
	Codec  string `json:"codec"`
	// Fonts: for a styled subtitle burned in, the file's font attachments
	// (stream numbers), drawn with it.
	Fonts []int `json:"fonts,omitempty"`
	// Output of a transcoded track: AAC within the client's channels, or
	// 8-bit H.264 within its limits.
	OutCodec    string `json:"out_codec,omitempty"`
	OutChannels int    `json:"out_channels,omitempty"`
	// InSampleRate: the source's samples a second, for a transcoded audio
	// track (0: unknown); above 48 kHz the AAC is made at 48 kHz.
	InSampleRate int `json:"in_sample_rate,omitempty"`
	// Downmix: the source has more channels than the output (5.1 to stereo).
	Downmix bool `json:"downmix,omitempty"`
	// VoiceBoost: in that fold to stereo, dialogue lifted by 3 dB (account
	// preference).
	VoiceBoost bool `json:"voice_boost,omitempty"`
	OutWidth   int  `json:"out_width,omitempty"`
	OutHeight  int  `json:"out_height,omitempty"`
	// InWidth, InHeight: the picture's own size, for a transcoded track (the
	// engine sizes its hardware decoder's buffers by it).
	InWidth  int `json:"in_width,omitempty"`
	InHeight int `json:"in_height,omitempty"`
	// InFrameRate, InBitDepth: its pictures a second and bits per sample (0:
	// unknown), for what the conversion costs the card (Hardware.EncodeCost).
	InFrameRate float64 `json:"in_frame_rate,omitempty"`
	InBitDepth  int     `json:"in_bit_depth,omitempty"`
	// InBitrate: its video's bits a second, else the file's (0: unknown), for
	// what decoding it costs the card (transcoding.CostModel).
	InBitrate   int64 `json:"in_bitrate,omitempty"`
	OutBitrate  int64 `json:"out_bitrate,omitempty"`
	Deinterlace bool  `json:"deinterlace,omitempty"`
	// LimitHeld: the client's limit lowered this conversion, its rate, its
	// size or its codec; a higher one would change it. Without it, a higher
	// limit gives the same plan, and automatic quality does not advise one.
	LimitHeld bool `json:"limit_held,omitempty"`
	// ToneMap: HDR turned into SDR. HWDecode: decoded on the hardware. Encoder:
	// what produces the picture.
	ToneMap bool `json:"tone_map,omitempty"`
	// ToneMapSoftware: on the processor.
	ToneMapSoftware bool `json:"tone_map_software,omitempty"`
	// TonePeakNits: those tones come from a table made for this peak.
	TonePeakNits float64 `json:"tone_peak_nits,omitempty"`
	// ToneFilter: by the engine's own tone filter, faster than the table.
	ToneFilter bool `json:"tone_filter,omitempty"`
	// ToneHLG: that filter, on HLG.
	ToneHLG bool `json:"tone_hlg,omitempty"`
	// ToneDynamic: that filter's white at each scene's measured peak.
	ToneDynamic bool `json:"tone_dynamic,omitempty"`
	// ToneDoVi: that filter, on Dolby Vision profile 5, reshaped by its RPU.
	ToneDoVi bool `json:"tone_dovi,omitempty"`
	// HEVC: the picture is encoded in HEVC (Main, or Main 10 with KeepHDR).
	HEVC bool `json:"hevc,omitempty"`
	// KeepHDR: HDR10 encoded again as HDR10 (HEVC Main 10), not mapped.
	KeepHDR bool `json:"keep_hdr,omitempty"`
	// SDR10: HDR mapped to SDR for a client that also plays HEVC Main 10:
	// where the card's tones can, the picture goes as Main 10, not rounded to
	// 8 bits (the encoder decides, transcoding.VideoEncode.SDR10).
	SDR10    bool   `json:"sdr10,omitempty"`
	HWDecode bool   `json:"hw_decode,omitempty"`
	Encoder  string `json:"encoder,omitempty"`
	// FasterEncode: one of x264's faster settings (1, 2), the processor
	// forecast too slow for the usual one.
	FasterEncode int `json:"faster_encode,omitempty"`
	// SliceThreads: HEVC with WPP, decoded on the processor by rows of one
	// picture (engine/ffmpeg/README.md, "Les fils du décodeur").
	SliceThreads bool `json:"slice_threads,omitempty"`
	// KeepUp: the sizes "never pause" may step down to during the run, the
	// planned one first (keepup.go); used only when the setting is on.
	KeepUp []transcoding.Rung `json:"keep_up,omitempty"`
}

// Delivery says how the client receives the media.
type Delivery struct {
	Protocol  string `json:"protocol"` // http_range, hls_fmp4
	Container string `json:"container,omitempty"`
}

// Plan is the decision.
type Plan struct {
	Version       int      `json:"plan_version"`
	Mode          Mode     `json:"mode"`
	Partial       bool     `json:"partial"`
	Delivery      Delivery `json:"delivery"`
	ClientProfile string   `json:"client_profile"`
	// Support is the lowest support level of the rules used: a Direct
	// Play allowed by experimental rules says so.
	Support Support  `json:"support"`
	Tracks  []Track  `json:"tracks"`
	Reasons []Reason `json:"reasons"`
	// Adaptive: automatic quality (ADR 0026), and what it needs.
	Adaptive     bool       `json:"adaptive,omitempty"`
	MediaBitrate int64      `json:"media_bitrate,omitempty"`
	ClientLimit  int64      `json:"client_max_bitrate,omitempty"`
	Adapted      *AdaptNote `json:"adapted,omitempty"`
	Audio        *int       `json:"audio_stream,omitempty"`
	Subtitle     *int       `json:"subtitle_stream,omitempty"`
	Subtitles    string     `json:"subtitle_delivery"` // none, sidecar_webvtt, in_stream, burn_in
	// TextSubtitles are the tracks this session can serve as WebVTT, whatever
	// is chosen: the player switches between them without a new session.
	TextSubtitles []TextSubtitle `json:"text_subtitles,omitempty"`
	// Blocked is the error code when the plan cannot run on this server
	// (transcoder_unavailable, hdr_tonemap_unavailable, no_compatible_plan).
	Blocked string `json:"blocked,omitempty"`
	// Output: what the client receives (the API's PlanOutput).
	Output *Output `json:"output,omitempty"`
	// Placement: the chain it was made for, when every chain is used (ADR
	// 0061); nil with one chain.
	Placement *Placed `json:"placement,omitempty"`
}

// Output is what goes out to the client, picture and sound; BitrateBps is
// the whole stream's, as the decision reckons it (0: unknown).
type Output struct {
	VideoCodec string `json:"video_codec,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	HDR        string `json:"hdr,omitempty"`
	AudioCodec string `json:"audio_codec,omitempty"`
	Channels   int    `json:"channels,omitempty"`
	BitrateBps int64  `json:"bitrate_bps,omitempty"`
}

// TextSubtitle is a track served beside the picture.
type TextSubtitle struct {
	Stream int    `json:"stream"`
	Codec  string `json:"codec"`
	// External is the file's place in its source, for a file beside the
	// film; empty for a track inside it. Never shown to clients.
	External        string `json:"external,omitempty"`
	Language        string `json:"language,omitempty"`
	Title           string `json:"title,omitempty"`
	Default         bool   `json:"default,omitempty"`
	Forced          bool   `json:"forced,omitempty"`
	HearingImpaired bool   `json:"hearing_impaired,omitempty"`
}

// textSubtitleCodecs are what FFmpeg can turn into WebVTT. Others, even
// text-like ones (teletext, closed captions), are not offered.
var textSubtitleCodecs = map[string]bool{"subrip": true, "srt": true, "ass": true, "ssa": true, "webvtt": true,
	"mov_text": true, "text": true, "microdvd": true, "subviewer": true, "subviewer1": true, "sami": true,
	"realtext": true, "stl": true, "mpl2": true, "pjs": true, "vplayer": true, "jacosub": true}

func isTextSubtitle(s ma.Stream) bool {
	return s.Kind == ma.Subtitle && s.SubtitleFormat != "bitmap" && textSubtitleCodecs[s.Codec]
}

// ClientCaps is what a client declares: untrusted, it can only narrow its
// profile (§3.2).
type ClientCaps struct {
	Profile    string
	Containers []string
	Video      []VideoDecl
	Audio      []AudioDecl
	MaxBitrate int64
	// Subtitles: the subtitle formats this app draws itself (pgs, dvb, vobsub…).
	Subtitles []string
}

// VideoDecl is a declared video capability.
type VideoDecl struct {
	Codec     string
	MaxWidth  int
	MaxHeight int
	BitDepths []int
	HDR       []string
}

// AudioDecl is a declared audio capability.
type AudioDecl struct {
	Codec       string
	MaxChannels int
}

// Input is everything the decision needs.
type Input struct {
	Container string
	BitRate   int64
	Streams   []ma.Stream
	// Chosen streams (indexes); nil: default (audio) or none (subtitles).
	Audio, Subtitle *int
	Client          ClientCaps
	// MaxHeight from the requested quality and the account policy (0: no
	// limit). MaxHeightSource says which ("quality" or "policy").
	MaxHeight       int
	MaxHeightSource string
	// VoiceBoost: the account wants dialogue lifted in a fold to stereo.
	VoiceBoost bool
	// StyledAsText: the account wants styled subtitles as plain text, the
	// picture left as it is, rather than drawn into it.
	StyledAsText bool
	// Arriving: the file is still downloading (ADR 0048). It goes through the
	// server, which reads no further than what has arrived.
	Arriving bool
	// AllowExperimental lets experimental rules decide (admin setting).
	AllowExperimental bool
	// CanConvert: the server can remux and convert audio (FFmpeg found).
	// CanEncodeVideo: an H.264 encoder passed its self-test.
	CanConvert, CanEncodeVideo bool
	// Hardware is the chain this server found, if any; Chain its name
	// (transcoding.ChainProcessor for the processor).
	Hardware transcoding.Hardware
	Chain    string
	// Refused: what this device took and never showed (ADR 0065).
	Refused []Refusal
	// CanExtractSubtitles: tracks inside the file can be turned into WebVTT.
	CanExtractSubtitles bool
	// ExternalSubtitles: stream number to file, for the tracks of Streams
	// that are files beside the film. They need no engine.
	ExternalSubtitles map[int]string
}

// fmp4 is the container of every HLS delivery (ADR 0011).
const fmp4 = "mp4"

// Executable reports whether the server can run the plan.
func (p Plan) Executable() bool { return p.Blocked == "" }

// bitrateFor is the target of an H.264 encode, by output height. Starting
// values, to tune with measures (transcoding-engine.md).
func bitrateFor(height int) int64 {
	switch {
	case height >= 2000:
		return 20e6
	case height >= 1300:
		return 12e6
	case height >= 900:
		return 8e6
	case height >= 650:
		return 4e6
	case height >= 400:
		return 2e6
	}
	return 12e5
}

// fit scales w×h down to the limits, keeping the shape, in even numbers.
// A limit of 0 is none; maxEff compares like a 16:9 picture (a scope film
// of 1920×800 is 1080p).
func fit(w, h, maxW, maxH, maxEff int) (int, int) {
	scale := 1.0
	if maxW > 0 && w > maxW {
		scale = min(scale, float64(maxW)/float64(w))
	}
	if maxH > 0 && h > maxH {
		scale = min(scale, float64(maxH)/float64(h))
	}
	if eff := max(h, w*9/16); maxEff > 0 && eff > maxEff {
		scale = min(scale, float64(maxEff)/float64(eff))
	}
	even := func(v float64) int { return max(int(v)/2*2, 2) }
	return even(float64(w) * scale), even(float64(h) * scale)
}

// Decide computes the plan.
func Decide(in Input) Plan {
	prof, known := LookupProfile(in.Client.Profile)
	prof = forAudioFile(prof, in.Streams)
	plan := Plan{Version: PlanVersion, ClientProfile: prof.ID(), Support: Validated, Tracks: []Track{}, Reasons: []Reason{},
		Subtitles: "none"}
	if !known {
		plan.Reasons = append(plan.Reasons, Reason{Code: "client_profile_fallback", Track: "container",
			Params: map[string]any{"requested_profile": in.Client.Profile}})
	}
	// A picture subtitle the player draws itself stays in the file when the
	// file goes as it is: burning it in would convert the whole picture.
	if s := drawnSubtitle(prof, in); s != nil {
		bare := in
		bare.Subtitle = nil
		if p := Decide(bare); p.Mode == DirectPlay {
			idx := s.Index
			p.Subtitle, p.Subtitles = &idx, "in_stream"
			p.Tracks = append(p.Tracks, Track{Kind: "subtitle", Stream: idx, Action: "copy", Codec: s.Codec})
			return p
		}
	}
	usable := func(s Support) bool { return s == Validated || (s == Experimental && in.AllowExperimental) }
	use := func(s Support) {
		if s == Experimental && plan.Support == Validated {
			plan.Support = Experimental
		}
	}
	vrules, arules := narrow(prof, in.Client)
	container := strings.ToLower(in.Container)
	deliverable := usable(prof.Containers[container]) && (len(in.Client.Containers) == 0 || slices.Contains(lower(in.Client.Containers), container))
	maxBitrate := prof.MaxBitrate
	if in.Client.MaxBitrate > 0 && (maxBitrate == 0 || in.Client.MaxBitrate < maxBitrate) {
		maxBitrate = in.Client.MaxBitrate
	}
	// The client's limit is the one that binds, not the profile's.
	clientBinds := in.Client.MaxBitrate > 0 && in.Client.MaxBitrate == maxBitrate

	transcode, videoCopied := false, false
	containerOK := deliverable

	decodes := func(s *ma.Stream) bool {
		return in.Hardware.Decodes != nil && in.Hardware.Decodes(transcoding.Source{Codec: s.Codec, Profile: s.Profile, PixFmt: s.PixFmt,
			BitDepth: s.BitDepth, Width: s.Width, Height: s.Height, Interlaced: s.Interlaced})
	}
	// HDR10, and Dolby Vision over an HDR10 base (not profile 5, whose colours
	// mean something else), when the hardware decodes it and maps its tones.
	hardwareMaps := func(s *ma.Stream) bool {
		pq := s.HDR == ma.HDR10 || (s.HDR == ma.DolbyVision && s.DVProfile != 5 && s.ColorTransfer == "smpte2084")
		return pq && in.Hardware.ToneMap && decodes(s) && (!in.Hardware.ToneMapNeedsMastering || s.HDRPeakNits > 0)
	}
	// Else the processor, for HLG too. Dolby Vision without a base layer
	// (profile 5) only by ProtoFlix's tone filter, which reshapes it by its
	// RPU: anything else shows its colours wrong.
	dv5 := func(s *ma.Stream) bool { return s.HDR == ma.DolbyVision && s.DVProfile == 5 }
	softwareMaps := func(s *ma.Stream) bool {
		return in.Hardware.SoftToneMap && (s.HDR == ma.HDR10 || s.HDR == ma.HLG || (s.HDR == ma.DolbyVision && s.DVProfile != 5) ||
			(dv5(s) && in.Hardware.ToneFilterDoVi))
	}
	toneMappable := func(s *ma.Stream) bool { return hardwareMaps(s) || softwareMaps(s) }
	// HDR10 kept rather than mapped, for a client that shows it: HEVC Main 10
	// from the card, the picture's mastering display carried (step B of
	// engine/ffmpeg/PLAN.md). Dolby Vision over an HDR10 base goes as that
	// base. The picture never leaves the card: no subtitle drawn, no
	// deinterlacing. The rule it is made for, or -1.
	keepHDR := func(s *ma.Stream, vrules []VideoRule, drawn bool) int {
		pq := s.HDR == ma.HDR10 || (s.HDR == ma.DolbyVision && s.DVProfile != 5 && s.ColorTransfer == "smpte2084")
		if !pq || !in.Hardware.KeepsHDR10 || !decodes(s) || s.Interlaced || drawn {
			return -1
		}
		return slices.IndexFunc(vrules, func(r VideoRule) bool {
			return r.Codec == "hevc" && usable(r.Support) && (len(r.Profiles) == 0 || slices.Contains(r.Profiles, "main 10")) &&
				slices.Contains(r.BitDepths, 10) && slices.Contains(r.HDR, string(ma.HDR10))
		})
	}
	// A bitmap subtitle is only ever seen drawn into the picture, which costs
	// a video encode: it happens only when asked for. HDR that cannot be
	// mapped to SDR plays without it rather than not at all.
	var bitmap *ma.Stream
	burn, burnBlocked := false, ""
	if in.Subtitle != nil {
		if s := first(in.Streams, ma.Subtitle, in.Subtitle); s != nil && s.Index == *in.Subtitle && s.SubtitleFormat == "bitmap" {
			bitmap = s
			v := first(in.Streams, ma.Video, nil)
			switch {
			case v == nil:
				burnBlocked = "no_video"
			case !in.CanEncodeVideo:
				burnBlocked = "no_encoder"
			case v.HDR != "" && v.HDR != ma.SDR && !toneMappable(v):
				burnBlocked = "hdr_video"
			default:
				burn = true
			}
		}
	}
	// A styled text subtitle (ASS/SSA) that brings its fonts is typeset:
	// signs, karaoke, positions. Drawn into the picture by libass where the
	// engine has it (V2, 2026-12-10), at the cost of a video encode; else it
	// goes as WebVTT, its styles lost, as before. Without fonts, a plain
	// dialogue track: WebVTT, the file kept as it is.
	var styled *ma.Stream
	var fonts []int
	if s := first(in.Streams, ma.Subtitle, in.Subtitle); in.Subtitle != nil && s != nil && s.Index == *in.Subtitle && bitmap == nil &&
		(s.Codec == "ass" || s.Codec == "ssa") && in.ExternalSubtitles[s.Index] == "" &&
		in.Hardware.StyledSubtitles && !in.StyledAsText && in.CanExtractSubtitles && in.CanEncodeVideo {
		if v := first(in.Streams, ma.Video, nil); v != nil && (v.HDR == "" || v.HDR == ma.SDR || toneMappable(v)) {
			if fonts = fontAttachments(in.Streams); len(fonts) > 0 {
				styled, burn = s, true
			}
		}
	}

	// Video: the first video stream (cover art is an attachment).
	if v := first(in.Streams, ma.Video, nil); v != nil {
		var reasons []Reason
		var rule *VideoRule
		for i := range vrules {
			if vrules[i].Codec == v.Codec && usable(vrules[i].Support) {
				rule = &vrules[i]
				break
			}
		}
		add := func(code string, p map[string]any) {
			reasons = append(reasons, Reason{Code: code, Track: "video", Params: p})
		}
		if rule == nil {
			add("video_codec_unsupported", map[string]any{"codec": v.Codec})
		} else {
			prof := strings.ToLower(v.Profile)
			if (len(rule.Profiles) > 0 && !slices.Contains(rule.Profiles, prof)) || (rule.MaxLevel > 0 && v.Level > rule.MaxLevel) ||
				(len(rule.BitDepths) > 0 && v.BitDepth > 0 && !slices.Contains(rule.BitDepths, v.BitDepth)) {
				add("video_profile_unsupported", map[string]any{"profile": v.Profile, "level": v.Level, "bit_depth": v.BitDepth})
			}
			if (rule.MaxWidth > 0 && v.Width > rule.MaxWidth) || (rule.MaxHeight > 0 && v.Height > rule.MaxHeight) {
				add("video_resolution_exceeds_limit", map[string]any{"width": v.Width, "height": v.Height,
					"limit": itoa(rule.MaxWidth) + "x" + itoa(rule.MaxHeight)})
			}
			// Dolby Vision over an HDR10 base plays as HDR10 where only that is known.
			baseHDR10 := v.HDR == ma.DolbyVision && v.DVProfile != 5 && v.ColorTransfer == "smpte2084" && slices.Contains(rule.HDR, string(ma.HDR10))
			if v.HDR != "" && v.HDR != ma.SDR && !baseHDR10 && !slices.Contains(rule.HDR, string(v.HDR)) {
				p := map[string]any{"hdr_format": string(v.HDR)}
				if v.DVProfile > 0 {
					p["dv_profile"] = v.DVProfile
				}
				add("hdr_unsupported", p)
			}
			if !slices.Contains(rule.Containers, container) {
				containerOK = false
			}
			use(rule.Support)
		}
		// This device took this very picture before and never showed it.
		if rule != nil && refusesFile(in.Refused, v) {
			add("video_refused_by_device", map[string]any{"codec": v.Codec, "bit_depth": v.BitDepth})
		}
		// Copied fields make Chromium fail with decode errors at random
		// (seen on TV recordings): interlaced video needs deinterlacing.
		if v.Interlaced {
			add("video_interlaced", nil)
		}
		if burn {
			burned := bitmap
			if styled != nil {
				burned = styled
			}
			reasons = append(reasons, Reason{Code: "subtitle_burn_in_required", Track: "subtitle", Params: map[string]any{"format": burned.Codec}})
		}
		// A scope film (1920×800) is 1080p: the width counts as 16:9.
		if eff := max(v.Height, v.Width*9/16); in.MaxHeight > 0 && eff > in.MaxHeight+in.MaxHeight/20 {
			code := "user_requested_quality"
			if in.MaxHeightSource == "policy" {
				code = "user_policy_limit"
			}
			add(code, map[string]any{"max_height": in.MaxHeight})
		}
		rate := v.BitRate
		if rate == 0 {
			rate = in.BitRate
		}
		if maxBitrate > 0 && rate > maxBitrate {
			add("bitrate_exceeds_limit", map[string]any{"bitrate": rate, "limit": maxBitrate, "limit_source": "client"})
		}
		track := Track{Kind: "video", Stream: v.Index, Action: "copy", Codec: v.Codec}
		if len(reasons) > 0 {
			track.Action, transcode = "transcode", true
			// The output: HEVC Main 10 when the HDR is kept; else 8-bit HEVC
			// from a card that makes it, for a client that reads it; else
			// 8-bit H.264. At equal bits, the card's HEVC scored up to 1.6
			// VMAF points above its H.264 (3.5 on the worst frames), and
			// matched it with a third fewer (engine/ffmpeg/README.md, step C).
			// What this chain makes and this device never showed is not made.
			if no := refusedOutputs(in.Refused, in.Chain); no != nil {
				vrules = slices.DeleteFunc(slices.Clone(vrules), func(r VideoRule) bool { return no[strings.ToLower(r.Codec)] })
			}
			target := keepHDR(v, vrules, burn)
			keep := target >= 0
			// A card whose HEVC only wins at low rates (the Pixel's MFC) uses it
			// when the stream is held there: by the client, or by the source.
			hevcRate := in.Hardware.HEVCMaxBitrate == 0
			if !hevcRate {
				held := int64(0)
				if maxBitrate > 0 {
					held = maxBitrate * 9 / 10
				}
				if s := cmp.Or(v.BitRate, in.BitRate); s > 0 && (held == 0 || s < held) {
					held = max(s, 1e6)
				}
				hevcRate = held > 0 && held <= in.Hardware.HEVCMaxBitrate
			}
			if target < 0 && in.Hardware.EncodesHEVC && hevcRate {
				target = slices.IndexFunc(vrules, func(r VideoRule) bool {
					return r.Codec == "hevc" && usable(r.Support) && (len(r.Profiles) == 0 || slices.Contains(r.Profiles, "main")) &&
						(len(r.BitDepths) == 0 || slices.Contains(r.BitDepths, 8))
				})
			}
			hevc := target >= 0
			for i := range vrules {
				if target < 0 && vrules[i].Codec == "h264" && usable(vrules[i].Support) {
					target = i
					break
				}
			}
			switch {
			case v.HDR != "" && v.HDR != ma.SDR && !keep && !toneMappable(v):
				// 8-bit H.264 means tone mapping: the hardware's, or nothing.
				plan.Blocked = "hdr_tonemap_unavailable"
				reasons = append(reasons, Reason{Code: "hdr_tonemap_unavailable", Track: "video", Params: map[string]any{"hdr_format": string(v.HDR)}})
			case target < 0:
				plan.Blocked = "no_compatible_plan"
			case !in.CanEncodeVideo:
				plan.Blocked = "transcoder_unavailable"
			default:
				t := vrules[target]
				use(t.Support)
				limit := in.MaxHeight
				if m := in.Hardware.MaxHeight; m > 0 && (limit == 0 || m < limit) {
					limit = m
				}
				unbudgeted := limit
				if in.Client.MaxBitrate > 0 {
					// A limit lowers the picture too (ADR 0026). A hardware encoder
					// needs half as much again for the same image, see below; not
					// in HEVC, which makes up for it.
					budget := in.Client.MaxBitrate * 9 / 10
					if in.Hardware.Name != "" && (!hevc || in.Hardware.HEVCMaxBitrate > 0) {
						budget = budget * 2 / 3
					}
					if m := heightForBudget(budget); limit == 0 || m < limit {
						limit = m
					}
				}
				w, h := fit(v.Width, v.Height, t.MaxWidth, t.MaxHeight, limit)
				if _, h0 := fit(v.Width, v.Height, t.MaxWidth, t.MaxHeight, unbudgeted); h0 != h {
					track.LimitHeld = true // made smaller for the limit
				}
				if m := in.Hardware.MaxHeight; m > 0 && max(v.Height, v.Width*9/16) > m && (in.MaxHeight == 0 || m < in.MaxHeight) {
					reasons = append(reasons, Reason{Code: "output_limited_by_server", Track: "video", Params: map[string]any{"max_height": m}})
				}
				if r := in.Hardware.MaxReduction; r > 0 && v.Width > w*r {
					w, h = max(v.Width/r/2*2, 2), max(v.Height/r/2*2, 2)
				}
				rate := bitrateFor(max(h, w*9/16))
				if in.Hardware.Name != "" {
					// A hardware encoder needs about half as much again for the same
					// picture (measured: MFC at 12 Mb/s against x264 veryfast at 8).
					rate = rate * 3 / 2
				}
				if source := v.BitRate; source == 0 {
					if in.BitRate > 0 {
						rate = min(rate, max(in.BitRate, 1e6))
					}
				} else {
					rate = min(rate, max(source, 1e6))
				}
				if maxBitrate > 0 {
					rate = min(rate, maxBitrate*9/10)
				}
				// A source above the limit: it chose the rate or the codec (the
				// HEVC above). Unknown: it may have.
				if s := cmp.Or(v.BitRate, in.BitRate); clientBinds && (s == 0 || s > maxBitrate*9/10) {
					track.LimitHeld = true
				}
				track.OutCodec, track.OutWidth, track.OutHeight, track.OutBitrate = "h264", w, h, rate
				track.InWidth, track.InHeight = v.Width, v.Height
				track.InFrameRate, track.InBitDepth = knownFrameRate(v.FrameRate), v.BitDepth
				track.InBitrate = cmp.Or(v.BitRate, in.BitRate)
				track.Deinterlace = v.Interlaced
				if keep {
					track.OutCodec, track.HEVC, track.KeepHDR, track.HWDecode, track.Encoder = "hevc", true, true, true, cmp.Or(in.Hardware.EncoderHEVC, "hevc_vaapi")
					break
				}
				if hevc {
					track.OutCodec, track.HEVC = "hevc", true
					r := vrules[target]
					track.SDR10 = v.HDR != "" && v.HDR != ma.SDR && (len(r.Profiles) == 0 || slices.Contains(r.Profiles, "main 10")) &&
						slices.Contains(r.BitDepths, 10)
				}
				soft := v.HDR != "" && v.HDR != ma.SDR && !hardwareMaps(v)
				track.ToneMapSoftware = soft
				switch {
				case soft && dv5(v):
					// Reshaped by its RPU, as libplacebo does: the same decode
					// (engine/ffmpeg/README.md, step F); its peak is the RPU's.
					track.ToneFilter, track.ToneDoVi, track.ToneDynamic = true, true, in.Hardware.ToneFilterDynamic
				case soft && v.ColorTransfer == "smpte2084" && in.Hardware.ToneFilter:
					track.ToneFilter, track.TonePeakNits = true, v.HDRPeakNits
					track.ToneDynamic = in.Hardware.ToneFilterDynamic
				case soft && v.ColorTransfer == "smpte2084" && in.Hardware.ToneTable:
					track.TonePeakNits = v.HDRPeakNits
				case soft && v.HDR == ma.HLG && in.Hardware.ToneFilterHLG:
					// HLG in one pass too, 3.8 times faster than the chain for the
					// same picture (engine/ffmpeg/README.md, step F).
					track.ToneFilter, track.ToneHLG = true, true
				}
				track.HWDecode = decodes(v) && (!soft || in.Hardware.DecodesBeforeSoftToneMap)
				track.SliceThreads = v.WPP && !track.HWDecode
				track.Encoder = "libx264"
				if in.Hardware.Encoder != "" {
					track.Encoder = in.Hardware.Encoder
				}
				if hevc {
					track.Encoder = cmp.Or(in.Hardware.EncoderHEVC, "hevc_vaapi")
				}
				// All on the processor: the first of x264's faster settings that
				// keeps up when the usual one may not, and said before it starts
				// if even the fastest cannot. It still plays, waiting for the
				// picture (the user's choice).
				if in.Hardware.Name == "" && !track.HWDecode {
					s := softwareSpeed(in.Hardware, *v, w, h, track.ToneFilter, 0)
					for l := 1; s > 0 && s < fastBelow && l <= len(in.Hardware.SoftwareEncodeFaster); l++ {
						if f := softwareSpeed(in.Hardware, *v, w, h, track.ToneFilter, l); f > s {
							track.FasterEncode, s = l, f
						}
					}
					if s > 0 && s < 1 {
						reasons = append(reasons, Reason{Code: "server_too_slow", Track: "video", Params: map[string]any{"speed": math.Round(s*100) / 100}})
					}
				}
				if !hevc {
					track.KeepUp = keepUpRungs(in, *v, track, t.MaxWidth, t.MaxHeight)
				}
				if v.HDR != "" && v.HDR != ma.SDR {
					track.ToneMap = true
					// The picture does not stay HDR: this reason says it, and why, alone.
					reasons = slices.DeleteFunc(reasons, func(r Reason) bool { return r.Code == "hdr_unsupported" })
					reasons = append(reasons, Reason{Code: "hdr_tone_mapped", Track: "video", Params: map[string]any{"hdr_format": string(v.HDR)}})
				}
			}
		} else {
			videoCopied = true
		}
		plan.Tracks = append(plan.Tracks, track)
		plan.Reasons = append(plan.Reasons, reasons...)
	}

	// Audio: the chosen stream, else the default one, else the first.
	var audioTrack *Track
	var audioRule *AudioRule
	var audioStream *ma.Stream
	if a := first(in.Streams, ma.Audio, in.Audio); a != nil {
		idx := a.Index
		plan.Audio = &idx
		audioStream = a
		// A player given the file plays its default track: another choice
		// needs the server to select it.
		if def := first(in.Streams, ma.Audio, nil); def != nil && def.Index != a.Index && containerOK && !prof.SelectsAudio {
			containerOK = false
			plan.Reasons = append(plan.Reasons, Reason{Code: "audio_track_selection", Track: "audio",
				Params: map[string]any{"stream": a.Index}})
		}
		var rule *AudioRule
		for i := range arules {
			if arules[i].Codec == a.Codec && usable(arules[i].Support) {
				rule = &arules[i]
				break
			}
		}
		action := "copy"
		switch {
		case rule == nil:
			action = "transcode"
			plan.Reasons = append(plan.Reasons, Reason{Code: "audio_codec_unsupported", Track: "audio", Params: map[string]any{"codec": a.Codec}})
		case rule.MaxChannels > 0 && a.Channels > rule.MaxChannels:
			action = "transcode"
			plan.Reasons = append(plan.Reasons, Reason{Code: "audio_channels_unsupported", Track: "audio",
				Params: map[string]any{"channels": a.Channels, "max_channels": rule.MaxChannels}})
		default:
			use(rule.Support)
			if !slices.Contains(rule.Containers, container) {
				containerOK = false
			}
		}
		if action == "transcode" {
			transcode = true
		}
		audioRule = rule
		plan.Tracks = append(plan.Tracks, Track{Kind: "audio", Stream: a.Index, Action: action, Codec: a.Codec})
		audioTrack = &plan.Tracks[len(plan.Tracks)-1]
	}

	// Anything not delivered as is goes out in fMP4: a copied track must be
	// playable in that container too.
	if (transcode || !containerOK) && audioTrack != nil && audioTrack.Action == "copy" && audioRule != nil &&
		(audioRule.WholeFile || !slices.Contains(audioRule.Containers, fmp4)) {
		audioTrack.Action, transcode = "transcode", true
		plan.Reasons = append(plan.Reasons, Reason{Code: "audio_codec_unsupported", Track: "audio",
			Params: map[string]any{"codec": audioTrack.Codec, "container": fmp4}})
	}
	if audioTrack != nil && audioTrack.Action == "transcode" {
		// AAC keeps the channels the client accepts; object audio is lost.
		audioTrack.OutCodec = "aac"
		audioTrack.OutChannels = 2
		for _, r := range arules {
			if r.Codec == "aac" && usable(r.Support) {
				audioTrack.OutChannels = max(2, min(audioStream.Channels, r.MaxChannels))
				use(r.Support)
			}
		}
		audioTrack.Downmix = audioStream.Channels > audioTrack.OutChannels
		audioTrack.InSampleRate = audioStream.SampleRate
		// The sound's rate follows the link (AACBitrateFor): it is taken from
		// the video's share below.
		audioTrack.OutBitrate = transcoding.AACBitrateFor(audioTrack.OutChannels, maxBitrate)
		audioTrack.VoiceBoost = in.VoiceBoost && audioTrack.Downmix && audioTrack.OutChannels == 2
		if strings.Contains(strings.ToLower(audioStream.Profile), "atmos") {
			plan.Reasons = append(plan.Reasons, Reason{Code: "audio_object_metadata_dropped", Track: "audio"})
		}
	}

	// The client's limit holds the whole stream, sound included: the video
	// gets what is left. Capped alone at 90 %, a 720p for a link measured at
	// 2.9 Mb/s came with 384 kb/s of 5.1 on top, 3 Mb/s in all, and stalled at
	// its start (the Pixel, a link held to 3 Mb/s, 2026-11-27).
	var sound int64
	if audioStream != nil {
		sound = soundBitrate(audioTrack, audioStream)
	}
	if maxBitrate > 0 && audioStream != nil {
		for i := range plan.Tracks {
			if t := &plan.Tracks[i]; t.Kind == "video" && t.Action == "transcode" && t.OutBitrate > 0 {
				if share := max(maxBitrate*9/10-sound, 300000); t.OutBitrate > share {
					t.OutBitrate, t.LimitHeld = share, t.LimitHeld || clientBinds
				}
			}
		}
	}

	// Subtitles: text tracks are served beside the picture, so a chosen
	// subtitle never changes how the picture and sound are delivered.
	servable := func(s ma.Stream) bool {
		return isTextSubtitle(s) && (in.CanExtractSubtitles || in.ExternalSubtitles[s.Index] != "")
	}
	for _, s := range in.Streams {
		if servable(s) {
			plan.TextSubtitles = append(plan.TextSubtitles, TextSubtitle{Stream: s.Index, Codec: s.Codec, External: in.ExternalSubtitles[s.Index],
				Language: s.Language, Title: s.Title, Default: s.Default, Forced: s.Forced, HearingImpaired: s.HearingImpaired})
		}
	}
	if in.Subtitle != nil {
		if s := first(in.Streams, ma.Subtitle, in.Subtitle); s != nil && s.Index == *in.Subtitle {
			idx := s.Index
			plan.Subtitle = &idx
			if styled != nil && burn {
				plan.Subtitles = "burn_in"
				plan.Tracks = append(plan.Tracks, Track{Kind: "subtitle", Stream: s.Index, Action: "burn_in", Codec: s.Codec, Fonts: fonts})
			} else if servable(*s) {
				plan.Subtitles = "sidecar_webvtt"
				action := "extract"
				if in.ExternalSubtitles[s.Index] != "" {
					action = "convert"
				}
				plan.Tracks = append(plan.Tracks, Track{Kind: "subtitle", Stream: s.Index, Action: action, Codec: s.Codec})
				switch s.Codec {
				case "webvtt":
				case "ass", "ssa":
					plan.Reasons = append(plan.Reasons, Reason{Code: "subtitle_style_lost", Track: "subtitle",
						Params: map[string]any{"from": s.Codec, "to": "webvtt"}})
				default:
					plan.Reasons = append(plan.Reasons, Reason{Code: "subtitle_converted", Track: "subtitle",
						Params: map[string]any{"from": s.Codec, "to": "webvtt"}})
				}
			} else if burn {
				plan.Subtitles = "burn_in"
				plan.Tracks = append(plan.Tracks, Track{Kind: "subtitle", Stream: s.Index, Action: "burn_in", Codec: s.Codec})
			} else if bitmap != nil {
				plan.Tracks = append(plan.Tracks, Track{Kind: "subtitle", Stream: s.Index, Action: "none", Codec: s.Codec})
				plan.Reasons = append(plan.Reasons, Reason{Code: "subtitle_burn_in_unavailable", Track: "subtitle",
					Params: map[string]any{"format": s.Codec, "cause": burnBlocked}})
			} else {
				plan.Tracks = append(plan.Tracks, Track{Kind: "subtitle", Stream: s.Index, Action: "none", Codec: s.Codec})
				plan.Reasons = append(plan.Reasons, Reason{Code: "subtitle_not_yet_supported", Track: "subtitle",
					Params: map[string]any{"format": s.Codec}})
			}
		}
	}

	switch {
	case transcode:
		plan.Mode, plan.Partial = Transcode, videoCopied || first(in.Streams, ma.Video, nil) == nil
		plan.Delivery = Delivery{Protocol: "hls_fmp4"}
		if in.Arriving {
			plan.Reasons = append(plan.Reasons, Reason{Code: "file_arriving", Track: "container"})
		}
	case in.Arriving:
		// A player given the file would ask for its end, not there yet.
		plan.Mode = Remux
		plan.Delivery = Delivery{Protocol: "hls_fmp4"}
		plan.Reasons = append(plan.Reasons, Reason{Code: "file_arriving", Track: "container"})
	case !containerOK:
		plan.Mode = Remux
		plan.Delivery = Delivery{Protocol: "hls_fmp4"}
		plan.Reasons = append(plan.Reasons, Reason{Code: "container_unsupported", Track: "container",
			Params: map[string]any{"container": in.Container}})
	default:
		plan.Mode = DirectPlay
		plan.Delivery = Delivery{Protocol: "http_range", Container: container}
		use(prof.Containers[container])
	}
	if plan.Mode != DirectPlay && !in.CanConvert && plan.Blocked == "" {
		plan.Blocked = "transcoder_unavailable"
	}
	plan.Output = outputOf(in.Streams, plan.Tracks, sound, in.BitRate)
	return plan
}

// soundBitrate: what the chosen sound weighs in the stream. AAC made by a
// conversion is the rate chosen for it (Track.OutBitrate, from
// transcoding.AACBitrateFor); a copied track its
// own rate, else an AAC's for its channels, else AC-3 and E-AC-3 at their
// usual most.
func soundBitrate(t *Track, s *ma.Stream) int64 {
	switch {
	case t != nil && t.Action == "transcode" && t.OutBitrate > 0:
		return t.OutBitrate
	case t != nil && t.Action == "transcode":
		return transcoding.AACBitrate(t.OutChannels)
	case s.BitRate > 0:
		return s.BitRate
	case s.Codec == "aac":
		return transcoding.AACBitrate(s.Channels)
	}
	return 640000
}

// outputOf describes what the client receives (PlanOutput): the picture and
// the sound as they go out, and the whole stream's bitrate, picture and sound
// together, so that a player can tell how close it runs to its link. A copied
// picture without a known rate takes the file's, less the sound.
func outputOf(streams []ma.Stream, tracks []Track, sound, fileRate int64) *Output {
	stream := func(i int) *ma.Stream {
		for k := range streams {
			if streams[k].Index == i {
				return &streams[k]
			}
		}
		return nil
	}
	o := &Output{}
	var picture int64
	for _, t := range tracks {
		switch {
		case t.Kind == "video" && t.Action == "transcode":
			o.VideoCodec, o.Width, o.Height, picture = t.OutCodec, t.OutWidth, t.OutHeight, t.OutBitrate
			if t.KeepHDR {
				o.HDR = "hdr10"
			}
		case t.Kind == "video":
			if s := stream(t.Stream); s != nil {
				o.VideoCodec, o.Width, o.Height, picture = s.Codec, s.Width, s.Height, s.BitRate
				if s.HDR != "" && s.HDR != ma.SDR {
					o.HDR = string(s.HDR)
				}
			}
		case t.Kind == "audio" && t.Action == "transcode":
			o.AudioCodec, o.Channels = t.OutCodec, t.OutChannels
		case t.Kind == "audio":
			if s := stream(t.Stream); s != nil {
				o.AudioCodec, o.Channels = s.Codec, s.Channels
			}
		}
	}
	if picture == 0 && fileRate > sound {
		picture = fileRate - sound
	}
	if picture > 0 {
		o.BitrateBps = picture + sound
	}
	return o
}

// narrow intersects a profile with the client's declaration: a
// declaration removes or tightens rules, never adds any.
// provenCodecs are not promised by a browser's profile, as they depend on its
// machine. A client that has asked its own decoder says so: it plays them as they
// are instead of receiving a smaller, tone mapped copy.
var provenCodecs = map[string]VideoRule{
	"hevc": {Codec: "hevc", Profiles: []string{"main", "main 10"}, Containers: []string{"mp4"}, Support: Experimental},
}

func narrow(p Profile, c ClientCaps) ([]VideoRule, []AudioRule) {
	var vs []VideoRule
	for _, d := range c.Video {
		r, ok := provenCodecs[strings.ToLower(d.Codec)]
		if !ok || d.MaxWidth <= 0 || d.MaxHeight <= 0 || slices.ContainsFunc(p.Video, func(v VideoRule) bool { return v.Codec == r.Codec }) {
			continue
		}
		r.MaxWidth, r.MaxHeight, r.BitDepths, r.HDR = d.MaxWidth, d.MaxHeight, slices.Clone(d.BitDepths), slices.Clone(d.HDR)
		if len(r.BitDepths) == 0 {
			r.BitDepths = []int{8}
		}
		vs = append(vs, r)
	}
	for _, r := range p.Video {
		if len(c.Video) == 0 {
			vs = append(vs, r)
			continue
		}
		i := slices.IndexFunc(c.Video, func(d VideoDecl) bool { return strings.EqualFold(d.Codec, r.Codec) })
		if i < 0 {
			continue
		}
		d := c.Video[i]
		r.BitDepths = slices.Clone(r.BitDepths)
		r.HDR = slices.Clone(r.HDR)
		if d.MaxWidth > 0 && (r.MaxWidth == 0 || d.MaxWidth < r.MaxWidth) {
			r.MaxWidth = d.MaxWidth
		}
		if d.MaxHeight > 0 && (r.MaxHeight == 0 || d.MaxHeight < r.MaxHeight) {
			r.MaxHeight = d.MaxHeight
		}
		if len(d.BitDepths) > 0 {
			r.BitDepths = slices.DeleteFunc(r.BitDepths, func(b int) bool { return !slices.Contains(d.BitDepths, b) })
			if len(r.BitDepths) == 0 {
				continue
			}
		}
		r.HDR = slices.DeleteFunc(r.HDR, func(h string) bool { return !slices.Contains(d.HDR, h) })
		vs = append(vs, r)
	}
	var as []AudioRule
	for _, r := range p.Audio {
		if len(c.Audio) == 0 {
			as = append(as, r)
			continue
		}
		i := slices.IndexFunc(c.Audio, func(d AudioDecl) bool { return strings.EqualFold(d.Codec, r.Codec) })
		if i < 0 {
			continue
		}
		if m := c.Audio[i].MaxChannels; m > 0 && m < r.MaxChannels {
			r.MaxChannels = m
		}
		as = append(as, r)
	}
	return vs, as
}

// first returns the chosen stream of a kind when want is set and valid,
// else the default one, else the first.
func first(streams []ma.Stream, k ma.Kind, want *int) *ma.Stream {
	var firstOf, def *ma.Stream
	for i := range streams {
		s := &streams[i]
		if s.Kind != k {
			continue
		}
		if want != nil && s.Index == *want {
			return s
		}
		if firstOf == nil {
			firstOf = s
		}
		if s.Default && def == nil {
			def = s
		}
	}
	if def != nil {
		return def
	}
	return firstOf
}

func lower(s []string) []string {
	out := make([]string, len(s))
	for i, x := range s {
		out[i] = strings.ToLower(x)
	}
	return out
}

// fontAttachments are the file's fonts, by stream number: TrueType and
// OpenType, as FFmpeg names them from their MIME type.
func fontAttachments(streams []ma.Stream) []int {
	var out []int
	for _, s := range streams {
		if s.Kind == ma.Attachment && (s.Codec == "ttf" || s.Codec == "otf") {
			out = append(out, s.Index)
		}
	}
	return out
}

// declaredSubtitle names a picture subtitle codec as clients declare it.
var declaredSubtitle = map[string]string{"hdmv_pgs_subtitle": "pgs", "dvb_subtitle": "dvb", "dvd_subtitle": "vobsub"}

// drawnSubtitle is the chosen subtitle when it is a picture format the
// profile's player draws from the file, and the app says it draws it: an
// older app of the same profile would show nothing.
func drawnSubtitle(prof Profile, in Input) *ma.Stream {
	if in.Subtitle == nil || len(prof.DrawsSubtitles) == 0 {
		return nil
	}
	s := first(in.Streams, ma.Subtitle, in.Subtitle)
	if s == nil || s.Index != *in.Subtitle || s.SubtitleFormat != "bitmap" || !slices.Contains(prof.DrawsSubtitles, s.Codec) ||
		!slices.Contains(lower(in.Client.Subtitles), declaredSubtitle[s.Codec]) {
		return nil
	}
	return s
}
