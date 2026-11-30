package main

import (
	"context"
	"sync"

	"protoflix/server/internal/downloads/ytmusicwire"
)

// What YouTube Music calls music among the videos of YouTube: a song (ATV),
// an official clip (OMV), a label's upload. A vlog, a game, a podcast is
// UGC or PODCAST_EPISODE: the account's history, likes and playlists hold
// them, and a song must never chain into one.
var musicTypes = map[string]bool{
	"MUSIC_VIDEO_TYPE_ATV":                   true,
	"MUSIC_VIDEO_TYPE_OMV":                   true,
	"MUSIC_VIDEO_TYPE_OFFICIAL_SOURCE_MUSIC": true,
}

// kinds remembers the answer for each video: it does not change.
var kinds = struct {
	sync.Mutex
	music map[string]bool
}{music: map[string]bool{}}

// isMusic asks YouTube Music what a video is; ok is false when it could not
// say (then the video is kept: a network failure must not empty a list).
func (c *Client) isMusic(ctx context.Context, videoID string) (music, ok bool) {
	kinds.Lock()
	m, known := kinds.music[videoID]
	kinds.Unlock()
	if known {
		return m, true
	}
	v, err := c.music(ctx, "next", map[string]any{"videoId": videoID, "isAudioOnly": true})
	if err != nil {
		return false, false
	}
	kind := ""
	for _, p := range all(v, "playlistPanelVideoRenderer") {
		if str(p, "videoId") != videoID {
			continue
		}
		for _, t := range all(p, "musicVideoType") {
			if s, _ := t.(string); s != "" {
				kind = s
				break
			}
		}
		break
	}
	if kind == "" {
		return false, false
	}
	m = musicTypes[kind]
	kinds.Lock()
	if len(kinds.music) > 20000 {
		clear(kinds.music)
	}
	kinds.music[videoID] = m
	kinds.Unlock()
	return m, true
}

// onlyMusic keeps the songs of a list of the account (and whatever is not a
// song: a playlist, an album), in order. Asked a few at a time.
func (c *Client) onlyMusic(ctx context.Context, items []Item) []Item {
	keep := make([]bool, len(items))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, it := range items {
		if it.Kind != ytmusicwire.KindTrack {
			keep[i] = true
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			m, ok := c.isMusic(ctx, it.ID)
			keep[i] = m || !ok
		}()
	}
	wg.Wait()
	out := items[:0:0]
	for i, it := range items {
		if keep[i] {
			out = append(out, it)
		}
	}
	return out
}
