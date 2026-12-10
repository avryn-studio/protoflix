package main

import (
	"context"
	"strings"

	"protoflix/server/internal/downloads/ytmusicwire"
)

// lyricsMax bounds the lines kept: words, not a book.
const lyricsMax = 400

// lyrics reads the words YouTube Music shows for a song: the player's
// "Lyrics" tab names a page (MPLYt…), whose shelf holds them as one text.
func (c *Client) lyrics(ctx context.Context, videoID string) (ytmusicwire.Lyrics, error) {
	v, err := c.music(ctx, "next", map[string]any{"videoId": videoID, "isAudioOnly": true})
	if err != nil {
		return ytmusicwire.Lyrics{}, err
	}
	page := ""
	for _, tab := range all(v, "tabRenderer") {
		if id := str(tab, "endpoint", "browseEndpoint", "browseId"); strings.HasPrefix(id, "MPLYt") {
			page = id
			break
		}
	}
	if page == "" {
		return ytmusicwire.Lyrics{}, &errRefused{"pas de paroles pour ce titre"}
	}
	b, err := c.music(ctx, "browse", map[string]any{"browseId": page})
	if err != nil {
		return ytmusicwire.Lyrics{}, err
	}
	return lyricsOf(b)
}

// lyricsOf reads the shelf of a lyrics page.
func lyricsOf(v any) (ytmusicwire.Lyrics, error) {
	shelves := all(v, "musicDescriptionShelfRenderer")
	if len(shelves) == 0 {
		return ytmusicwire.Lyrics{}, &errRefused{"pas de paroles pour ce titre"}
	}
	text := strings.ReplaceAll(runs(at(shelves[0], "description")), "\r\n", "\n")
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		if len(lines) == lyricsMax {
			break
		}
		lines = append(lines, strings.TrimSpace(l))
	}
	if len(lines) == 0 || len(lines) == 1 && lines[0] == "" {
		return ytmusicwire.Lyrics{}, &errRefused{"pas de paroles pour ce titre"}
	}
	src := strings.TrimSpace(runs(at(shelves[0], "footer")))
	src = strings.TrimSpace(strings.TrimPrefix(src, "Source:"))
	return ytmusicwire.Lyrics{Lines: lines, Source: src}, nil
}
