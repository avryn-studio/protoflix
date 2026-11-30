package playback

import (
	"maps"
	"slices"
	"strings"

	ma "protoflix/server/internal/mediaanalysis"
)

// A music file has no video: what a client plays is then wider than its video
// profile says. Direct whenever it can, which costs nothing and loses nothing.
type audioFiles struct {
	containers []string
	rules      []AudioRule
}

var pcmInWav = []string{"pcm_s16le", "pcm_s24le", "pcm_s32le", "pcm_f32le"}

func audioRules(rules []AudioRule, codecs []string, channels int, containers ...string) []AudioRule {
	for _, c := range codecs {
		rules = append(rules, AudioRule{Codec: c, MaxChannels: channels, Containers: containers, Support: Experimental})
	}
	return rules
}

func browserAudio() audioFiles {
	// mp4 as well: another container is then rewrapped, without converting.
	r := audioRules(nil, []string{"mp3"}, 2, "mp3", "mp4")
	r = audioRules(r, []string{"flac"}, 8, "flac", "ogg", "mp4")
	r = audioRules(r, []string{"aac"}, 6, "mp4")
	r = audioRules(r, []string{"vorbis"}, 6, "ogg", "webm")
	r = audioRules(r, []string{"opus"}, 8, "ogg", "mp4", "webm")
	r = audioRules(r, pcmInWav, 8, "wav")
	return audioFiles{[]string{"mp3", "flac", "ogg", "wav", "mp4"}, r}
}

func safariAudio() audioFiles {
	r := audioRules(nil, []string{"mp3"}, 2, "mp3", "mp4")
	r = audioRules(r, []string{"flac"}, 8, "flac", "mp4")
	r = audioRules(r, []string{"aac", "alac"}, 6, "mp4")
	r = audioRules(r, pcmInWav, 8, "wav")
	return audioFiles{[]string{"mp3", "flac", "wav", "mp4"}, r}
}

func nativeAudio() audioFiles {
	a := browserAudio()
	a.rules = audioRules(a.rules, []string{"alac"}, 8, "mp4")
	return a
}

func conservativeAudio() audioFiles {
	r := audioRules(nil, []string{"mp3"}, 2, "mp3")
	r = audioRules(r, []string{"aac"}, 2, "mp4")
	return audioFiles{[]string{"mp3", "mp4"}, r}
}

// forAudioFile widens a profile for a file with no video.
func forAudioFile(p Profile, streams []ma.Stream) Profile {
	if slices.ContainsFunc(streams, func(s ma.Stream) bool { return s.Kind == ma.Video }) {
		return p
	}
	var a audioFiles
	switch {
	case strings.Contains(p.Name, "safari"):
		a = safariAudio()
	case strings.HasPrefix(p.Name, "web-"):
		a = browserAudio()
	case strings.HasPrefix(p.Name, "android"):
		a = nativeAudio()
	default:
		a = conservativeAudio()
	}
	out := p
	out.Containers = maps.Clone(p.Containers)
	if out.Containers == nil {
		out.Containers = map[string]Support{}
	}
	for _, c := range a.containers {
		if _, ok := out.Containers[c]; !ok {
			out.Containers[c] = Experimental
		}
	}
	// First, as the first rule of a codec may be the one applied.
	out.Audio = append(slices.Clone(a.rules), p.Audio...)
	return out
}
