package catalog

import (
	"context"
	"regexp"
	"strings"
	"time"
)

// MarkerRecap is the "previously on" at the start of an episode.
const MarkerRecap = "recap"

// Cue is one subtitle of a file.
type Cue struct {
	StartMs, EndMs int64
	Text           string
}

// CueReader gives the subtitles of the start of a file, from a text track.
type CueReader func(ctx context.Context, root, rel string, stream int, length time.Duration) ([]Cue, error)

// What a recap can be. Its picture and sound are cut from earlier episodes in
// clips of a second or two, too short for a comparison of fingerprints to tell
// from a logo (measured on a season of Tulsa King); but its subtitles announce it,
// and run without a pause from the first clip to the last. A longer silence ends it.
const (
	recapRead     = 5 * time.Minute // read of each file
	recapAnnounce = 3 * time.Minute // the announcement comes before this
	recapPause    = 8 * time.Second
	minRecap      = 15 * time.Second
	maxRecap      = 3 * time.Minute
	recapMargin   = 500 * time.Millisecond // the last clip outlasts its last words
	maxAnnounce   = 80                     // characters: an announcement is not a line of dialogue
)

var (
	cueMarkup = regexp.MustCompile(`<[^>]*>|\{[^}]*\}`)
	// The words that open a recap, alone or before the show's name, as subtitlers write them.
	recapWords = regexp.MustCompile(`(?i)^\W*(?:` +
		`pr[ée]c[ée]demment(?:\s+(?:dans|sur)\s|\W*$)|dans les [ée]pisodes pr[ée]c[ée]dents|` +
		`previously(?:\s+(?:on|in)\s|\W*$)|last time on\s|` +
		`anteriormente(?:\s+en\s|\W*$)|zuvor\s+bei\s|bisher\s+bei\s|` +
		`nelle puntate precedenti|nella puntata precedente)`)
)

func announcesRecap(text string) bool {
	text = strings.Join(strings.Fields(cueMarkup.ReplaceAllString(text, "")), " ")
	return len([]rune(text)) <= maxAnnounce && recapWords.MatchString(text)
}

// findRecap finds the run of subtitles around an announcement. An announcement
// with no clear end gives nothing: a recap not offered costs a viewer less than
// a skip that swallows the story.
func findRecap(cues []Cue) (Marker, bool) {
	at := -1
	for i, c := range cues {
		if c.StartMs > recapAnnounce.Milliseconds() {
			break
		}
		if announcesRecap(c.Text) {
			at = i
			break
		}
	}
	if at < 0 {
		return Marker{}, false
	}
	pause := recapPause.Milliseconds()
	first, last := at, at
	for first > 0 && cues[first].StartMs-cues[first-1].EndMs < pause {
		first--
	}
	for last+1 < len(cues) && cues[last+1].StartMs-cues[last].EndMs < pause {
		last++
	}
	if last+1 == len(cues) {
		return Marker{}, false // still running where the reading stopped
	}
	m := Marker{MarkerRecap, cues[first].StartMs, cues[last].EndMs + recapMargin.Milliseconds()}
	if d := m.EndMs - m.StartMs; d < minRecap.Milliseconds() || d > maxRecap.Milliseconds() {
		return Marker{}, false
	}
	return m, true
}

// recapBefore is what is left of a recap once the opening has its place.
func recapBefore(recap Marker, intro Marker, hasIntro bool) (Marker, bool) {
	if hasIntro && recap.EndMs > intro.StartMs {
		recap.EndMs = intro.StartMs
		if recap.EndMs-recap.StartMs < minRecap.Milliseconds() {
			return Marker{}, false
		}
	}
	return recap, true
}
