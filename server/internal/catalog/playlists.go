package catalog

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Bounds of an account's playlists.
const (
	maxPlaylists       = 500
	maxPlaylistEntries = 5000
	maxPlaylistName    = 200
)

// Errors of playlists.
var (
	ErrPlaylistName = &Error{"validation_failed", 422, "name: between 1 and 200 characters"}
	ErrPlaylistFull = &Error{"playlist_full", 409, "too many playlists, or too many tracks in this one"}
	ErrNotATrack    = &Error{"validation_failed", 422, "track_ids: tracks you may listen to are expected"}
	ErrBadOrder     = &Error{"validation_failed", 422, "entry_ids: each entry of the playlist, once"}
)

// PlaylistRow is a playlist as stored.
type PlaylistRow struct {
	ID        id.ID
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// PlaylistEntry is a place in a playlist.
type PlaylistEntry struct {
	ID, TrackID id.ID
}

// PlaylistTrack is a track as a playlist shows it.
type PlaylistTrack struct {
	Track      TrackRow
	AlbumTitle string
}

// PlaylistStore persists playlists. Every method but TracksByID is bound to
// the account: a playlist of another is ErrNotFound.
type PlaylistStore interface {
	CreatePlaylist(ctx context.Context, account id.ID, r PlaylistRow, max int) error
	Playlists(ctx context.Context, account id.ID) ([]PlaylistRow, error)
	Playlist(ctx context.Context, account, playlistID id.ID) (PlaylistRow, error)
	RenamePlaylist(ctx context.Context, account, playlistID id.ID, name string, now time.Time) error
	DeletePlaylist(ctx context.Context, account, playlistID id.ID) error
	PlaylistEntries(ctx context.Context, account, playlistID id.ID) ([]PlaylistEntry, error)
	AddPlaylistEntries(ctx context.Context, account, playlistID id.ID, entries []PlaylistEntry, max int, now time.Time) error
	RemovePlaylistEntry(ctx context.Context, account, playlistID, entryID id.ID, now time.Time) error
	// OrderPlaylist puts these entries first, in this order; the others follow.
	OrderPlaylist(ctx context.Context, account, playlistID id.ID, entries []id.ID, now time.Time) error
	// TracksByID returns those of the tracks within q's rights.
	TracksByID(ctx context.Context, q MusicQuery, tracks []id.ID) (map[id.ID]PlaylistTrack, error)
}

// PlaylistView is a playlist in a list.
type PlaylistView struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	TrackCount int       `json:"track_count"`
	DurationMs int64     `json:"duration_ms"`
	CoverURL   *string   `json:"cover_url"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// PlaylistEntryView is a track at its place in a playlist.
type PlaylistEntryView struct {
	EntryID    string    `json:"entry_id"`
	Track      TrackView `json:"track"`
	AlbumTitle string    `json:"album_title"`
}

// PlaylistDetail is a playlist and its tracks.
type PlaylistDetail struct {
	PlaylistView
	Entries []PlaylistEntryView `json:"entries"`
}

func cleanPlaylistName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxPlaylistName || !utf8.ValidString(name) {
		return "", ErrPlaylistName
	}
	return name, nil
}

// playlistRights is what p may hear in its own lists: all it may see, its own
// private music included, as a playlist goes no further than its owner.
func (s *Service) playlistRights(ctx context.Context, p identity.Principal) (MusicQuery, error) {
	if s.music == nil {
		return MusicQuery{}, ErrNotFound
	}
	libs, err := s.visible(ctx, p)
	if err != nil {
		return MusicQuery{}, err
	}
	return MusicQuery{Libs: libs, AgeLimit: int(AgeLimitValue(string(p.Policy.AgeLimit)))}, nil
}

// visibleEntries drops what p may no longer hear, without a word: a right taken
// away leaves no title behind. The entries stay, should the right come back.
func (s *Service) visibleEntries(ctx context.Context, p identity.Principal, playlistID id.ID) ([]PlaylistEntryView, *string, int64, error) {
	q, err := s.playlistRights(ctx, p)
	if err != nil {
		return nil, nil, 0, err
	}
	entries, err := s.music.Store.PlaylistEntries(ctx, p.AccountID, playlistID)
	if err != nil {
		return nil, nil, 0, err
	}
	ids := make([]id.ID, len(entries))
	for i, e := range entries {
		ids[i] = e.TrackID
	}
	tracks, err := s.music.Store.TracksByID(ctx, q, ids)
	if err != nil {
		return nil, nil, 0, err
	}
	out := []PlaylistEntryView{}
	var cover *string
	var duration int64
	for _, e := range entries {
		t, ok := tracks[e.TrackID]
		if !ok {
			continue
		}
		out = append(out, PlaylistEntryView{EntryID: id.Encode(id.PlaylistEntry, e.ID), Track: trackView(t.Track), AlbumTitle: t.AlbumTitle})
		duration += t.Track.Duration.Milliseconds()
		if cover == nil {
			u := "/api/v1/music/albums/" + id.Encode(id.Item, t.Track.AlbumID) + "/cover"
			cover = &u
		}
	}
	return out, cover, duration, nil
}

func (s *Service) playlistView(ctx context.Context, p identity.Principal, r PlaylistRow) (PlaylistDetail, error) {
	entries, cover, duration, err := s.visibleEntries(ctx, p, r.ID)
	if err != nil {
		return PlaylistDetail{}, err
	}
	return PlaylistDetail{PlaylistView: PlaylistView{ID: id.Encode(id.Playlist, r.ID), Name: r.Name, TrackCount: len(entries),
		DurationMs: duration, CoverURL: cover, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}, Entries: entries}, nil
}

// Playlists lists the caller's, most recently changed first.
func (s *Service) Playlists(ctx context.Context, p identity.Principal) ([]PlaylistView, error) {
	if s.music == nil {
		return nil, ErrNotFound
	}
	rows, err := s.music.Store.Playlists(ctx, p.AccountID)
	if err != nil {
		return nil, err
	}
	out := make([]PlaylistView, len(rows))
	for i, r := range rows {
		d, err := s.playlistView(ctx, p, r)
		if err != nil {
			return nil, err
		}
		out[i] = d.PlaylistView
	}
	return out, nil
}

// CreatePlaylist makes an empty playlist.
func (s *Service) CreatePlaylist(ctx context.Context, p identity.Principal, name string) (PlaylistDetail, error) {
	if s.music == nil {
		return PlaylistDetail{}, ErrNotFound
	}
	name, err := cleanPlaylistName(name)
	if err != nil {
		return PlaylistDetail{}, err
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	r := PlaylistRow{ID: id.New(), Name: name, CreatedAt: now, UpdatedAt: now}
	if err := s.music.Store.CreatePlaylist(ctx, p.AccountID, r, maxPlaylists); err != nil {
		return PlaylistDetail{}, err
	}
	return s.playlistView(ctx, p, r)
}

// PlaylistOf returns a playlist of the caller.
func (s *Service) PlaylistOf(ctx context.Context, p identity.Principal, playlistID id.ID) (PlaylistDetail, error) {
	if s.music == nil {
		return PlaylistDetail{}, ErrNotFound
	}
	r, err := s.music.Store.Playlist(ctx, p.AccountID, playlistID)
	if err != nil {
		return PlaylistDetail{}, err
	}
	return s.playlistView(ctx, p, r)
}

// RenamePlaylist renames a playlist of the caller.
func (s *Service) RenamePlaylist(ctx context.Context, p identity.Principal, playlistID id.ID, name string) (PlaylistDetail, error) {
	if s.music == nil {
		return PlaylistDetail{}, ErrNotFound
	}
	name, err := cleanPlaylistName(name)
	if err != nil {
		return PlaylistDetail{}, err
	}
	if err := s.music.Store.RenamePlaylist(ctx, p.AccountID, playlistID, name, time.Now().UTC().Truncate(time.Millisecond)); err != nil {
		return PlaylistDetail{}, err
	}
	return s.PlaylistOf(ctx, p, playlistID)
}

// DeletePlaylist deletes a playlist of the caller; the music stays.
func (s *Service) DeletePlaylist(ctx context.Context, p identity.Principal, playlistID id.ID) error {
	if s.music == nil {
		return ErrNotFound
	}
	return s.music.Store.DeletePlaylist(ctx, p.AccountID, playlistID)
}

// AddToPlaylist adds tracks at the end. Nothing is added if one of them is not
// a track the caller may hear: that also says nothing of what exists.
func (s *Service) AddToPlaylist(ctx context.Context, p identity.Principal, playlistID id.ID, tracks []id.ID) (PlaylistDetail, error) {
	q, err := s.playlistRights(ctx, p)
	if err != nil {
		return PlaylistDetail{}, err
	}
	if len(tracks) == 0 || len(tracks) > maxPlaylistEntries {
		return PlaylistDetail{}, ErrNotATrack
	}
	found, err := s.music.Store.TracksByID(ctx, q, tracks)
	if err != nil {
		return PlaylistDetail{}, err
	}
	entries := make([]PlaylistEntry, len(tracks))
	for i, t := range tracks {
		if _, ok := found[t]; !ok {
			return PlaylistDetail{}, ErrNotATrack
		}
		entries[i] = PlaylistEntry{ID: id.New(), TrackID: t}
	}
	if err := s.music.Store.AddPlaylistEntries(ctx, p.AccountID, playlistID, entries, maxPlaylistEntries, time.Now().UTC().Truncate(time.Millisecond)); err != nil {
		return PlaylistDetail{}, err
	}
	return s.PlaylistOf(ctx, p, playlistID)
}

// RemoveFromPlaylist removes one place from a playlist.
func (s *Service) RemoveFromPlaylist(ctx context.Context, p identity.Principal, playlistID, entryID id.ID) (PlaylistDetail, error) {
	if s.music == nil {
		return PlaylistDetail{}, ErrNotFound
	}
	if err := s.music.Store.RemovePlaylistEntry(ctx, p.AccountID, playlistID, entryID, time.Now().UTC().Truncate(time.Millisecond)); err != nil {
		return PlaylistDetail{}, err
	}
	return s.PlaylistOf(ctx, p, playlistID)
}

// OrderPlaylist sets the order of what the caller sees: all of it, once each.
// What it may no longer hear keeps its place after, unseen.
func (s *Service) OrderPlaylist(ctx context.Context, p identity.Principal, playlistID id.ID, order []id.ID) (PlaylistDetail, error) {
	if s.music == nil {
		return PlaylistDetail{}, ErrNotFound
	}
	visible, _, _, err := s.visibleEntries(ctx, p, playlistID)
	if err != nil {
		return PlaylistDetail{}, err
	}
	want := make([]string, len(order))
	for i, e := range order {
		want[i] = id.Encode(id.PlaylistEntry, e)
	}
	have := make([]string, len(visible))
	for i, e := range visible {
		have[i] = e.EntryID
	}
	slices.Sort(want)
	slices.Sort(have)
	if !slices.Equal(want, have) {
		return PlaylistDetail{}, ErrBadOrder
	}
	if err := s.music.Store.OrderPlaylist(ctx, p.AccountID, playlistID, order, time.Now().UTC().Truncate(time.Millisecond)); err != nil {
		return PlaylistDetail{}, err
	}
	return s.PlaylistOf(ctx, p, playlistID)
}
