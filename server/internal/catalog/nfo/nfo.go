// Package nfo reads Kodi-style NFO files (movie, tvshow, episodedetails),
// as written by Kodi, Jellyfin, Emby, tinyMediaManager or Radarr/Sonarr.
//
// An NFO is untrusted input: its size is bounded, XML entities are not
// expanded beyond the predefined ones (encoding/xml does not resolve
// external entities), and every value is trimmed and length-capped. A file
// that only holds a link (an IMDb or TMDB URL, a common shortcut) yields
// the identifier and nothing else.
package nfo

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// MaxSize bounds the bytes read from an NFO file.
const MaxSize = 1 << 20

// Kind of NFO.
type Kind string

// NFO kinds.
const (
	Movie   Kind = "movie"
	TVShow  Kind = "tvshow"
	Episode Kind = "episodedetails"
	Link    Kind = "link" // only an URL with an identifier
)

// Info is what an NFO declares. Empty fields were not given.
type Info struct {
	Kind          Kind
	Title         string
	OriginalTitle string
	SortTitle     string
	Year          int
	Plot          string
	Rating        string // certification as written (e.g. "FR-12", "PG-13", "Rated R")
	Genres        []string
	Season        int               // episodes; -1 when absent
	Episode       int               // episodes; -1 when absent
	IDs           map[string]string // provider → id: tmdb, imdb, tvdb
}

// ErrNotNFO: the content is neither a known NFO nor a link.
var ErrNotNFO = errors.New("nfo: not a movie, tvshow or episode NFO")

type uniqueID struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}

type doc struct {
	XMLName       xml.Name
	Title         string     `xml:"title"`
	OriginalTitle string     `xml:"originaltitle"`
	SortTitle     string     `xml:"sorttitle"`
	Year          string     `xml:"year"`
	Premiered     string     `xml:"premiered"`
	Aired         string     `xml:"aired"`
	Plot          string     `xml:"plot"`
	Outline       string     `xml:"outline"`
	MPAA          string     `xml:"mpaa"`
	Certification string     `xml:"certification"`
	Genres        []string   `xml:"genre"`
	Season        string     `xml:"season"`
	Episode       string     `xml:"episode"`
	UniqueIDs     []uniqueID `xml:"uniqueid"`
	ID            string     `xml:"id"`
	IMDbID        string     `xml:"imdbid"`
	TMDbID        string     `xml:"tmdbid"`
	TVDbID        string     `xml:"tvdbid"`
}

var (
	imdbRe = regexp.MustCompile(`\btt\d{7,10}\b`)
	tmdbRe = regexp.MustCompile(`themoviedb\.org/(movie|tv)/(\d{1,10})`)
	yearRe = regexp.MustCompile(`^(\d{4})`)
)

// Parse reads an NFO. For episodes, the first <episodedetails> is read
// (multi-episode files carry several).
func Parse(r io.Reader) (Info, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxSize+1))
	if err != nil {
		return Info{}, err
	}
	if len(raw) > MaxSize {
		return Info{}, errors.New("nfo: file too large")
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))

	var d doc
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	dec.CharsetReader = func(charset string, in io.Reader) (io.Reader, error) {
		// Latin-1 NFOs exist; the bytes are kept as is and cleaned below.
		return in, nil
	}
	if err := dec.Decode(&d); err == nil {
		switch Kind(strings.ToLower(d.XMLName.Local)) {
		case Movie, TVShow, Episode:
			return d.info(), nil
		}
	}
	// Not XML (or another root): perhaps a bare link.
	info := Info{Kind: Link, Season: -1, Episode: -1, IDs: map[string]string{}}
	if m := imdbRe.Find(raw); m != nil {
		info.IDs["imdb"] = string(m)
	}
	if m := tmdbRe.FindSubmatch(raw); m != nil {
		info.IDs["tmdb"] = string(m[2])
	}
	if len(info.IDs) == 0 {
		return Info{}, ErrNotNFO
	}
	return info, nil
}

func (d doc) info() Info {
	in := Info{
		Kind:          Kind(strings.ToLower(d.XMLName.Local)),
		Title:         clean(d.Title, 300),
		OriginalTitle: clean(d.OriginalTitle, 300),
		SortTitle:     clean(d.SortTitle, 300),
		Plot:          clean(firstNonEmpty(d.Plot, d.Outline), 10000),
		Rating:        clean(firstNonEmpty(d.MPAA, d.Certification), 64),
		Season:        number(d.Season),
		Episode:       number(d.Episode),
		IDs:           map[string]string{},
	}
	if y := number(d.Year); y >= 1880 && y <= 2200 {
		in.Year = y
	} else if m := yearRe.FindStringSubmatch(strings.TrimSpace(firstNonEmpty(d.Premiered, d.Aired))); m != nil {
		in.Year, _ = strconv.Atoi(m[1])
	}
	seen := map[string]bool{}
	for _, g := range d.Genres {
		// "Science Fiction / Adventure" is common.
		for _, part := range strings.Split(g, "/") {
			if p := clean(part, 64); p != "" && !seen[strings.ToLower(p)] && len(in.Genres) < 20 {
				seen[strings.ToLower(p)] = true
				in.Genres = append(in.Genres, p)
			}
		}
	}
	for _, u := range d.UniqueIDs {
		setID(in.IDs, strings.ToLower(strings.TrimSpace(u.Type)), u.Value)
	}
	setID(in.IDs, "imdb", d.IMDbID)
	setID(in.IDs, "tmdb", d.TMDbID)
	setID(in.IDs, "tvdb", d.TVDbID)
	if id := strings.TrimSpace(d.ID); imdbRe.MatchString(id) {
		setID(in.IDs, "imdb", id)
	}
	return in
}

// setID keeps the first valid id per provider.
func setID(ids map[string]string, provider, value string) {
	value = strings.TrimSpace(value)
	if value == "" || ids[provider] != "" {
		return
	}
	switch provider {
	case "imdb":
		if !imdbRe.MatchString(value) {
			return
		}
		value = imdbRe.FindString(value)
	case "tmdb", "tvdb":
		if n, err := strconv.ParseInt(value, 10, 64); err != nil || n <= 0 {
			return
		}
	default:
		return // unknown providers are ignored
	}
	ids[provider] = value
}

func number(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return -1
	}
	return n
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// clean trims, drops invalid UTF-8 and control characters, and caps length.
func clean(s string, max int) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) > max {
		s = strings.ToValidUTF8(s[:max], "")
	}
	return s
}
