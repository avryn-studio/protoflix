package playback

import (
	"slices"
	"strings"
)

// Support level of a capability rule (docs/media/compatibility-matrix.md).
type Support string

// Support levels. Only validated rules serve by default; experimental ones
// when the administrator allows them; untested ones never.
const (
	Validated    Support = "validated"
	Experimental Support = "experimental"
	Untested     Support = "untested"
)

// VideoRule accepts a family of video streams.
type VideoRule struct {
	Codec      string   // ffprobe codec name: h264, hevc, vp9, av1
	Profiles   []string // ffprobe profile names, lowercased; empty: any
	MaxLevel   int      // ffprobe level (h264: 41 = 4.1; hevc: 153 = 5.1); 0: any
	MaxWidth   int
	MaxHeight  int
	BitDepths  []int
	HDR        []string // accepted HDR formats besides SDR
	Containers []string // containers in which the stream can be played as is
	Support    Support
}

// AudioRule accepts an audio codec.
type AudioRule struct {
	Codec       string
	MaxChannels int
	Containers  []string
	Support     Support
	// WholeFile is a sound played from a whole file, and refused in the pieces
	// of a converted stream: MP3 in a browser (Media Source Extensions).
	WholeFile bool
}

// Profile is a named, versioned family of clients.
type Profile struct {
	Name       string // e.g. web-chromium
	Version    int
	Containers map[string]Support // deliverable as is over HTTP Range
	Video      []VideoRule
	Audio      []AudioRule
	MaxBitrate int64 // 0: none
	// SelectsAudio: the player chooses among the file's audio tracks itself, so
	// a track other than the default one needs nothing from the server.
	SelectsAudio bool
	// DrawsSubtitles: the picture subtitle formats the player draws from the
	// file itself. Chosen in a file sent as it is, they are not burnt in.
	DrawsSubtitles []string
}

// ID is "name@version", recorded in plans.
func (p Profile) ID() string { return p.Name + "@" + itoa(p.Version) }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// The compatibility bench does not exist yet: every rule below is the
// documented expectation of the browser vendors (MDN, release notes), at
// the experimental level until measured. The profile names follow decoder
// families, not devices (playback-decision.md §3).
var (
	ex = Experimental

	h264Profiles = []string{"constrained baseline", "baseline", "main", "high"}

	nativeContainers = []string{"mp4", "matroska", "webm"}

	// What Media3 opens beside the native ones: the transport stream, AVI, the MPEG program stream.
	media3All = []string{"mp4", "matroska", "webm", "mpegts", "avi", "mpeg"}
	media3TS  = []string{"mp4", "matroska", "webm", "mpegts", "avi"}

	conservative = Profile{Name: "conservative", Version: 1,
		Containers: map[string]Support{"mp4": ex},
		Video: []VideoRule{{Codec: "h264", Profiles: h264Profiles, MaxLevel: 41, MaxWidth: 1920, MaxHeight: 1080,
			BitDepths: []int{8}, Containers: []string{"mp4"}, Support: ex}},
		Audio: []AudioRule{{Codec: "aac", MaxChannels: 2, Containers: []string{"mp4"}, Support: ex},
			{Codec: "mp3", MaxChannels: 2, Containers: []string{"mp4"}, WholeFile: true, Support: ex}},
	}

	webChromium = Profile{Name: "web-chromium", Version: 1,
		Containers: map[string]Support{"mp4": ex, "webm": ex},
		Video: []VideoRule{
			{Codec: "h264", Profiles: h264Profiles, MaxLevel: 52, MaxWidth: 4096, MaxHeight: 2304, BitDepths: []int{8}, Containers: []string{"mp4"}, Support: ex},
			{Codec: "vp9", Profiles: []string{"profile 0"}, MaxWidth: 4096, MaxHeight: 2304, BitDepths: []int{8}, Containers: []string{"mp4", "webm"}, Support: ex},
			{Codec: "av1", Profiles: []string{"main"}, MaxWidth: 4096, MaxHeight: 2304, BitDepths: []int{8, 10}, Containers: []string{"mp4", "webm"}, Support: ex},
		},
		Audio: []AudioRule{
			{Codec: "aac", MaxChannels: 6, Containers: []string{"mp4"}, Support: ex},
			{Codec: "mp3", MaxChannels: 2, Containers: []string{"mp4"}, WholeFile: true, Support: ex},
			{Codec: "opus", MaxChannels: 8, Containers: []string{"mp4", "webm"}, Support: ex},
			{Codec: "vorbis", MaxChannels: 6, Containers: []string{"webm"}, Support: ex},
			{Codec: "flac", MaxChannels: 8, Containers: []string{"mp4"}, Support: ex},
		},
	}

	webFirefox = Profile{Name: "web-firefox", Version: 1,
		Containers: map[string]Support{"mp4": ex, "webm": ex},
		Video: []VideoRule{
			{Codec: "h264", Profiles: h264Profiles, MaxLevel: 52, MaxWidth: 4096, MaxHeight: 2304, BitDepths: []int{8}, Containers: []string{"mp4"}, Support: ex},
			{Codec: "vp9", Profiles: []string{"profile 0"}, MaxWidth: 4096, MaxHeight: 2304, BitDepths: []int{8}, Containers: []string{"mp4", "webm"}, Support: ex},
			{Codec: "av1", Profiles: []string{"main"}, MaxWidth: 4096, MaxHeight: 2304, BitDepths: []int{8, 10}, Containers: []string{"mp4", "webm"}, Support: ex},
		},
		Audio: []AudioRule{
			{Codec: "aac", MaxChannels: 6, Containers: []string{"mp4"}, Support: ex},
			{Codec: "mp3", MaxChannels: 2, Containers: []string{"mp4"}, WholeFile: true, Support: ex},
			{Codec: "opus", MaxChannels: 8, Containers: []string{"mp4", "webm"}, Support: ex},
			{Codec: "vorbis", MaxChannels: 6, Containers: []string{"webm"}, Support: ex},
			{Codec: "flac", MaxChannels: 8, Containers: []string{"mp4"}, Support: ex},
		},
	}

	webSafari = Profile{Name: "web-safari", Version: 1,
		Containers: map[string]Support{"mp4": ex},
		Video: []VideoRule{
			{Codec: "h264", Profiles: h264Profiles, MaxLevel: 52, MaxWidth: 4096, MaxHeight: 2304, BitDepths: []int{8}, Containers: []string{"mp4"}, Support: ex},
			{Codec: "hevc", Profiles: []string{"main", "main 10"}, MaxLevel: 153, MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8, 10},
				HDR: []string{"hdr10", "hlg"}, Containers: []string{"mp4"}, Support: ex},
		},
		Audio: []AudioRule{
			{Codec: "aac", MaxChannels: 6, Containers: []string{"mp4"}, Support: ex},
			{Codec: "mp3", MaxChannels: 2, Containers: []string{"mp4"}, WholeFile: true, Support: ex},
			{Codec: "ac3", MaxChannels: 6, Containers: []string{"mp4"}, Support: ex},
			{Codec: "eac3", MaxChannels: 6, Containers: []string{"mp4"}, Support: ex},
			{Codec: "flac", MaxChannels: 8, Containers: []string{"mp4"}, Support: ex},
		},
	}

	// A native player (Media3) on Android TV: it opens Matroska, MP4, the transport
	// stream, AVI and the MPEG program stream itself and hands compressed audio to
	// the platform. The profile lists what the player can carry; the app declares
	// what this very set decodes, which narrows it: MPEG-2, MPEG-4 Part 2, VC-1 and
	// MP2 only where the set decodes them in hardware (TV chipsets mostly do: DVDs,
	// DVB recordings, DivX; the reference TV has MPEG-2 and MPEG-4, 2026-11-27).
	androidTV = Profile{Name: "androidtv", Version: 1, SelectsAudio: true,
		// Media3 decodes PGS, DVB and DVD subtitles of a Matroska; the app draws their pictures.
		DrawsSubtitles: []string{"hdmv_pgs_subtitle", "dvb_subtitle", "dvd_subtitle"},
		Containers:     map[string]Support{"mp4": ex, "matroska": ex, "webm": ex, "mpegts": ex, "avi": ex, "mpeg": ex},
		Video: []VideoRule{
			{Codec: "h264", Profiles: h264Profiles, MaxLevel: 52, MaxWidth: 4096, MaxHeight: 2304, BitDepths: []int{8}, Containers: media3TS, Support: ex},
			{Codec: "hevc", Profiles: []string{"main", "main 10"}, MaxLevel: 186, MaxWidth: 7680, MaxHeight: 4320, BitDepths: []int{8, 10},
				HDR: []string{"hdr10", "hlg", "hdr10plus", "dolby_vision"}, Containers: append(slices.Clone(nativeContainers), "mpegts"), Support: ex},
			{Codec: "vp9", Profiles: []string{"profile 0", "profile 2"}, MaxWidth: 7680, MaxHeight: 4320, BitDepths: []int{8, 10}, HDR: []string{"hdr10", "hlg"}, Containers: nativeContainers, Support: ex},
			{Codec: "av1", Profiles: []string{"main"}, MaxWidth: 7680, MaxHeight: 4320, BitDepths: []int{8, 10}, HDR: []string{"hdr10", "hlg"}, Containers: nativeContainers, Support: ex},
			{Codec: "mpeg2video", MaxWidth: 1920, MaxHeight: 1088, BitDepths: []int{8}, Containers: []string{"mpegts", "mpeg", "matroska"}, Support: ex},
			// Not from an AVI: Media3's AviExtractor dates each chunk by its
			// place in the file, the decoding order, so the B-frames of an XviD
			// or DivX come out with wrong times (the sound drifted from the
			// picture on the TV, and its Realtek decoder failed on another such
			// file, 2026-12-08). Remuxed, FFmpeg restores their times.
			// Simple Profile only: with the right times, the reference TV's
			// Realtek decoder throws the B-frames of an Advanced Simple Profile
			// away ("OMX_VDEC: frame dropped", two pictures in three: Lost S03
			// at about 8 frames a second, 2026-12-10). An XviD or DivX is
			// converted for the TV; the phone decodes it in its own FFmpeg.
			{Codec: "mpeg4", Profiles: []string{"simple profile"}, MaxWidth: 1920, MaxHeight: 1088, BitDepths: []int{8}, Containers: []string{"matroska", "mp4"}, Support: ex},
			// Media3 reads VC-1 from Matroska only, not from a Blu-ray's transport stream.
			{Codec: "vc1", MaxWidth: 1920, MaxHeight: 1088, BitDepths: []int{8}, Containers: []string{"matroska"}, Support: ex},
		},
		Audio: []AudioRule{
			{Codec: "aac", MaxChannels: 8, Containers: media3All, Support: ex},
			{Codec: "mp3", MaxChannels: 2, Containers: media3All, Support: ex},
			{Codec: "ac3", MaxChannels: 6, Containers: media3All, Support: ex},
			{Codec: "eac3", MaxChannels: 8, Containers: media3All, Support: ex},
			{Codec: "truehd", MaxChannels: 8, Containers: []string{"matroska"}, Support: ex},
			{Codec: "dts", MaxChannels: 8, Containers: []string{"matroska", "mp4", "mpegts", "avi", "mpeg"}, Support: ex},
			{Codec: "flac", MaxChannels: 8, Containers: nativeContainers, Support: ex},
			{Codec: "opus", MaxChannels: 8, Containers: nativeContainers, Support: ex},
			{Codec: "vorbis", MaxChannels: 8, Containers: []string{"matroska", "webm"}, Support: ex},
			{Codec: "mp2", MaxChannels: 2, Containers: []string{"mpegts", "mpeg", "matroska", "avi"}, Support: ex},
		},
	}

	// The phone and tablet app (ADR 0033) carries the same Media3 player as the TV:
	// the same rules, a name of its own so that plans and history tell them apart.
	// A phone declares no compressed audio it cannot decode, so passthrough codecs
	// fall away by its declaration, not by this profile.
	//
	// It also carries its own FFmpeg (ADR 0042): H.264 10 bits, MPEG-2, MPEG-4
	// Part 2 and VC-1 in software, MP2 sound. These rules only widen what a phone
	// may declare: one built without that FFmpeg, or too slow for it, does not
	// declare those formats, and the declaration narrows the profile as before.
	// The TV app does not decode video in software: only H.264 10 bits differs.
	androidMobile = func() Profile {
		p := androidTV
		p.Name = "android-mobile"
		p.Video = slices.Clone(androidTV.Video)
		for i, r := range p.Video {
			if r.Codec == "h264" {
				r.Profiles = append(slices.Clone(h264Profiles), "high 10")
				r.BitDepths = []int{8, 10}
				p.Video[i] = r
			}
			if r.Codec == "mpeg4" {
				r.Profiles = nil // its FFmpeg decodes the B-frames of an XviD
				p.Video[i] = r
			}
		}
		return p
	}()

	// Google's Cast receiver, the default one (CC1AD845), which the phone app sends a
	// film to (apps/mobile-android Cast): a web player on the TV that reads an MP4 or
	// WebM over HTTP, or an HLS playlist of fMP4 segments (the server's conversions).
	// No Matroska, no AVI, no transport stream. Its decoders are the device's: a
	// Chromecast up to its third generation decodes H.264 up to 1080p; HEVC, VP9 and
	// HDR come with the Ultra and the Google TV, which the phone declares by their
	// model. Sound is stereo: a TV with Cast built in refused 6-channel AAC in the
	// receiver (error 102, the reference Hyundai, 2026-12-11) and played stereo AAC;
	// the server mixes surround down to it.
	chromecast = Profile{Name: "chromecast", Version: 1,
		Containers: map[string]Support{"mp4": ex, "webm": ex},
		Video: []VideoRule{
			{Codec: "h264", Profiles: h264Profiles, MaxLevel: 42, MaxWidth: 1920, MaxHeight: 1080, BitDepths: []int{8}, Containers: []string{"mp4"}, Support: ex},
			{Codec: "hevc", Profiles: []string{"main", "main 10"}, MaxLevel: 153, MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8, 10},
				HDR: []string{"hdr10", "hlg"}, Containers: []string{"mp4"}, Support: ex},
			{Codec: "vp9", Profiles: []string{"profile 0", "profile 2"}, MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8, 10}, HDR: []string{"hdr10", "hlg"}, Containers: []string{"mp4", "webm"}, Support: ex},
		},
		Audio: []AudioRule{
			{Codec: "aac", MaxChannels: 2, Containers: []string{"mp4"}, Support: ex},
			{Codec: "mp3", MaxChannels: 2, Containers: []string{"mp4"}, WholeFile: true, Support: ex},
			{Codec: "opus", MaxChannels: 2, Containers: []string{"mp4", "webm"}, Support: ex},
			{Codec: "vorbis", MaxChannels: 2, Containers: []string{"webm"}, Support: ex},
			{Codec: "flac", MaxChannels: 2, Containers: []string{"mp4"}, Support: ex},
		},
	}

	profiles = map[string]Profile{"conservative": conservative, "web-chromium": webChromium, "web-firefox": webFirefox, "web-safari": webSafari,
		"androidtv": androidTV, "android-mobile": androidMobile, "chromecast": chromecast}
	aliases = map[string]string{"web-chrome": "web-chromium", "web-edge": "web-chromium", "web-opera": "web-chromium"}
)

// LookupProfile resolves "name@version" (or a known alias). ok is false
// for an unknown name or version: the caller falls back to conservative.
func LookupProfile(claimed string) (Profile, bool) {
	name, ver, _ := strings.Cut(strings.ToLower(strings.TrimSpace(claimed)), "@")
	if a, ok := aliases[name]; ok {
		name = a
	}
	p, ok := profiles[name]
	if !ok || (ver != "" && ver != itoa(p.Version)) {
		return conservative, false
	}
	return p, true
}
