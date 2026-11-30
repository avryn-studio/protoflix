package sqlstore_test

import (
	"errors"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

func playlistTitles(d catalog.PlaylistDetail) []string {
	out := []string{}
	for _, e := range d.Entries {
		out = append(out, e.Track.Title)
	}
	return out
}

func same(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestPlaylists(t *testing.T) {
	m := newMusicEnv(t)
	for _, n := range []string{"Un", "Deux", "Trois"} {
		m.tone("Album/"+n+".mp3", map[string]string{"title": n, "album": "Album", "artist": "Artiste"})
	}
	m.sync()
	svc := m.svc
	me := m.account(identity.AgeNone)
	other := m.account(identity.AgeNone)
	page, err := svc.Albums(m.ctx, me, catalog.MusicQuery{Limit: 10}, "")
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("%+v %v", page, err)
	}
	album, err := id.Decode(id.Item, page.Items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	ad, err := svc.AlbumOf(m.ctx, me, album)
	if err != nil {
		t.Fatal(err)
	}
	track := map[string]id.ID{}
	for _, tv := range ad.Tracks {
		track[tv.Title], _ = id.Decode(id.Item, tv.ID)
	}

	for _, bad := range []string{"", "   "} {
		if _, err := svc.CreatePlaylist(m.ctx, me, bad); !errors.Is(err, catalog.ErrPlaylistName) {
			t.Errorf("name %q: %v", bad, err)
		}
	}
	p, err := svc.CreatePlaylist(m.ctx, me, "  En voiture ")
	if err != nil || p.Name != "En voiture" || p.CoverURL != nil || len(p.Entries) != 0 {
		t.Fatalf("%+v %v", p, err)
	}
	pid, _ := id.Decode(id.Playlist, p.ID)

	d, err := svc.AddToPlaylist(m.ctx, me, pid, []id.ID{track["Deux"], track["Un"], track["Deux"]})
	if err != nil || !same(playlistTitles(d), []string{"Deux", "Un", "Deux"}) {
		t.Fatalf("a track may come twice: %v %v", playlistTitles(d), err)
	}
	if d.TrackCount != 3 || d.DurationMs < 5000 || d.CoverURL == nil || d.Entries[0].AlbumTitle != "Album" {
		t.Errorf("%+v", d.PlaylistView)
	}
	if _, err := svc.AddToPlaylist(m.ctx, me, pid, []id.ID{album}); !errors.Is(err, catalog.ErrNotATrack) {
		t.Errorf("an album is not a track: %v", err)
	}
	if _, err := svc.AddToPlaylist(m.ctx, me, pid, []id.ID{id.New()}); !errors.Is(err, catalog.ErrNotATrack) {
		t.Errorf("unknown track: %v", err)
	}

	// Order: what is seen, each once.
	entry := func(i int) id.ID {
		e, err := id.Decode(id.PlaylistEntry, d.Entries[i].EntryID)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	e0, e1, e2 := entry(0), entry(1), entry(2)
	d2, err := svc.OrderPlaylist(m.ctx, me, pid, []id.ID{e1, e2, e0})
	if err != nil || !same(playlistTitles(d2), []string{"Un", "Deux", "Deux"}) {
		t.Fatalf("%v %v", playlistTitles(d2), err)
	}
	for _, bad := range [][]id.ID{{e1, e2}, {e1, e2, e2}, {e1, e2, id.New()}} {
		if _, err := svc.OrderPlaylist(m.ctx, me, pid, bad); !errors.Is(err, catalog.ErrBadOrder) {
			t.Errorf("order %v: %v", bad, err)
		}
	}
	d3, err := svc.RemoveFromPlaylist(m.ctx, me, pid, e2)
	if err != nil || d3.TrackCount != 2 {
		t.Fatalf("%+v %v", d3.PlaylistView, err)
	}
	if _, err := svc.RemoveFromPlaylist(m.ctx, me, pid, e2); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("twice: %v", err)
	}
	if d4, err := svc.RenamePlaylist(m.ctx, me, pid, "Autre nom"); err != nil || d4.Name != "Autre nom" {
		t.Errorf("%+v %v", d4.PlaylistView, err)
	}

	// Nobody else's, administrators included.
	for _, who := range []identity.Principal{other, m.admin} {
		if _, err := svc.PlaylistOf(m.ctx, who, pid); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("read: %v", err)
		}
		if _, err := svc.RenamePlaylist(m.ctx, who, pid, "Volée"); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("rename: %v", err)
		}
		if _, err := svc.AddToPlaylist(m.ctx, who, pid, []id.ID{track["Un"]}); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("add: %v", err)
		}
		if _, err := svc.OrderPlaylist(m.ctx, who, pid, nil); !errors.Is(err, catalog.ErrNotFound) && err != nil {
			t.Errorf("order: %v", err)
		}
		if _, err := svc.RemoveFromPlaylist(m.ctx, who, pid, e0); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("remove: %v", err)
		}
		if err := svc.DeletePlaylist(m.ctx, who, pid); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("delete: %v", err)
		}
		if list, err := svc.Playlists(m.ctx, who); err != nil || len(list) != 0 {
			t.Errorf("list: %+v %v", list, err)
		}
	}

	// A right taken away leaves nothing to read, and the entry comes back with it.
	shut := me
	shut.Policy.AllLibraries = false
	shut.Policy.LibraryIDs = nil
	d5, err := svc.PlaylistOf(m.ctx, shut, pid)
	if err != nil || d5.TrackCount != 0 || len(d5.Entries) != 0 || d5.CoverURL != nil {
		t.Fatalf("no right: %+v %v", d5, err)
	}
	if _, err := svc.AddToPlaylist(m.ctx, shut, pid, []id.ID{track["Un"]}); !errors.Is(err, catalog.ErrNotATrack) {
		t.Errorf("adding what it may not hear: %v", err)
	}
	if d6, err := svc.PlaylistOf(m.ctx, me, pid); err != nil || d6.TrackCount != 2 {
		t.Errorf("right back: %+v %v", d6.PlaylistView, err)
	}

	// A track that goes leaves the list; the music stays when a list goes.
	var n int
	m.sql(`DELETE FROM media_items WHERE id = ?`, track["Un"].Bytes())
	if d7, err := svc.PlaylistOf(m.ctx, me, pid); err != nil || !same(playlistTitles(d7), []string{"Deux"}) {
		t.Errorf("%v %v", playlistTitles(d7), err)
	}
	if err := svc.DeletePlaylist(m.ctx, me, pid); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PlaylistOf(m.ctx, me, pid); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
	if err := m.db.Reader().QueryRowContext(m.ctx, `SELECT count(*) FROM playlist_entries`).Scan(&n); err != nil || n != 0 {
		t.Errorf("entries left: %d %v", n, err)
	}
	if _, err := svc.AlbumOf(m.ctx, me, album); err != nil {
		t.Errorf("the album went with the list: %v", err)
	}
}

func TestPlaylistsGoWithTheAccount(t *testing.T) {
	m := newMusicEnv(t)
	me := m.account(identity.AgeNone)
	p, err := m.svc.CreatePlaylist(m.ctx, me, "À moi")
	if err != nil {
		t.Fatal(err)
	}
	m.sql(`DELETE FROM accounts WHERE id = ?`, me.AccountID.Bytes())
	pid, _ := id.Decode(id.Playlist, p.ID)
	if _, err := m.svc.PlaylistOf(m.ctx, me, pid); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("%v", err)
	}
}
