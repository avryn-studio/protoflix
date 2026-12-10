package catalog

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Lyrics are a song's words (lot 6 of the player, ADR 0057), read from a file
// beside the song: « 01 - Titre.lrc » timed line by line, else « 01 -
// Titre.txt » as plain text. Nothing is fetched from elsewhere.
type Lyrics struct {
	// Synced: each line has its moment (at_ms) and the player follows them.
	Synced bool         `json:"synced"`
	Lines  []LyricsLine `json:"lines"`
	// Source names where they came from: "lrc" or "txt".
	Source string `json:"source"`
}

// LyricsLine is one line; AtMs only in synced lyrics.
type LyricsLine struct {
	AtMs *int64 `json:"at_ms,omitempty"`
	Text string `json:"text"`
}

// TrackFile is where a track's present file lies.
type TrackFile struct {
	AlbumID       id.ID
	Root, RelPath string
}

// lyricsMax bounds what is read of a lyrics file: words, not a book.
const lyricsMax = 256 << 10

// TrackLyrics reads the lyrics of a track the principal may see; ErrNotFound
// when the track has none.
func (s *Service) TrackLyrics(ctx context.Context, p identity.Principal, trackID id.ID) (Lyrics, error) {
	if s.music == nil {
		return Lyrics{}, ErrNotFound
	}
	f, err := s.music.Store.TrackFile(ctx, trackID)
	if err != nil {
		return Lyrics{}, err
	}
	if err := s.visibleAlbum(ctx, p, f.AlbumID); err != nil {
		return Lyrics{}, err
	}
	base := strings.TrimSuffix(f.RelPath, filepath.Ext(f.RelPath))
	for _, ext := range []string{".lrc", ".LRC", ".txt", ".TXT"} {
		b, err := readSmall(filepath.Join(f.Root, filepath.FromSlash(base+ext)))
		if err != nil {
			continue
		}
		var l Lyrics
		if strings.EqualFold(ext, ".lrc") {
			l = ParseLRC(string(b))
		} else {
			l = plainLyrics(string(b))
		}
		if len(l.Lines) > 0 {
			return l, nil
		}
	}
	return Lyrics{}, ErrNotFound
}

func readSmall(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, lyricsMax+1))
	if err != nil {
		return nil, err
	}
	if len(b) > lyricsMax || !utf8.Valid(b) {
		return nil, errors.New("lyrics: too long or not UTF-8")
	}
	return b, nil
}

var (
	lrcStamp = regexp.MustCompile(`\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)
	lrcTag   = regexp.MustCompile(`^\[[a-zA-Z#]+:.*\]$`)
	lrcWord  = regexp.MustCompile(`<\d{1,3}:\d{1,2}(?:[.:]\d{1,3})?>`)
)

// ParseLRC reads LRC lyrics: « [01:02.50]words », several stamps for a line
// sung again, tags ([ar:…], [offset:…]) honoured or left out. Lines without a
// stamp in a file that has some are dropped; a file without any stamp is
// plain text.
func ParseLRC(src string) Lyrics {
	src = strings.TrimPrefix(src, "\uFEFF")
	var offset int64
	var timed []LyricsLine
	var plain []string
	for _, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		stamps := lrcStamp.FindAllStringSubmatchIndex(line, -1)
		if len(stamps) == 0 || stamps[0][0] != 0 {
			if lrcTag.MatchString(line) {
				if v, ok := strings.CutPrefix(strings.ToLower(line), "[offset:"); ok {
					offset, _ = strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(v, "]")), 10, 64)
				}
				continue
			}
			plain = append(plain, line)
			continue
		}
		// The words after the last leading stamp; word stamps (enhanced LRC) left out.
		end := 0
		var ats []int64
		for _, m := range stamps {
			if m[0] != end {
				break
			}
			end = m[1]
			min, _ := strconv.ParseInt(line[m[2]:m[3]], 10, 64)
			sec, _ := strconv.ParseInt(line[m[4]:m[5]], 10, 64)
			var frac int64
			if m[6] >= 0 {
				f := line[m[6]:m[7]]
				frac, _ = strconv.ParseInt(f, 10, 64)
				for range 3 - len(f) {
					frac *= 10
				}
			}
			ats = append(ats, min*60000+sec*1000+frac)
		}
		text := strings.TrimSpace(lrcWord.ReplaceAllString(line[end:], ""))
		for _, at := range ats {
			// A positive offset shows the words sooner.
			at = max(0, at-offset)
			timed = append(timed, LyricsLine{AtMs: &at, Text: text})
		}
	}
	if len(timed) == 0 {
		return plainLyrics(strings.Join(plain, "\n"))
	}
	sort.SliceStable(timed, func(i, j int) bool { return *timed[i].AtMs < *timed[j].AtMs })
	return Lyrics{Synced: true, Lines: timed, Source: "lrc"}
}

func plainLyrics(src string) Lyrics {
	src = strings.TrimPrefix(src, "\uFEFF")
	var lines []LyricsLine
	for _, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		lines = append(lines, LyricsLine{Text: strings.TrimRight(raw, " \t")})
	}
	// No blank lines at either end.
	for len(lines) > 0 && lines[0].Text == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1].Text == "" {
		lines = lines[:len(lines)-1]
	}
	return Lyrics{Lines: lines, Source: "txt"}
}
