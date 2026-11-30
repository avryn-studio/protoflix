package sqlstore_test

import (
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// What the music player reads of the library (ADR 0057): songs of an artist
// or a genre, the songs of a YouTube radio already here, and the plays.
func TestRadioReads(t *testing.T) {
	m := newMusicEnv(t)
	m.tone("Cozik/Bambins/01.opus", map[string]string{"title": "Bambins", "artist": "Cozik", "album_artist": "Cozik", "album": "Bambins", "genre": "Rap", "youtube": "aaaaaaaaaa1"})
	m.tone("Cozik/Bambins/02.opus", map[string]string{"title": "Océan", "artist": "Cozik", "album_artist": "Cozik", "album": "Bambins", "genre": "Rap"})
	m.tone("Nekfeu/Feu/01.opus", map[string]string{"title": "Égérie", "artist": "Nekfeu", "album_artist": "Nekfeu", "album": "Feu", "genre": "Rap"})
	m.tone("Bach/Suites/01.flac", map[string]string{"title": "Prélude", "artist": "Bach", "album_artist": "Bach", "album": "Suites", "genre": "Classique"})
	m.sync()
	me := m.account(identity.AgeNone)
	svc := m.svc

	rows, err := svc.RadioTracks(m.ctx, me, catalog.RadioQuery{Artists: []string{"cozik"}, Limit: 10})
	if err != nil || len(rows) != 2 {
		t.Fatalf("by artist: %d %v", len(rows), err)
	}
	for _, r := range rows {
		if r.AlbumTitle != "Bambins" || r.ArtistKey != catalog.ArtistKey("Cozik") || len(r.Genres) != 1 || !r.Track.Available {
			t.Errorf("row: %+v", r)
		}
	}
	rows, _ = svc.RadioTracks(m.ctx, me, catalog.RadioQuery{Genres: []string{"rap"}, Limit: 10})
	if len(rows) != 3 {
		t.Errorf("by genre: %d", len(rows))
	}
	if rows, _ := svc.RadioTracks(m.ctx, me, catalog.RadioQuery{}); len(rows) != 0 {
		t.Errorf("nothing asked: %d", len(rows))
	}

	got, err := svc.TracksOfVideos(m.ctx, me, []catalog.SongRef{
		{Video: "aaaaaaaaaa1"}, // its video
		{Video: "zzzzzzzzzz1", Artist: "NEKFEU", Title: "égérie", Ms: 2500},  // same artist and title
		{Video: "zzzzzzzzzz2", Artist: "Nekfeu", Title: "Égérie", Ms: 60000}, // a live of the same name
		{Video: "zzzzzzzzzz3", Artist: "Quelqu'un", Title: "Océan"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Track.Title != "Bambins" || got[0].Video != "aaaaaaaaaa1" || got[1].Track.Title != "Égérie" || len(got) != 2 {
		t.Fatalf("songs here: %+v", got)
	}

	byID, err := svc.RadioTracksByID(m.ctx, me, []id.ID{got[0].Track.ID, id.New()})
	if err != nil || len(byID) != 1 || byID[got[0].Track.ID].Video != "aaaaaaaaaa1" {
		t.Fatalf("by id: %+v %v", byID, err)
	}

	// A play: a session of a track.
	var file, version []byte
	if err := m.db.Reader().QueryRowContext(m.ctx, `SELECT f.id, v.id FROM media_files f JOIN media_versions v ON v.id = f.version_id
JOIN editions e ON e.id = v.edition_id WHERE e.item_id = ?`, got[1].Track.ID.Bytes()).Scan(&file, &version); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour).UnixMilli()
	if _, err := m.db.Writer().ExecContext(m.ctx, `INSERT INTO playback_sessions (id, account_id, item_id, version_id, file_id, mode, plan, state, network,
position_ms, completed, started_at, last_activity_at) VALUES (?, ?, ?, ?, ?, 'direct_play', '{}', 'completed', 'local', 2000, 1, ?, ?)`,
		id.New().Bytes(), me.AccountID.Bytes(), got[1].Track.ID.Bytes(), version, file, at, at); err != nil {
		t.Fatal(err)
	}
	plays, err := svc.TrackPlays(m.ctx, me, time.Now(), 10)
	if err != nil || len(plays) != 1 || plays[0].Artist != "Nekfeu" || !plays[0].Completed || plays[0].TrackID != got[1].Track.ID {
		t.Fatalf("plays: %+v %v", plays, err)
	}
	if plays, _ := svc.TrackPlays(m.ctx, me, time.Now().Add(-2*time.Hour), 10); len(plays) != 0 {
		t.Errorf("before: %+v", plays)
	}
}
