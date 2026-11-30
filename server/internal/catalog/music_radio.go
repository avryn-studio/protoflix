package catalog

import (
	"context"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// What the music player's queue and radio read of the library (ADR 0057).

// RadioTrack is a track with what the radio weighs: its album, genres, year,
// and the YouTube video it came from, if any.
type RadioTrack struct {
	Track       TrackRow
	AlbumTitle  string
	AlbumArtist string
	ArtistKey   string // of the album's artist
	Genres      []string
	Year        *int
	Video       string
}

// RadioQuery selects tracks of some artists (names) or genres: either matches.
type RadioQuery struct {
	Artists []string
	Genres  []string
	Limit   int
}

// SongRef is a song of YouTube to find in the library: by its video, else by
// the same artist and title within 5 s of length (ADR 0051).
type SongRef struct {
	Video, Artist, Title string
	Ms                   int64
}

// TrackPlay is a track an account played, as its playback sessions say.
type TrackPlay struct {
	TrackID   id.ID
	Artist    string // of the track
	AlbumArt  string // of the album
	At        time.Time
	PlayedMs  int64
	Completed bool
}

// RadioStore is what a music store adds for the player (sqlstore).
type RadioStore interface {
	RadioTracks(ctx context.Context, q MusicQuery, r RadioQuery) ([]RadioTrack, error)
	RadioTracksByID(ctx context.Context, q MusicQuery, ids []id.ID) (map[id.ID]RadioTrack, error)
	// TracksOfVideos answers by index of refs.
	TracksOfVideos(ctx context.Context, q MusicQuery, refs []SongRef) (map[int]RadioTrack, error)
	TrackPlays(ctx context.Context, account id.ID, before time.Time, limit int) ([]TrackPlay, error)
}

func (s *Service) radioStore() (RadioStore, bool) {
	if s.music == nil {
		return nil, false
	}
	st, ok := s.music.Store.(RadioStore)
	return st, ok
}

// RadioTracks draws tracks of some artists or genres p may browse, in a
// random order: the radio's own songs.
func (s *Service) RadioTracks(ctx context.Context, p identity.Principal, r RadioQuery) ([]RadioTrack, error) {
	st, ok := s.radioStore()
	if !ok {
		return nil, nil
	}
	q, err := s.musicQuery(ctx, p, MusicQuery{})
	if err != nil || len(q.Libs) == 0 {
		return nil, err
	}
	r.Limit = clampLimit(r.Limit, 50)
	clean := func(in []string) []string {
		var out []string
		for _, v := range in {
			if v = strings.TrimSpace(v); v != "" && len(out) < 50 {
				out = append(out, v)
			}
		}
		return out
	}
	r.Artists, r.Genres = clean(r.Artists), clean(r.Genres)
	if len(r.Artists) == 0 && len(r.Genres) == 0 {
		return nil, nil
	}
	return st.RadioTracks(ctx, q, r)
}

// RadioTracksByID reads tracks p may hear in its own lists (its private
// music included, as a playlist); the others are left out.
func (s *Service) RadioTracksByID(ctx context.Context, p identity.Principal, ids []id.ID) (map[id.ID]RadioTrack, error) {
	st, ok := s.radioStore()
	if !ok {
		return map[id.ID]RadioTrack{}, nil
	}
	q, err := s.playlistRights(ctx, p)
	if err != nil {
		return nil, err
	}
	return st.RadioTracksByID(ctx, q, ids)
}

// TracksOfVideos finds, of YouTube songs, those already in a library p may
// browse: the radio plays them from there (ADR 0057).
func (s *Service) TracksOfVideos(ctx context.Context, p identity.Principal, refs []SongRef) (map[int]RadioTrack, error) {
	st, ok := s.radioStore()
	if !ok || len(refs) == 0 {
		return map[int]RadioTrack{}, nil
	}
	q, err := s.musicQuery(ctx, p, MusicQuery{})
	if err != nil {
		return nil, err
	}
	if len(q.Libs) == 0 {
		return map[int]RadioTrack{}, nil
	}
	return st.TracksOfVideos(ctx, q, refs)
}

// TrackPlays lists the tracks p played before a time, the latest first.
func (s *Service) TrackPlays(ctx context.Context, p identity.Principal, before time.Time, limit int) ([]TrackPlay, error) {
	st, ok := s.radioStore()
	if !ok || p.Peer != "" {
		return nil, nil
	}
	return st.TrackPlays(ctx, p.AccountID, before, min(max(limit, 1), 5000))
}

// MusicCoverURL is where the cover of an album is read.
func MusicCoverURL(album id.ID) string {
	return "/api/v1/music/albums/" + id.Encode(id.Item, album) + "/cover"
}

// TrackFormat says what a track is, as the album pages do.
func TrackFormat(t TrackRow) *AudioFormat {
	if t.Codec == "" {
		return nil
	}
	return audioFormat(t)
}
