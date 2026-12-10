package musicplayer

import (
	"context"
	"errors"
	"sort"
	"strings"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// What a launch plays (ADR 0057 §1).

// artistTop: the songs "Tout lire" plays of an artist before the radio.
const artistTop = 20

// resolve reads what a context plays, whether the radio may follow it, and
// the song the radio starts from.
func (s *Service) resolve(ctx context.Context, p identity.Principal, ref ContextRef) (Context, []Song, Song, error) {
	c := Context{Kind: ref.Kind, ID: ref.ID}
	library := publicID.MatchString(ref.ID)
	if !library && ref.Kind != KindLiked && !ytPage.MatchString(ref.ID) {
		return c, nil, Song{}, errInvalid("context.id: malformed")
	}
	var songs []Song
	var err error
	switch ref.Kind {
	case KindTrack, KindRadio:
		c.Kind, c.Radio = ref.Kind, true
		songs, err = s.seedSongs(ctx, p, ref)
		if err == nil && len(songs) > 0 {
			c.Title = songs[0].Title
		}
	case KindAlbum:
		c.Radio = true
		if library {
			songs, c.Title, err = s.libraryAlbum(ctx, p, ref.ID)
		} else {
			songs, c.Title, _, err = s.youTubePage(ctx, p, ref.ID)
		}
	case KindPlaylist:
		if library {
			songs, c.Title, err = s.libraryPlaylist(ctx, p, ref.ID)
		} else {
			var owned bool
			songs, c.Title, owned, err = s.youTubePage(ctx, p, ref.ID)
			// The user's own plays alone; editorial ones, and those made by
			// others, are followed by the radio (decided by the user).
			c.Radio = !owned && ref.ID != "VLLM"
			c.Mix = ytmusicwire.IsMix(ref.ID)
		}
	case KindLiked:
		c.ID, c.Title = "", "Titres aimés"
		songs, _, err = s.likedSongs(ctx, p, 0)
	case KindArtist:
		c.Radio = true
		if library {
			songs, c.Title, err = s.libraryArtist(ctx, p, ref.ID)
		} else {
			songs, c.Title, _, err = s.youTubePage(ctx, p, ref.ID)
			if len(songs) > artistTop {
				songs = songs[:artistTop]
			}
		}
	default:
		return c, nil, Song{}, errInvalid("context.kind: track, album, playlist, artist, liked or radio")
	}
	if err != nil {
		return c, nil, Song{}, err
	}
	var seed Song
	switch {
	case len(songs) == 0:
	case c.Kind == KindAlbum:
		seed = songs[len(songs)-1] // the radio of its last song
	default:
		seed = songs[0]
	}
	return c, songs, seed, nil
}

// seedSongs: a song alone, or the song a radio starts from (a track, an
// album's last track, an artist's first, a video).
func (s *Service) seedSongs(ctx context.Context, p identity.Principal, ref ContextRef) ([]Song, error) {
	if !publicID.MatchString(ref.ID) {
		meta := SongMeta{VideoID: ref.ID}
		if ref.Song != nil {
			meta = *ref.Song
			meta.VideoID, meta.TrackID = ref.ID, ""
		}
		return s.songsOf(ctx, p, []SongMeta{meta})
	}
	switch {
	case strings.HasPrefix(ref.ID, string(id.Item)+"_"):
		songs, err := s.songsOf(ctx, p, []SongMeta{{TrackID: ref.ID}})
		if err != nil || len(songs) > 0 || ref.Kind != KindRadio {
			return songs, err
		}
		album, _, err := s.libraryAlbum(ctx, p, ref.ID)
		if err != nil || len(album) == 0 {
			return nil, err
		}
		return album[len(album)-1:], nil
	case strings.HasPrefix(ref.ID, string(id.Artist)+"_") && ref.Kind == KindRadio:
		top, _, err := s.libraryArtist(ctx, p, ref.ID)
		if err != nil || len(top) == 0 {
			return nil, err
		}
		return top[:1], nil
	}
	return nil, errInvalid("context.id: a track, an album, an artist or a video expected")
}

// tracksInOrder reads library tracks, in this order; one that cannot be heard
// now stays, unavailable. Those p may not hear are left out.
func (s *Service) tracksInOrder(ctx context.Context, p identity.Principal, ids []id.ID) ([]Song, error) {
	rows, err := s.o.Library.RadioTracksByID(ctx, p, ids)
	if err != nil {
		return nil, err
	}
	var out []Song
	for _, t := range ids {
		if r, ok := rows[t]; ok {
			out = append(out, songOfTrack(r))
		}
	}
	return out, nil
}

func notFound(err error) error {
	if errors.Is(err, catalog.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

func (s *Service) libraryAlbum(ctx context.Context, p identity.Principal, enc string) ([]Song, string, error) {
	album, err := id.Decode(id.Item, enc)
	if err != nil {
		return nil, "", errInvalid("context.id: malformed")
	}
	d, err := s.o.Library.AlbumOf(ctx, p, album)
	if err != nil {
		return nil, "", notFound(err)
	}
	ids := make([]id.ID, 0, len(d.Tracks))
	for _, t := range d.Tracks {
		if tid, err := id.Decode(id.Item, t.ID); err == nil {
			ids = append(ids, tid)
		}
	}
	songs, err := s.tracksInOrder(ctx, p, ids)
	return songs, d.Title, err
}

func (s *Service) libraryPlaylist(ctx context.Context, p identity.Principal, enc string) ([]Song, string, error) {
	pl, err := id.Decode(id.Playlist, enc)
	if err != nil {
		return nil, "", errInvalid("context.id: malformed")
	}
	d, err := s.o.Library.PlaylistOf(ctx, p, pl)
	if err != nil {
		return nil, "", notFound(err)
	}
	ids := make([]id.ID, 0, len(d.Entries))
	for _, e := range d.Entries {
		if tid, err := id.Decode(id.Item, e.Track.ID); err == nil {
			ids = append(ids, tid)
		}
	}
	songs, err := s.tracksInOrder(ctx, p, ids)
	return songs, d.Name, err
}

// libraryArtist: the artist's songs this account plays most, then the others
// from the latest album on, artistTop at most.
func (s *Service) libraryArtist(ctx context.Context, p identity.Principal, enc string) ([]Song, string, error) {
	artist, err := id.Decode(id.Artist, enc)
	if err != nil {
		return nil, "", errInvalid("context.id: malformed")
	}
	d, err := s.o.Library.ArtistOf(ctx, p, artist)
	if err != nil {
		return nil, "", notFound(err)
	}
	var ids []id.ID
	for i, al := range d.Albums {
		if i >= 30 {
			break
		}
		aid, err := id.Decode(id.Item, al.ID)
		if err != nil {
			continue
		}
		ad, err := s.o.Library.AlbumOf(ctx, p, aid)
		if err != nil {
			continue
		}
		for _, t := range ad.Tracks {
			if tid, err := id.Decode(id.Item, t.ID); err == nil {
				ids = append(ids, tid)
			}
		}
	}
	plays := map[string]int{}
	if ps, err := s.o.Library.TrackPlays(ctx, p, s.now(), 2000); err == nil {
		for _, tp := range ps {
			plays[id.Encode(id.Item, tp.TrackID)]++
		}
	}
	if fs, err := s.o.Store.Plays(ctx, p.AccountID, 3000); err == nil {
		for _, pl := range fs {
			if strings.HasPrefix(pl.Song, "t:") && pl.counts() {
				plays[pl.Song[2:]]++
			}
		}
	}
	songs, err := s.tracksInOrder(ctx, p, ids)
	if err != nil {
		return nil, "", err
	}
	sort.SliceStable(songs, func(i, j int) bool { return plays[songs[i].TrackID] > plays[songs[j].TrackID] })
	if len(songs) > artistTop {
		songs = songs[:artistTop]
	}
	return songs, d.Name, nil
}

// youTubePage reads an album, a playlist or an artist of YouTube Music; its
// songs already in the library play from there.
func (s *Service) youTubePage(ctx context.Context, p identity.Principal, pageID string) ([]Song, string, bool, error) {
	yt := s.youtube(p)
	if yt == nil {
		return nil, "", false, ErrForbidden
	}
	page, err := yt.Page(ctx, p, pageID)
	if err != nil {
		return nil, "", false, err
	}
	songs := s.recognise(ctx, p, page.Tracks)
	return songs, page.Title, page.Owned && p.IsAdmin(), nil
}

// recognise turns songs of YouTube into the queue's: the library's when they
// are there (ADR 0057 §4), else passing ones.
func (s *Service) recognise(ctx context.Context, p identity.Principal, items []ytmusicwire.Item) []Song {
	var out []Song
	for _, sg := range s.recogniseEach(ctx, p, items) {
		if sg.Source != "" {
			out = append(out, sg)
		}
	}
	return out
}

// recogniseEach answers one song by item, empty for what cannot be played.
func (s *Service) recogniseEach(ctx context.Context, p identity.Principal, items []ytmusicwire.Item) []Song {
	if len(items) == 0 {
		return nil
	}
	refs := make([]catalog.SongRef, len(items))
	for i, it := range items {
		refs[i] = catalog.SongRef{Video: it.ID, Artist: firstNonEmpty(it.Artist, it.Subtitle), Title: it.Title, Ms: int64(it.Seconds) * 1000}
	}
	here, err := s.o.Library.TracksOfVideos(ctx, p, refs)
	if err != nil {
		here = nil
	}
	out := make([]Song, len(items))
	for i, it := range items {
		if r, ok := here[i]; ok {
			out[i] = songOfTrack(r)
		} else if it.Kind == ytmusicwire.KindTrack && videoID.MatchString(it.ID) {
			out[i] = songOfYouTube(it)
		}
	}
	return out
}

// songsOf reads songs a client names: tracks of the library, or YouTube songs
// it describes (a passing song has nothing to read it from).
func (s *Service) songsOf(ctx context.Context, p identity.Principal, metas []SongMeta) ([]Song, error) {
	var ids []id.ID
	for _, m := range metas {
		switch {
		case m.TrackID != "":
			t, err := id.Decode(id.Item, m.TrackID)
			if err != nil {
				return nil, errInvalid("track_id: malformed")
			}
			ids = append(ids, t)
		case m.VideoID != "":
			if !videoID.MatchString(m.VideoID) {
				return nil, errInvalid("video_id: malformed")
			}
			if strings.TrimSpace(m.Title) == "" || len(m.Title) > 300 || len(m.Artist) > 300 || len(m.Album) > 300 || len(m.Image) > 2000 {
				return nil, errInvalid("a YouTube song needs its title (300 characters at most)")
			}
			if m.Image != "" && !strings.HasPrefix(m.Image, "https://") {
				return nil, errInvalid("image: https address expected")
			}
		default:
			return nil, errInvalid("track_id or video_id expected")
		}
	}
	rows, err := s.o.Library.RadioTracksByID(ctx, p, ids)
	if err != nil {
		return nil, err
	}
	var videos []ytmusicwire.Item
	for _, m := range metas {
		if m.TrackID == "" {
			videos = append(videos, ytmusicwire.Item{Kind: ytmusicwire.KindTrack, ID: m.VideoID, Title: strings.TrimSpace(m.Title),
				Artist: strings.TrimSpace(m.Artist), Album: strings.TrimSpace(m.Album), Seconds: int(m.DurationMs / 1000), Image: m.Image})
		}
	}
	fromYT := s.recogniseEach(ctx, p, videos)
	ytOK := s.youtube(p) != nil
	var out []Song
	yi := 0
	for _, m := range metas {
		if m.TrackID != "" {
			t, _ := id.Decode(id.Item, m.TrackID)
			if r, ok := rows[t]; ok {
				out = append(out, songOfTrack(r))
			}
			continue
		}
		sg := fromYT[yi]
		yi++
		// Without YouTube, a song still plays when the library has it.
		if sg.Source == SourceLibrary || ytOK && sg.Source == SourceYouTube {
			out = append(out, sg)
		}
	}
	if len(out) == 0 && len(videos) > 0 && !ytOK {
		return nil, ErrForbidden
	}
	return out, nil
}
