package sqlstore_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/migration"
	"protoflix/server/internal/migration/plextest"
	"protoflix/server/internal/migration/sqlstore"
	"protoflix/server/internal/platform/id"
)

type plexHousehold struct {
	*household
	plex    *plextest.Server
	plexURL string
	admin   id.ID
}

var (
	plexSeen   = time.Date(2025, 1, 2, 20, 30, 0, 0, time.UTC)
	plexLater  = time.Date(2025, 3, 4, 10, 0, 0, 0, time.UTC)
	plexBlade1 = time.Date(2024, 6, 1, 21, 0, 0, 0, time.UTC)
	plexBlade2 = time.Date(2025, 2, 1, 21, 0, 0, 0, time.UTC)
)

// newPlexHousehold is the ProtoFlix catalogue of newHousehold, next to a
// Plex Media Server that holds the same films: its owner « admin », a
// managed user « alice », and « carol », who has no ProtoFlix account.
func newPlexHousehold(t *testing.T) *plexHousehold {
	t.Helper()
	h := &plexHousehold{household: newHousehold(t)}
	var b []byte
	if err := h.c.db.Reader().QueryRow(`SELECT id FROM accounts WHERE display_name = 'Admin'`).Scan(&b); err != nil {
		t.Fatal(err)
	}
	h.admin, _ = id.FromBytes(b)

	h.plex = &plextest.Server{Token: "pl3x-t0ken", Name: "Salon", Version: "1.41.3.9314-a0bfb8370", PageCap: 2,
		Sections: []plextest.Section{
			{Key: "1", Type: "movie", Title: "Films", Paths: []string{"/data/films", "/old"}},
			{Key: "2", Type: "show", Title: "Séries", Paths: []string{"/data/series"}},
			{Key: "3", Type: "artist", Title: "Musique", Paths: []string{"/data/musique"}},
		},
		Items: []plextest.Item{
			{Section: "1", RatingKey: "101", Type: "movie", Title: "Alien, le huitième passager", Year: 1979,
				File: "/data/films/Alien (1979)/Alien.mkv", Size: 100, DurationMs: 7020000, GUIDs: []string{"imdb://tt0078748", "tmdb://348"},
				ViewCount: 1, LastViewedAt: plexSeen.Unix(),
				Locked: []string{"title", "summary", "genre", "thumb"}, Summary: "Un cargo spatial reçoit un signal.", Genres: []string{"Horreur", "Science-fiction"}},
			// Moved since Plex saw it: found by its IDs.
			{Section: "1", RatingKey: "102", Type: "movie", Title: "Heat", Year: 1995, File: "/data/films/Heat/Heat.1995.mkv",
				GUIDs: []string{"imdb://tt0113277", "tmdb://949"}, ViewOffsetMs: 600000, LastViewedAt: plexLater.Unix()},
			// A legacy agent, on another disk: found by its unique file name.
			{Section: "1", RatingKey: "103", Type: "movie", Title: "Blade Runner", Year: 1982, File: "/old/blade.runner.1982.mkv", Size: 300,
				LegacyGUID: "com.plexapp.agents.none://103?lang=fr"},
			{Section: "1", RatingKey: "104", Type: "movie", Title: "Nowhere", Year: 2001, File: "/data/films/Nowhere/Nowhere.mkv"},
			{Section: "2", RatingKey: "201", Type: "show", Title: "Dark", Folder: "/data/series/Dark", LegacyGUID: "com.plexapp.agents.thetvdb://334824?lang=fr"},
			{Section: "2", RatingKey: "211", Type: "episode", Title: "Secrets", Show: "201", Season: 1, Episode: 1,
				File: "/data/series/Dark/Season 01/Dark S01E01.mkv"},
			// Renamed since: found through its series and numbers.
			{Section: "2", RatingKey: "212", Type: "episode", Title: "Lies", Show: "201", Season: 1, Episode: 2,
				File: "/data/series/Dark/S1/Dark - 1x02.mkv", ViewOffsetMs: 120000, ViewCount: 1, LastViewedAt: plexLater.Unix()},
		},
		Accounts: []plextest.Account{{ID: 1, Name: "admin"}, {ID: 2, Name: "alice"}, {ID: 3, Name: "carol"}},
		History: []plextest.View{
			{RatingKey: "101", AccountID: 1, ViewedAt: plexSeen.Unix()},
			{RatingKey: "103", AccountID: 2, ViewedAt: plexBlade2.Unix()},
			{RatingKey: "103", AccountID: 2, ViewedAt: plexBlade1.Unix()},
			{RatingKey: "211", AccountID: 2, ViewedAt: plexSeen.Unix()},
			{RatingKey: "999", AccountID: 2, ViewedAt: plexSeen.Unix()}, // a track
			{RatingKey: "101", AccountID: 3, ViewedAt: plexSeen.Unix()},
		},
	}
	h.plexURL = h.plex.Start(t).URL
	return h
}

func (h *plexHousehold) plexRequest() migration.Request {
	return migration.Request{Kind: migration.Plex, URL: h.plexURL, APIKey: h.plex.Token}
}

func (h *plexHousehold) onlyGets(t *testing.T) {
	t.Helper()
	if slices.ContainsFunc(h.plex.Requests(), func(s string) bool { return !strings.HasPrefix(s, "GET ") }) {
		t.Fatal("a request changed the source")
	}
}

func TestPlexPreview(t *testing.T) {
	h := newPlexHousehold(t)
	rep, err := h.service().Preview(context.Background(), h.plexRequest())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Source != (migration.ServerInfo{Kind: migration.Plex, ID: "9f8e7d6c5b4a", Name: "Salon", Version: "1.41.3.9314-a0bfb8370"}) {
		t.Fatalf("source: %+v", rep.Source)
	}
	want := migration.ItemCounts{Total: 7, ByPath: 3, ByIDs: 2, ByName: 1, Unmatched: 1}
	if rep.Items != want {
		t.Fatalf("items %+v, want %+v", rep.Items, want)
	}
	if rep.Unmatched[0].Title != "Nowhere" {
		t.Fatalf("unmatched: %+v", rep.Unmatched)
	}
	if len(rep.Libraries) != 3 || rep.Libraries[2].Kind != "music" {
		t.Fatalf("libraries: %+v", rep.Libraries)
	}
	if rep.Locked != (migration.Count{Total: 1, Matched: 1}) {
		t.Fatalf("locked: %+v", rep.Locked)
	}
	if len(rep.Users) != 3 {
		t.Fatalf("users: %+v", rep.Users)
	}
	admin, alice, carol := rep.Users[0], rep.Users[1], rep.Users[2]
	if !admin.Admin || admin.Partial || admin.AccountName != "Admin" || !admin.Auto {
		t.Fatalf("owner: %+v", admin)
	}
	if admin.Played != (migration.Count{Total: 1, Matched: 1}) || admin.InProgress != (migration.Count{Total: 2, Matched: 2}) {
		t.Fatalf("owner's states: %+v", admin)
	}
	if !alice.Partial || alice.AccountName != "Alice" || alice.Played != (migration.Count{Total: 2, Matched: 2}) || alice.InProgress.Total != 0 {
		t.Fatalf("alice: %+v", alice)
	}
	if carol.AccountID != "" || carol.Played.Total != 1 {
		t.Fatalf("carol: %+v", carol)
	}
	if rep.Written != (migration.Written{}) {
		t.Fatalf("a dry run wrote %+v", rep.Written)
	}
	if n := h.c.count(`SELECT count(*) FROM metadata_values WHERE source = 'manual'`); n != 0 {
		t.Fatalf("a dry run locked %d values", n)
	}
	h.onlyGets(t)
}

func TestPlexImportWritesOnce(t *testing.T) {
	h := newPlexHousehold(t)
	svc := h.service()
	rep, err := svc.Import(context.Background(), h.plexRequest())
	if err != nil {
		t.Fatal(err)
	}
	// The owner: Alien watched (and its history), Heat and E2 under way.
	// Alice: Blade Runner and E1 watched, each with its last date.
	// Alien: title, synopsis and genres locked.
	want := migration.Written{Progress: 5, History: 3, Locked: 3}
	if rep.Written != want {
		t.Fatalf("written %+v, want %+v", rep.Written, want)
	}
	var pos, done int64
	if err := h.c.db.Reader().QueryRow(`SELECT position_ms, completed FROM playback_progress WHERE account_id = ? AND item_id = ?`,
		h.admin.Bytes(), h.e2.Bytes()).Scan(&pos, &done); err != nil || pos != 120000 || done != 0 {
		t.Fatalf("owner's E2: %d %d %v", pos, done, err)
	}
	var watched int64
	if err := h.c.db.Reader().QueryRow(`SELECT watched_at FROM watch_history WHERE account_id = ? AND item_id = ?`,
		h.alice.Bytes(), h.blade.Bytes()).Scan(&watched); err != nil || watched != plexBlade2.UnixMilli() {
		t.Fatalf("Alice's Blade Runner: %d %v", watched, err)
	}
	var title, synopsis, genres string
	if err := h.c.db.Reader().QueryRow(`SELECT title, synopsis, genres FROM media_items WHERE id = ?`, h.alien.Bytes()).
		Scan(&title, &synopsis, &genres); err != nil {
		t.Fatal(err)
	}
	var g []string
	_ = json.Unmarshal([]byte(genres), &g)
	if title != "Alien, le huitième passager" || synopsis != "Un cargo spatial reçoit un signal." || !slices.Equal(g, []string{"Horreur", "Science-fiction"}) {
		t.Fatalf("Alien shows %q, %q, %v", title, synopsis, g)
	}
	if n := h.c.count(`SELECT count(*) FROM metadata_values WHERE item_id = ? AND source = 'manual' AND is_locked = 1`, h.alien.Bytes()); n != 3 {
		t.Fatalf("Alien has %d locked values", n)
	}

	again, err := svc.Import(context.Background(), h.plexRequest())
	if err != nil {
		t.Fatal(err)
	}
	if again.Written != (migration.Written{Kept: 11}) {
		t.Fatalf("second run wrote %+v", again.Written)
	}
	h.onlyGets(t)
	for _, r := range h.plex.Requests() {
		if strings.Contains(r, "plex.tv") {
			t.Fatalf("plex.tv was asked: %s", r)
		}
	}
}

// A correction made in ProtoFlix wins over a field the source locked.
func TestLockedValuesKeepProtoFlixCorrections(t *testing.T) {
	h := newPlexHousehold(t)
	h.c.exec(`INSERT INTO metadata_values (item_id, field, source, value, is_locked, collected_at) VALUES (?, 'title', 'manual', '"Alien"', 1, 1)`, h.alien.Bytes())
	rep, err := h.service().Import(context.Background(), h.plexRequest())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Written.Locked != 2 || rep.Written.Kept != 1 {
		t.Fatalf("written %+v", rep.Written)
	}
	var v string
	_ = h.c.db.Reader().QueryRow(`SELECT value FROM metadata_values WHERE item_id = ? AND field = 'title' AND source = 'manual'`, h.alien.Bytes()).Scan(&v)
	if v != `"Alien"` {
		t.Fatalf("title %s", v)
	}
}

func TestPlexSourceErrors(t *testing.T) {
	h := newPlexHousehold(t)
	svc := h.service()
	codeOf := func(r migration.Request) string {
		t.Helper()
		_, err := svc.Preview(context.Background(), r)
		var me *migration.Error
		if !errors.As(err, &me) {
			t.Fatalf("%v is not a migration error", err)
		}
		return me.Code
	}
	r := h.plexRequest()
	r.APIKey = "wrong"
	if c := codeOf(r); c != "source_unauthorized" {
		t.Fatal(c)
	}
	// Plex chosen before a Jellyfin: said as such, even with its key.
	r = h.plexRequest()
	r.URL, r.APIKey = h.url, h.fake.Key
	if c := codeOf(r); c != "source_not_plex" {
		t.Fatal(c)
	}
	r = h.plexRequest()
	r.APIKey = " "
	if c := codeOf(r); c != "bad_request" {
		t.Fatal(c)
	}
	h.onlyGets(t)
}

// Jellyfin and Emby give their locked fields too: LockData locks everything,
// LockedFields names some.
func TestJellyfinLockedFields(t *testing.T) {
	h := newHousehold(t)
	h.fake.Items[0].LockedFields = []string{"Name", "Overview", "Cast"}
	h.fake.Items[0].Name = "Alien : le 8e passager"
	h.fake.Items[0].Overview = "Un signal."
	h.fake.Items[1].LockData = true
	h.fake.Items[1].Genres = []string{"Policier"}
	rep, err := migration.NewService(sqlstore.New(h.c.db), migration.Options{}).Import(context.Background(), h.request())
	if err != nil {
		t.Fatal(err)
	}
	// Alien: title and synopsis. Heat: title, year and genres (no synopsis: empty).
	if rep.Locked != (migration.Count{Total: 2, Matched: 2}) || rep.Written.Locked != 5 {
		t.Fatalf("locked %+v, written %+v", rep.Locked, rep.Written)
	}
	var title string
	_ = h.c.db.Reader().QueryRow(`SELECT title FROM media_items WHERE id = ?`, h.alien.Bytes()).Scan(&title)
	if title != "Alien : le 8e passager" {
		t.Fatalf("Alien shows %q", title)
	}
	if n := h.c.count(`SELECT count(*) FROM metadata_values WHERE item_id = ? AND source = 'manual'`, h.heat.Bytes()); n != 3 {
		t.Fatalf("Heat has %d manual values", n)
	}
}

// With the administrator's agreement, plex.tv gives a friend's token: the
// friend's positions come too. A friend plex.tv does not list stays partial.
func TestPlexFriendsThroughPlexTV(t *testing.T) {
	h := newPlexHousehold(t)
	h.plex.Friends = map[int64]string{2: "al1ce-t0ken"}
	for i := range h.plex.Items {
		switch h.plex.Items[i].RatingKey {
		case "103":
			h.plex.Items[i].Others = map[int64]plextest.Watch{2: {ViewCount: 2, LastViewedAt: plexBlade2.Unix()}}
		case "212":
			h.plex.Items[i].Others = map[int64]plextest.Watch{2: {ViewOffsetMs: 90000, LastViewedAt: plexLater.Unix()}}
		}
	}
	tv := h.plex.PlexTV(t)
	svc := migration.NewService(sqlstore.New(h.c.db), migration.Options{PlexTVURL: tv.URL})

	req := h.plexRequest()
	req.PlexTV = true
	rep, err := svc.Import(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if rep.PlexTV != "ok" {
		t.Fatalf("plex.tv: %q", rep.PlexTV)
	}
	alice, carol := rep.Users[1], rep.Users[2]
	if alice.Partial || alice.Played != (migration.Count{Total: 1, Matched: 1}) || alice.InProgress != (migration.Count{Total: 1, Matched: 1}) {
		t.Fatalf("alice: %+v", alice)
	}
	if !carol.Partial {
		t.Fatalf("carol: %+v", carol)
	}
	var pos int64
	if err := h.c.db.Reader().QueryRow(`SELECT position_ms FROM playback_progress WHERE account_id = ? AND item_id = ?`,
		h.alice.Bytes(), h.e2.Bytes()).Scan(&pos); err != nil || pos != 90000 {
		t.Fatalf("Alice's E2: %d %v", pos, err)
	}
	asked := 0
	for _, r := range h.plex.Requests() {
		if strings.Contains(r, "plex.tv") {
			asked++
			if r != "GET plex.tv/api/servers/9f8e7d6c5b4a/shared_servers" {
				t.Fatalf("plex.tv asked %s", r)
			}
		}
	}
	if asked != 1 {
		t.Fatalf("plex.tv asked %d times", asked)
	}
	h.onlyGets(t)

	// Without the agreement, plex.tv is not asked.
	before := len(h.plex.Requests())
	rep, err = svc.Preview(context.Background(), h.plexRequest())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range h.plex.Requests()[before:] {
		if strings.Contains(r, "plex.tv") {
			t.Fatalf("plex.tv asked without agreement: %s", r)
		}
	}
	if rep.PlexTV != "" || !rep.Users[1].Partial {
		t.Fatalf("without agreement: %q %+v", rep.PlexTV, rep.Users[1])
	}
}

// An unclaimed server, or a token plex.tv refuses: the migration goes on with
// the history, and says so.
func TestPlexTVRefusedGoesOn(t *testing.T) {
	h := newPlexHousehold(t)
	tv := h.plex.PlexTV(t)
	h.plex.Token = "pl3x-t0ken"
	svc := migration.NewService(sqlstore.New(h.c.db), migration.Options{PlexTVURL: tv.URL + "/nowhere"})
	req := h.plexRequest()
	req.PlexTV = true
	rep, err := svc.Preview(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if rep.PlexTV != "unreachable" || !rep.Users[1].Partial || rep.Users[1].Played.Total != 2 {
		t.Fatalf("%q %+v", rep.PlexTV, rep.Users[1])
	}
}

// The N100's Plex (2026-12-11): an unclaimed server's owner is « Administrator ».
// The only administrator on both sides is linked alone; with two ProtoFlix
// administrators, nothing is guessed.
func TestTheOnlyAdministratorsAreLinked(t *testing.T) {
	h := newPlexHousehold(t)
	h.plex.Accounts[0].Name = "Administrator"
	h.c.exec(`UPDATE accounts SET role = 'admin' WHERE id = ?`, h.admin.Bytes())
	rep, err := h.service().Preview(context.Background(), h.plexRequest())
	if err != nil {
		t.Fatal(err)
	}
	if u := rep.Users[0]; u.AccountName != "Admin" || !u.Auto || u.AutoBy != "admin" {
		t.Fatalf("owner: %+v", u)
	}
	if u := rep.Users[1]; u.AutoBy != "name" {
		t.Fatalf("alice: %+v", u)
	}

	h.c.exec(`UPDATE accounts SET role = 'admin' WHERE id = ?`, h.alice.Bytes())
	rep, err = h.service().Preview(context.Background(), h.plexRequest())
	if err != nil {
		t.Fatal(err)
	}
	if u := rep.Users[0]; u.AccountID != "" {
		t.Fatalf("two administrators here, yet the owner went to %+v", u)
	}
}
