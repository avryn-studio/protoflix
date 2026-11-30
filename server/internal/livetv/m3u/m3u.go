// Package m3u reads extended M3U playlists (IPTV): a mechanism of the server,
// shared by the playlists of Live TV and the card « Lire une liste M3U » of
// the modules made without code.
package m3u

import (
	"bufio"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Entry is one channel of an M3U playlist.
type Entry struct {
	Name    string
	Number  int    // tvg-chno, 0 when absent
	GuideID string // tvg-id: the XMLTV channel id
	Logo    string // tvg-logo (http/https)
	Group   string // group-title or #EXTGRP
	URL     string // stream (http/https)
	// Variants are a module's several qualities of the stream, best first; the
	// first is URL. None: URL alone, of quality "auto".
	Variants []Variant
}

// Variant is one quality of a stream: uhd, hd, sd, ld or auto.
type Variant struct {
	Quality string
	URL     string
}

// Playlist is a parsed M3U playlist.
type Playlist struct {
	// GuideURL comes from the header (url-tvg / x-tvg-url), if any.
	GuideURL string
	Entries  []Entry
	// Skipped counts entries refused (non-http stream, no name…).
	Skipped int
}

// MaxEntries bounds a playlist: IPTV lists of tens of thousands
// of entries exist; they are refused rather than half-imported.
const MaxEntries = 5000

var m3uAttr = regexp.MustCompile(`([A-Za-z0-9_-]+)="([^"]*)"`)

// Parse reads an extended M3U playlist. Streams must be http(s); other
// schemes (file, udp, rtmp…) are skipped.
func Parse(r io.Reader) (Playlist, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 256<<10)
	var (
		pl      Playlist
		pending *Entry
		group   string
		first   = true
	)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if first {
			line = strings.TrimPrefix(line, "\ufeff")
			first = false
		}
		switch {
		case line == "":
		case strings.HasPrefix(line, "#EXTM3U"):
			for _, m := range m3uAttr.FindAllStringSubmatch(line, -1) {
				if k := strings.ToLower(m[1]); (k == "url-tvg" || k == "x-tvg-url") && pl.GuideURL == "" {
					// Several guides may be listed, comma-separated: the first one.
					g, _, _ := strings.Cut(m[2], ",")
					if HTTPURL(strings.TrimSpace(g)) {
						pl.GuideURL = strings.TrimSpace(g)
					}
				}
			}
		case strings.HasPrefix(line, "#EXTINF:"):
			e := Entry{}
			head, name := splitExtinf(line)
			e.Name = clip(name, 128)
			for _, m := range m3uAttr.FindAllStringSubmatch(head, -1) {
				v := strings.TrimSpace(m[2])
				switch strings.ToLower(m[1]) {
				case "tvg-id":
					e.GuideID = clip(v, 128)
				case "tvg-name":
					if e.Name == "" {
						e.Name = clip(v, 128)
					}
				case "tvg-logo":
					if HTTPURL(v) {
						e.Logo = clip(v, 1000)
					}
				case "group-title":
					e.Group = clip(v, 64)
				case "tvg-chno", "channel-number":
					if n, err := strconv.Atoi(v); err == nil && n > 0 && n < 100000 {
						e.Number = n
					}
				}
			}
			pending = &e
			group = ""
		case strings.HasPrefix(line, "#EXTGRP:"):
			group = clip(strings.TrimSpace(strings.TrimPrefix(line, "#EXTGRP:")), 64)
		case strings.HasPrefix(line, "#"):
		default:
			if pending == nil {
				continue // a bare URL without #EXTINF: no name to show
			}
			e := *pending
			pending = nil
			if e.Group == "" {
				e.Group = group
			}
			if !HTTPURL(line) || e.Name == "" {
				pl.Skipped++
				continue
			}
			e.URL = clip(line, 2000)
			if len(pl.Entries) >= MaxEntries {
				return pl, fmt.Errorf("m3u: playlist has more than %d channels", MaxEntries)
			}
			pl.Entries = append(pl.Entries, e)
		}
	}
	return pl, sc.Err()
}

// splitExtinf splits `#EXTINF:-1 tvg-id="x" group-title="a, b",Name` into the
// attribute part and the name, ignoring commas inside quoted values.
func splitExtinf(line string) (head, name string) {
	inQuote := false
	for i, r := range line {
		switch r {
		case '"':
			inQuote = !inQuote
		case ',':
			if !inQuote {
				return line[:i], strings.TrimSpace(line[i+1:])
			}
		}
	}
	return line, ""
}

func HTTPURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut]
}
