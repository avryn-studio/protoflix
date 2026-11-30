package naming

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Track is what the path of an audio file says, for files without tags:
// Artist/Album (1999)/CD2/03 - Title.flac.
type Track struct {
	Artist, Album, Title string
	Year, Disc, Number   int
}

var (
	discDir       = regexp.MustCompile(`(?i)^(?:cd|disc|disk|disque)[ ._-]*(\d{1,2})$`)
	albumYearEnd  = regexp.MustCompile(`^(.+?)[ ._-]*[(\[]((?:19|20)\d{2})[)\]]$`)
	albumYearHead = regexp.MustCompile(`^[(\[]?((?:19|20)\d{2})[)\]]?[ ._-]+(.+)$`)
	discAndTrack  = regexp.MustCompile(`^(\d{1,2})[-.](\d{1,3})[ ._-]+(.+)$`)
	numberedTrack = regexp.MustCompile(`^(\d{1,3})[ ._)-]+(.+)$`)
)

// ParseTrack reads a track from a path relative to the root of a source.
func ParseTrack(rel string) Track {
	var t Track
	dir, file := path.Split(strings.ReplaceAll(rel, "\\", "/"))
	base := strings.TrimSpace(strings.TrimSuffix(file, path.Ext(file)))
	dirs := []string{}
	for _, d := range strings.Split(strings.Trim(dir, "/"), "/") {
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	if n := len(dirs); n > 0 {
		if m := discDir.FindStringSubmatch(dirs[n-1]); m != nil {
			t.Disc, _ = strconv.Atoi(m[1])
			dirs = dirs[:n-1]
		}
	}
	if n := len(dirs); n > 0 {
		t.Album = dirs[n-1]
		if m := albumYearEnd.FindStringSubmatch(t.Album); m != nil {
			t.Album = m[1]
			t.Year, _ = strconv.Atoi(m[2])
		} else if m := albumYearHead.FindStringSubmatch(t.Album); m != nil {
			t.Year, _ = strconv.Atoi(m[1])
			t.Album = m[2]
		}
		if n > 1 {
			t.Artist = dirs[n-2]
		}
	}
	t.Title = base
	if m := discAndTrack.FindStringSubmatch(base); m != nil {
		disc, _ := strconv.Atoi(m[1])
		if t.Disc == 0 {
			t.Disc = disc
		}
		t.Number, _ = strconv.Atoi(m[2])
		t.Title = m[3]
	} else if m := numberedTrack.FindStringSubmatch(base); m != nil {
		t.Number, _ = strconv.Atoi(m[1])
		t.Title = m[2]
	}
	if a, title, ok := strings.Cut(t.Title, " - "); ok && strings.TrimSpace(title) != "" {
		// "Artist - Title": the artist of the folders is often the same.
		a = strings.TrimSpace(a)
		if t.Artist == "" {
			t.Artist = a
			t.Title = title
		} else if Key(a) == Key(t.Artist) {
			t.Title = title
		}
	}
	t.Title = strings.TrimSpace(t.Title)
	if t.Title == "" {
		t.Title = base
	}
	return t
}
