package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/musicplayer"
	mpstore "protoflix/server/internal/musicplayer/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// oneAlbum is a library of one album of three tracks, for the routes.
type oneAlbum struct {
	album  id.ID
	tracks []catalog.RadioTrack
}

func newOneAlbum() *oneAlbum {
	a := &oneAlbum{album: id.New()}
	for i, title := range []string{"Un", "Deux", "Trois"} {
		a.tracks = append(a.tracks, catalog.RadioTrack{Track: catalog.TrackRow{ID: id.New(), AlbumID: a.album, Title: title, Artist: "Cozik",
			Number: i + 1, Duration: 3 * time.Minute, Available: true}, AlbumTitle: "Bambins", AlbumArtist: "Cozik", ArtistKey: "cozik"})
	}
	return a
}

func (a *oneAlbum) RadioTracks(context.Context, identity.Principal, catalog.RadioQuery) ([]catalog.RadioTrack, error) {
	return nil, nil
}
func (a *oneAlbum) RadioTracksByID(_ context.Context, _ identity.Principal, ids []id.ID) (map[id.ID]catalog.RadioTrack, error) {
	out := map[id.ID]catalog.RadioTrack{}
	for _, t := range a.tracks {
		for _, i := range ids {
			if i == t.Track.ID {
				out[i] = t
			}
		}
	}
	return out, nil
}
func (a *oneAlbum) TracksOfVideos(context.Context, identity.Principal, []catalog.SongRef) (map[int]catalog.RadioTrack, error) {
	return map[int]catalog.RadioTrack{}, nil
}
func (a *oneAlbum) TrackPlays(context.Context, identity.Principal, time.Time, int) ([]catalog.TrackPlay, error) {
	return nil, nil
}
func (a *oneAlbum) AlbumOf(_ context.Context, _ identity.Principal, album id.ID) (catalog.AlbumDetail, error) {
	if album != a.album {
		return catalog.AlbumDetail{}, catalog.ErrNotFound
	}
	d := catalog.AlbumDetail{AlbumSummary: catalog.AlbumSummary{Title: "Bambins"}}
	for _, t := range a.tracks {
		d.Tracks = append(d.Tracks, catalog.TrackView{ID: id.Encode(id.Item, t.Track.ID)})
	}
	return d, nil
}
func (a *oneAlbum) PlaylistOf(context.Context, identity.Principal, id.ID) (catalog.PlaylistDetail, error) {
	return catalog.PlaylistDetail{}, catalog.ErrNotFound
}
func (a *oneAlbum) ArtistOf(context.Context, identity.Principal, id.ID) (catalog.ArtistDetail, error) {
	return catalog.ArtistDetail{}, catalog.ErrNotFound
}

func TestMusicPlayerRoutes(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "m.db")
	mg, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mg.Up(ctx); err != nil {
		t.Fatal(err)
	}
	mg.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ident, err := identity.NewService(sqlstore.New(db), identity.Options{
		Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2),
	})
	if err != nil {
		t.Fatal(err)
	}
	bus := events.NewBus(64)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	lib := newOneAlbum()
	e := &idEnv{t: t, h: NewHandler(Options{
		Logger: log, Build: buildinfo.Info{Version: "test"}, Identity: ident, Events: bus,
		MusicPlayer:   musicplayer.New(musicplayer.Options{Store: mpstore.New(db), Library: lib, Bus: bus, Logger: log}),
		LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16")},
	})}
	token := func(body string) map[string]string {
		var g struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal([]byte(body), &g)
		if g.Token == "" {
			t.Fatalf("no token: %s", body)
		}
		return map[string]string{"Authorization": "Bearer " + g.Token}
	}
	w := e.do(req{method: "POST", path: "/api/v1/setup", origin: self, body: `{"email":"admin@example.test","password":"correct horse battery",` +
		`"display_name":"Admin","session_mode":"token","device":{"name":"Salon","client":"android-tv"}}`})
	expect(t, w, http.StatusCreated, "")
	tv := token(w.Body.String())
	w = e.do(req{method: "POST", path: "/api/v1/auth/login", origin: self, body: `{"email":"admin@example.test","password":"correct horse battery",` +
		`"session_mode":"token","device":{"name":"Pixel 9 Pro","client":"android-mobile"}}`})
	expect(t, w, http.StatusCreated, "")
	phone := token(w.Body.String())

	expect(t, e.do(req{method: "GET", path: "/api/v1/music/queue", header: phone}), http.StatusNoContent, "")
	w = e.do(req{method: "GET", path: "/api/v1/me/music-settings", header: phone})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"autoplay":true`) {
		t.Fatalf("defaults: %s", w.Body)
	}
	expect(t, e.do(req{method: "PUT", path: "/api/v1/me/music-settings", header: phone, body: `{"autoplay":true,"shuffle":false,"repeat":"one","crossfade_s":0,"normalize":"auto","gapless":true}`}),
		http.StatusUnprocessableEntity, "validation_failed")

	album := id.Encode(id.Item, lib.album)
	w = e.do(req{method: "POST", path: "/api/v1/music/queue", header: phone, body: `{"context":{"kind":"album","id":"` + album + `"}}`})
	expect(t, w, http.StatusOK, "")
	var q musicplayer.View
	if err := json.Unmarshal(w.Body.Bytes(), &q); err != nil || q.Current == nil || q.Current.Title != "Un" || len(q.Upcoming) != 2 {
		t.Fatalf("start: %v %s", err, w.Body)
	}
	if w.Header().Get("ETag") != `"q1"` {
		t.Fatalf("etag %q", w.Header().Get("ETag"))
	}
	// A stale version: 409 with the queue as it is.
	w = e.do(req{method: "PATCH", path: "/api/v1/music/queue", header: map[string]string{"Authorization": phone["Authorization"], "If-Match": `"q0"`}, body: `{"shuffle":true}`})
	expect(t, w, http.StatusConflict, "queue_conflict")
	if !strings.Contains(w.Body.String(), `"queue":{`) {
		t.Fatalf("conflict without the queue: %s", w.Body)
	}
	w = e.do(req{method: "PATCH", path: "/api/v1/music/queue", header: map[string]string{"Authorization": phone["Authorization"], "If-Match": `"q1"`}, body: `{"repeat":"one"}`})
	expect(t, w, http.StatusOK, "")
	w = e.do(req{method: "POST", path: "/api/v1/music/queue/advance", header: phone,
		body: `{"reports":[{"item_id":"` + q.Current.ID + `","reason":"ended","played_ms":180000,"at":"2026-11-29T12:00:00Z"}]}`})
	expect(t, w, http.StatusOK, "")
	if err := json.Unmarshal(w.Body.Bytes(), &q); err != nil || q.Current.Title != "Deux" || q.Version != 3 {
		t.Fatalf("advance: %s", w.Body)
	}
	expect(t, e.do(req{method: "PUT", path: "/api/v1/music/queue/position", header: phone, body: `{"item_id":"` + q.Current.ID + `","position_ms":61000}`}), http.StatusNoContent, "")
	expect(t, e.do(req{method: "POST", path: "/api/v1/music/queue/advance", header: phone, body: `{"reports":[{"reason":"later"}]}`}),
		http.StatusUnprocessableEntity, "validation_failed")

	// « Reprendre la musique » on the TV.
	w = e.do(req{method: "GET", path: "/api/v1/music/queues", header: tv})
	expect(t, w, http.StatusOK, "")
	var list struct {
		Items []musicplayer.Summary `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	if len(list.Items) != 1 || list.Items[0].DeviceName != "Pixel 9 Pro" || list.Items[0].PositionMs != 61000 || list.Items[0].ThisDevice {
		t.Fatalf("queues: %s", w.Body)
	}
	w = e.do(req{method: "POST", path: "/api/v1/music/queue/transfer", header: tv, body: `{"from":"` + list.Items[0].DeviceID + `"}`})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"title":"Deux"`) || !strings.Contains(w.Body.String(), `"position_ms":61000`) {
		t.Fatalf("resume: %s", w.Body)
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/music/queue/transfer", header: tv, body: `{"to":"dev_01ARZ3NDEKTSV4RRFFQ69G5FAV"}`}), http.StatusNotFound, "device_unreachable")

	expect(t, e.do(req{method: "POST", path: "/api/v1/music/feedback", header: phone,
		body: `{"action":"like","track_id":"` + id.Encode(id.Item, lib.tracks[2].Track.ID) + `"}`}), http.StatusNoContent, "")
	w = e.do(req{method: "GET", path: "/api/v1/music/liked", header: phone})
	expect(t, w, http.StatusOK, "")
	if !strings.Contains(w.Body.String(), `"title":"Trois"`) || !strings.Contains(w.Body.String(), `"liked":true`) {
		t.Fatalf("liked: %s", w.Body)
	}
	// Without the module, no YouTube radio.
	expect(t, e.do(req{method: "GET", path: "/api/v1/music/youtube/radio?video=aaaaaaaaaa1", header: phone}), http.StatusForbidden, "forbidden")
}
