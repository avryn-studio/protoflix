package sqlstore_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"protoflix/server/internal/migration"
	"protoflix/server/internal/migration/jellyfintest"
	"protoflix/server/internal/migration/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// catalogue builds a small ProtoFlix catalogue in a real database.
type catalogue struct {
	t   *testing.T
	ctx context.Context
	db  *sqlitedb.DB
	dir string
}

func newCatalogue(t *testing.T) *catalogue {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "m.db")
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &catalogue{t: t, ctx: ctx, db: db, dir: dir}
}

func (c *catalogue) exec(q string, args ...any) {
	c.t.Helper()
	if _, err := c.db.Writer().ExecContext(c.ctx, q, args...); err != nil {
		c.t.Fatalf("%v\n%s", err, q)
	}
}

func (c *catalogue) count(q string, args ...any) int {
	c.t.Helper()
	var n int
	if err := c.db.Reader().QueryRowContext(c.ctx, q, args...).Scan(&n); err != nil {
		c.t.Fatal(err)
	}
	return n
}

func (c *catalogue) account(name, email string) id.ID {
	c.t.Helper()
	a := id.New()
	c.exec(`INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
		VALUES (?, ?, ?, ?, 'adult', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, a.Bytes(), email, email, name)
	return a
}

// library returns a library and its one source folder.
func (c *catalogue) library(name, kind, folder string) (lib, src id.ID, root string) {
	c.t.Helper()
	lib, src = id.New(), id.New()
	root = filepath.ToSlash(filepath.Join(c.dir, folder))
	c.exec(`INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?, ?, ?, 0, 0)`, lib.Bytes(), name, kind)
	c.exec(`INSERT INTO library_sources (id, library_id, root_path, state, state_since, created_at) VALUES (?, ?, ?, 'online', 0, 0)`,
		src.Bytes(), lib.Bytes(), root)
	return lib, src, root
}

func (c *catalogue) item(lib id.ID, kind, title string, parent, root *id.ID, index *int) id.ID {
	c.t.Helper()
	it := id.New()
	r := it
	var p any
	if parent != nil {
		p, r = parent.Bytes(), *root
	}
	var ix any
	if index != nil {
		ix = *index
	}
	c.exec(`INSERT INTO media_items (id, library_id, kind, parent_id, root_id, index_number, match_key, title, sort_title, match_state, added_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'auto', 0, 0, 0)`, it.Bytes(), lib.Bytes(), kind, p, r.Bytes(), ix, it.String(), title, title)
	return it
}

func (c *catalogue) file(src, item id.ID, rel string, size int64) {
	c.t.Helper()
	ed, ver := id.New(), id.New()
	c.exec(`INSERT INTO editions (id, item_id, created_at) VALUES (?, ?, 0)`, ed.Bytes(), item.Bytes())
	c.exec(`INSERT INTO media_versions (id, edition_id, created_at) VALUES (?, ?, 0)`, ver.Bytes(), ed.Bytes())
	c.exec(`INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since, first_seen_at, last_seen_at, created_at, updated_at, version_id, identify_state)
		VALUES (?, ?, ?, ?, 0, 'present', 0, 0, 0, 0, 0, ?, 'linked')`, id.New().Bytes(), src.Bytes(), rel, size, ver.Bytes())
}

func (c *catalogue) extID(lib, item id.ID, provider, value string) {
	c.t.Helper()
	c.exec(`INSERT INTO external_ids (item_id, library_id, provider, external_id) VALUES (?, ?, ?, ?)`, item.Bytes(), lib.Bytes(), provider, value)
}

type household struct {
	c                                *catalogue
	alice                            id.ID
	alien, heat, blade, dark, e1, e2 id.ID
	fake                             *jellyfintest.Server
	url                              string
}

const ticks = 10_000 // per millisecond

// newHousehold is a Jellyfin with two users and a ProtoFlix catalogue that
// holds the same films, some moved or renamed.
func newHousehold(t *testing.T) *household {
	t.Helper()
	c := newCatalogue(t)
	h := &household{c: c}
	h.alice = c.account("Alice", "alice@example.test")
	c.account("Admin", "root@example.test")

	films, fsrc, _ := c.library("Films", "movies", "films")
	series, ssrc, _ := c.library("Séries", "series", "series")

	h.alien = c.item(films, "movie", "Alien", nil, nil, nil)
	c.file(fsrc, h.alien, "Alien (1979)/Alien.mkv", 100)
	c.extID(films, h.alien, "tmdb", "348")
	// Heat was moved since Jellyfin saw it: found by its TMDB ID.
	h.heat = c.item(films, "movie", "Heat", nil, nil, nil)
	c.file(fsrc, h.heat, "Heat (1995)/Heat.mkv", 200)
	c.extID(films, h.heat, "tmdb", "949")
	// Blade Runner sat on another disk under Jellyfin, with no IDs: its file name is unique.
	h.blade = c.item(films, "movie", "Blade Runner", nil, nil, nil)
	c.file(fsrc, h.blade, "Blade Runner (1982)/blade.runner.1982.mkv", 300)

	h.dark = c.item(series, "series", "Dark", nil, nil, nil)
	c.extID(series, h.dark, "tvdb", "334824")
	s1 := c.item(series, "season", "Saison 1", &h.dark, &h.dark, jellyfintest.Int(1))
	h.e1 = c.item(series, "episode", "Secrets", &s1, &h.dark, jellyfintest.Int(1))
	c.file(ssrc, h.e1, "Dark/Season 01/Dark S01E01.mkv", 400)
	h.e2 = c.item(series, "episode", "Lies", &s1, &h.dark, jellyfintest.Int(2))
	c.file(ssrc, h.e2, "Dark/Season 01/Dark S01E02.mkv", 500)

	played := "2025-01-02T20:30:00.0000000Z"
	h.fake = &jellyfintest.Server{Key: "k3y", Name: "Pixel", Version: "10.11.2", PageCap: 2,
		Folders: []jellyfintest.Folder{
			{Name: "Films", Locations: []string{"/media/films", "/mnt/old"}, CollectionType: "movies", ItemID: "lf"},
			{Name: "Séries", Locations: []string{"/media/series"}, CollectionType: "tvshows", ItemID: "ls"},
		},
		Items: []jellyfintest.Item{
			{ID: "m1", Name: "Alien", Type: "Movie", Path: "/media/films/Alien (1979)/Alien.mkv", ProductionYear: 1979, ProviderIDs: map[string]string{"Tmdb": "348"}, RunTimeTicks: 7020000 * ticks},
			{ID: "m2", Name: "Heat", Type: "Movie", Path: "/media/films/Heat/Heat.1995.mkv", ProductionYear: 1995, ProviderIDs: map[string]string{"Tmdb": "949", "Imdb": "tt0113277"}, RunTimeTicks: 10200000 * ticks},
			{ID: "m3", Name: "Blade Runner", Type: "Movie", Path: "/mnt/old/blade.runner.1982.mkv", ProductionYear: 1982},
			{ID: "m4", Name: "Nowhere", Type: "Movie", Path: "/media/films/Nowhere/Nowhere.mkv", ProductionYear: 2001},
			{ID: "s1", Name: "Dark", Type: "Series", Path: "/media/series/Dark", ProviderIDs: map[string]string{"Tvdb": "334824"}},
			{ID: "e1", Name: "Secrets", Type: "Episode", Path: "/media/series/Dark/Season 01/Dark S01E01.mkv", SeriesID: "s1", ParentIndexNumber: jellyfintest.Int(1), IndexNumber: jellyfintest.Int(1)},
			// Renamed since: found through its series and numbers.
			{ID: "e2", Name: "Lies", Type: "Episode", Path: "/media/series/Dark/S1/Dark - 1x02.mkv", SeriesID: "s1", ParentIndexNumber: jellyfintest.Int(1), IndexNumber: jellyfintest.Int(2)},
		},
		Users: []jellyfintest.User{
			{ID: "u-alice", Name: "alice", Data: map[string]jellyfintest.UserData{
				"m1": {Played: true, PlayCount: 2, LastPlayedDate: played},
				"m2": {PlaybackPositionTicks: 600000 * ticks, LastPlayedDate: "2025-03-04T10:00:00Z"},
				"m3": {IsFavorite: true},
				"m4": {Played: true, LastPlayedDate: played},
				"s1": {IsFavorite: true},
				"e1": {Played: true, LastPlayedDate: played, IsFavorite: true},
				"e2": {PlaybackPositionTicks: 120000 * ticks, LastPlayedDate: "2025-03-05T10:00:00Z"},
			}},
			{ID: "u-bob", Name: "bob", Data: map[string]jellyfintest.UserData{"m1": {Played: true, LastPlayedDate: played}}},
		},
	}
	h.url = h.fake.Start(t).URL
	return h
}

func (h *household) service() *migration.Service {
	return migration.NewService(sqlstore.New(h.c.db), migration.Options{})
}

func (h *household) request() migration.Request {
	return migration.Request{Kind: migration.Jellyfin, URL: h.url, APIKey: h.fake.Key}
}

func (h *household) states() (progress, history, list int) {
	a := h.alice.Bytes()
	return h.c.count(`SELECT count(*) FROM playback_progress WHERE account_id = ?`, a),
		h.c.count(`SELECT count(*) FROM watch_history WHERE account_id = ?`, a),
		h.c.count(`SELECT count(*) FROM account_lists WHERE account_id = ?`, a)
}

func TestPreviewWritesNothingAndMatchesEveryWay(t *testing.T) {
	h := newHousehold(t)
	rep, err := h.service().Preview(context.Background(), h.request())
	if err != nil {
		t.Fatal(err)
	}
	if !rep.DryRun || rep.Source.Name != "Pixel" || rep.Source.Version != "10.11.2" || rep.Source.Kind != migration.Jellyfin {
		t.Fatalf("source: %+v", rep)
	}
	want := migration.ItemCounts{Total: 7, ByPath: 3, ByIDs: 2, ByName: 1, Unmatched: 1}
	if rep.Items != want {
		t.Fatalf("items %+v, want %+v", rep.Items, want)
	}
	if rep.UnmatchedTotal != 1 || rep.Unmatched[0].Title != "Nowhere" || rep.Unmatched[0].Tried == "" {
		t.Fatalf("unmatched: %+v", rep.Unmatched)
	}
	// The folders named like a ProtoFlix library folder were mapped on their own.
	autos := 0
	for _, p := range rep.PathMap {
		if p.Auto {
			autos++
		}
	}
	if autos != 2 {
		t.Fatalf("path map: %+v", rep.PathMap)
	}
	if f := rep.Libraries[0].Folders; !f[0].Found || f[1].Found {
		t.Fatalf("folders: %+v", f)
	}
	alice, bob := rep.Users[0], rep.Users[1]
	if alice.AccountName != "Alice" || !alice.Auto || bob.AccountID != "" {
		t.Fatalf("users: %+v / %+v", alice, bob)
	}
	if alice.Played != (migration.Count{Total: 3, Matched: 2}) || alice.InProgress != (migration.Count{Total: 2, Matched: 2}) ||
		alice.Favorites != (migration.Count{Total: 3, Matched: 2, NotTaken: 1}) {
		t.Fatalf("alice: %+v", alice)
	}
	if p, hi, l := h.states(); p+hi+l != 0 {
		t.Fatalf("a dry run wrote %d, %d, %d", p, hi, l)
	}
	if rep.Written != (migration.Written{}) {
		t.Fatalf("written: %+v", rep.Written)
	}
}

func TestImportWritesOnceAndKeepsNewerState(t *testing.T) {
	h := newHousehold(t)
	// Alice went on watching Heat in ProtoFlix after Jellyfin last saw her.
	later := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	h.c.exec(`INSERT INTO playback_progress (account_id, item_id, position_ms, duration_ms, completed, client_event_at, updated_at)
		VALUES (?, ?, 4000000, 6000000, 0, ?, ?)`, h.alice.Bytes(), h.heat.Bytes(), later, later)

	svc := h.service()
	rep, err := svc.Import(context.Background(), h.request())
	if err != nil {
		t.Fatal(err)
	}
	// Alien and E1 finished (with history), E2 under way, Heat kept as ProtoFlix has it;
	// Dark and Blade Runner in the list, the favourite episode not.
	want := migration.Written{Progress: 3, History: 2, List: 2, Kept: 1}
	if rep.Written != want || rep.DryRun {
		t.Fatalf("written %+v, want %+v", rep.Written, want)
	}
	var pos, done int64
	if err := h.c.db.Reader().QueryRow(`SELECT position_ms, completed FROM playback_progress WHERE account_id = ? AND item_id = ?`,
		h.alice.Bytes(), h.heat.Bytes()).Scan(&pos, &done); err != nil || pos != 4000000 || done != 0 {
		t.Fatalf("Heat: %d %d %v", pos, done, err)
	}
	if err := h.c.db.Reader().QueryRow(`SELECT position_ms, completed FROM playback_progress WHERE account_id = ? AND item_id = ?`,
		h.alice.Bytes(), h.e2.Bytes()).Scan(&pos, &done); err != nil || pos != 120000 || done != 0 {
		t.Fatalf("E2: %d %d %v", pos, done, err)
	}
	var watched int64
	if err := h.c.db.Reader().QueryRow(`SELECT watched_at FROM watch_history WHERE account_id = ? AND item_id = ?`,
		h.alice.Bytes(), h.alien.Bytes()).Scan(&watched); err != nil || watched != time.Date(2025, 1, 2, 20, 30, 0, 0, time.UTC).UnixMilli() {
		t.Fatalf("Alien's history: %d %v", watched, err)
	}

	// Run again, as after an interruption: nothing new.
	again, err := svc.Import(context.Background(), h.request())
	if err != nil {
		t.Fatal(err)
	}
	if again.Written != (migration.Written{Kept: 8}) {
		t.Fatalf("second run wrote %+v", again.Written)
	}
	if p, hi, l := h.states(); p != 4 || hi != 2 || l != 2 {
		t.Fatalf("states after two runs: %d %d %d", p, hi, l)
	}
	for _, r := range h.fake.Requests() {
		if r[:4] != "GET " {
			t.Fatalf("request %s", r)
		}
	}
}

func TestUsersFollowTheAdministratorsChoice(t *testing.T) {
	h := newHousehold(t)
	req := h.request()
	// Bob's history goes to Alice's account; Alice is left out.
	req.Users = map[string]string{"u-alice": "", "u-bob": id.Encode(id.Account, h.alice)}
	rep, err := h.service().Import(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Users[0].AccountID != "" || rep.Users[1].AccountName != "Alice" || rep.Users[1].Auto {
		t.Fatalf("users: %+v", rep.Users)
	}
	if p, hi, l := h.states(); p != 1 || hi != 1 || l != 0 {
		t.Fatalf("states: %d %d %d", p, hi, l)
	}
	req.Users = map[string]string{"u-bob": "acc_nothere"}
	if _, err := h.service().Preview(context.Background(), req); err == nil {
		t.Fatal("an unknown account was accepted")
	}
}

func TestAPathMapTakesPrecedence(t *testing.T) {
	h := newHousehold(t)
	req := h.request()
	// The old disk is now a folder of the Films library.
	req.PathMap = []migration.PathMap{{From: `/mnt/old`, To: h.c.dir + "/films/Blade Runner (1982)"}}
	rep, err := h.service().Preview(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Items.ByPath != 4 || rep.Items.ByName != 0 {
		t.Fatalf("items: %+v", rep.Items)
	}
	if rep.PathMap[0].Auto || !rep.Libraries[0].Folders[1].Found {
		t.Fatalf("map: %+v, folders %+v", rep.PathMap, rep.Libraries[0].Folders)
	}
}

func TestSourceErrorsAreNamed(t *testing.T) {
	h := newHousehold(t)
	svc := h.service()
	codeOf := func(r migration.Request) string {
		_, err := svc.Preview(context.Background(), r)
		var me *migration.Error
		if !errors.As(err, &me) {
			t.Fatalf("%v is not a migration error", err)
		}
		return me.Code
	}
	r := h.request()
	r.APIKey = "wrong"
	if c := codeOf(r); c != "source_unauthorized" {
		t.Fatal(c)
	}
	r = h.request()
	r.URL = "ftp://pixel"
	if c := codeOf(r); c != "bad_request" {
		t.Fatal(c)
	}
	r.URL = "http://127.0.0.1:1"
	if c := codeOf(r); c != "source_unreachable" {
		t.Fatal(c)
	}
	r = h.request()
	r.Kind = migration.Plex
	if c := codeOf(r); c != "source_not_supported" {
		t.Fatal(c)
	}
	if slices.ContainsFunc(h.fake.Requests(), func(s string) bool { return s[:4] != "GET " }) {
		t.Fatal("a request changed the source")
	}
}

// The wrong product chosen is said as such, not as a refused key: each sends
// the key its own way, so the other one refuses it (review V1, 6.8).
func TestTheOtherProductIsNamed(t *testing.T) {
	h := newHousehold(t)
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

	r := h.request()
	r.Kind = migration.Emby
	if c := codeOf(r); c != "source_is_jellyfin" {
		t.Fatalf("Emby chosen before a Jellyfin: %s", c)
	}
	// Even with a wrong key: the product is told before the key is tried.
	r.APIKey = "wrong"
	if c := codeOf(r); c != "source_is_jellyfin" {
		t.Fatalf("Emby chosen before a Jellyfin, wrong key: %s", c)
	}

	h.fake.AnswerAs(true, "4.10.2.0")
	r = h.request()
	if c := codeOf(r); c != "source_is_emby" {
		t.Fatalf("Jellyfin chosen before an Emby: %s", c)
	}

	// The right product goes on to the key.
	r.Kind = migration.Emby
	r.APIKey = "wrong"
	if c := codeOf(r); c != "source_unauthorized" {
		t.Fatalf("Emby with a wrong key: %s", c)
	}
	r.APIKey = "k3y"
	if _, err := svc.Preview(context.Background(), r); err != nil {
		t.Fatalf("Emby read as Emby: %v", err)
	}
	if slices.ContainsFunc(h.fake.Requests(), func(s string) bool { return s[:4] != "GET " }) {
		t.Fatal("a request changed the source")
	}
}
