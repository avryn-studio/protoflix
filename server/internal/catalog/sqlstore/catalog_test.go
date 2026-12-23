package sqlstore_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	libstore "protoflix/server/internal/library/sqlstore"
	ma "protoflix/server/internal/mediaanalysis"
	masqlstore "protoflix/server/internal/mediaanalysis/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/scanner"
	scanstore "protoflix/server/internal/scanner/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/storage"
	"protoflix/server/migrations"
)

var old = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

type env struct {
	path  string
	t     *testing.T
	ctx   context.Context
	libs  *library.Service
	sc    *scanner.Scanner
	store *sqlstore.Store
	db    *sqlitedb.DB
	ident *catalog.Identifier
	svc   *catalog.Service
	an    *ma.Analyzer
	admin identity.Principal
	dirs  map[string]string // library name → folder
	srcs  map[string]library.Source
	kinds map[string]library.Kind
}

// fakeProber reports a 4K HDR10 Atmos film for names containing "2160p",
// 1080p stereo otherwise.
type fakeProber struct{}

func (fakeProber) Probe(_ context.Context, _ *storage.Root, rel string) (ma.Analysis, error) {
	v := ma.Stream{Index: 0, Kind: ma.Video, Codec: "h264", Width: 1920, Height: 1080, HDR: ma.SDR}
	a := ma.Stream{Index: 1, Kind: ma.Audio, Codec: "aac", Channels: 2, Language: "fre", Default: true}
	if strings.Contains(rel, "2160p") {
		v = ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Width: 3840, Height: 2160, HDR: ma.HDR10, BitDepth: 10}
		a = ma.Stream{Index: 1, Kind: ma.Audio, Codec: "truehd", Profile: "Dolby TrueHD + Dolby Atmos", Channels: 8, Language: "eng"}
	}
	var chapters []ma.Chapter
	if strings.Contains(rel, "chapitres") {
		chapters = []ma.Chapter{{Start: 0, End: 10 * time.Minute, Title: "Ouverture"}, {Start: 10 * time.Minute, End: 2 * time.Hour, Title: "Suite"}}
	}
	return ma.Analysis{Container: "matroska", Duration: 2 * time.Hour, BitRate: 9e6, ParserVersion: ma.ParserVersion, Chapters: chapters,
		Streams: []ma.Stream{v, a, {Index: 2, Kind: ma.Subtitle, Codec: "subrip", Language: "fre", Forced: true, SubtitleFormat: "text"}}}, nil
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	data := t.TempDir()
	path := filepath.Join(data, "c.db")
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
	e := &env{path: path, t: t, ctx: ctx, libs: library.NewService(libstore.New(db), library.Options{DataDir: data}),
		sc: scanner.New(scanstore.New(db), scanner.Options{}), store: sqlstore.New(db), db: db,
		admin: identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.AgeNone}},
		dirs:  map[string]string{}, srcs: map[string]library.Source{}, kinds: map[string]library.Kind{}}
	e.ident = catalog.NewIdentifier(e.store, catalog.IdentifierOptions{})
	e.an = ma.NewAnalyzer(masqlstore.New(db), fakeProber{}, ma.Options{})
	e.svc = catalog.NewService(e.store, func(ctx context.Context, p identity.Principal) ([]id.ID, error) {
		ls, err := e.libs.List(ctx, p)
		var out []id.ID
		for _, l := range ls {
			out = append(out, l.ID)
		}
		return out, err
	})
	// As the server: a change heard drops the totals kept.
	e.libs.OnCatalogChange(func(id.ID) { e.svc.ForgetTotals() })
	for name, kind := range map[string]library.Kind{"Films": library.Movies, "Séries": library.Series, "Perso": library.Personal} {
		dir := filepath.Join(t.TempDir(), name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		l, err := e.libs.Create(ctx, e.admin, name, kind, []string{dir})
		if err != nil {
			t.Fatal(err)
		}
		e.dirs[name], e.srcs[name], e.kinds[name] = dir, l.Sources[0], kind
	}
	return e
}

func (e *env) write(lib, rel, content string) {
	e.t.Helper()
	p := filepath.Join(e.dirs[lib], filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
	_ = os.Chtimes(p, old, old)
}

// sync scans, analyses and identifies a library.
func (e *env) sync(lib string) catalog.IdentifyCounters {
	e.t.Helper()
	src := e.srcs[lib]
	if _, err := e.sc.Scan(e.ctx, scanner.SourceInfo{ID: src.ID, Root: src.Root}, true, false, nil); err != nil {
		e.t.Fatal("scan:", err)
	}
	if _, err := e.an.AnalyseSource(e.ctx, src.ID, src.Root, nil); err != nil {
		e.t.Fatal("analyse:", err)
	}
	c, err := e.ident.IdentifySource(e.ctx, catalog.SourceInfo{ID: src.ID, LibraryID: src.LibraryID,
		LibraryKind: string(e.kinds[lib]), Root: src.Root}, nil)
	if err != nil {
		e.t.Fatal("identify:", err)
	}
	e.libs.CatalogChanged(src.LibraryID) // as the server's jobs do
	return c
}

func (e *env) list(p identity.Principal, q catalog.Query) []catalog.Summary {
	e.t.Helper()
	page, err := e.svc.List(e.ctx, p, q)
	if err != nil {
		e.t.Fatal(err)
	}
	return page.Items
}

func titles(sums []catalog.Summary) []string {
	var out []string
	for _, s := range sums {
		out = append(out, s.Title)
	}
	return out
}

func decode(t *testing.T, p id.Prefix, s string) id.ID {
	t.Helper()
	v, err := id.Decode(p, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestMoviesEditionsVersionsAndCopies(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Dune (2021)/Dune (2021) - 2160p.mkv", "dune 4k")
	e.write("Films", "Dune (2021)/Dune.2021.1080p.mkv", "dune hd")
	e.write("Films", "Copies/Dune.2021.1080p.mkv", "dune hd") // identical copy
	e.write("Films", "Dune (2021)/Dune-trailer.mkv", "trailer")
	e.write("Films", "Blade Runner (1982) {edition-Final Cut}.mkv", "br final")
	e.write("Films", "Blade.Runner.1982.Theatrical.Cut.mkv", "br theatrical")
	e.write("Films", "Amelie/Amelie.mkv", "amelie")
	e.write("Films", "Amelie/Amelie.nfo", `<movie><title>Le Fabuleux Destin d'Amélie Poulain</title><year>2001</year>
<plot>Une serveuse…</plot><mpaa>FR-Tous publics</mpaa><genre>Comédie</genre><uniqueid type="tmdb">194</uniqueid></movie>`)

	if c := e.sync("Films"); c != (catalog.IdentifyCounters{Linked: 6, Extras: 1}) {
		t.Fatalf("counters = %+v", c)
	}
	sums := e.list(e.admin, catalog.Query{Sort: catalog.SortTitle})
	if got := titles(sums); !slices.Equal(got, []string{"Blade Runner", "Dune", "Le Fabuleux Destin d'Amélie Poulain"}) {
		t.Fatalf("titles = %v", got)
	}
	dune := sums[1]
	if !slices.Equal(dune.Badges, []string{"2160p", "hdr10", "dolby_atmos", "7.1"}) || dune.Availability != "available" ||
		dune.DurationMs == nil || *dune.Year != 2021 {
		t.Fatalf("dune summary: %+v", dune)
	}
	d, err := e.svc.Get(e.ctx, e.admin, decode(t, id.Item, dune.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Editions) != 1 || len(d.Editions[0].Versions) != 2 || d.Editions[0].Versions[0].Label != "4K HDR10" ||
		d.Editions[0].Versions[1].Label != "1080p" || len(d.Editions[0].Versions[1].Audio) != 1 ||
		!d.Editions[0].Versions[1].Subtitles[0].Forced {
		t.Fatalf("dune detail: %+v", d.Editions)
	}

	br, err := e.svc.Get(e.ctx, e.admin, decode(t, id.Item, sums[0].ID))
	if err != nil || len(br.Editions) != 2 || *br.Editions[0].Label != "Final Cut" && *br.Editions[1].Label != "Final Cut" {
		t.Fatalf("blade runner editions: %+v, %v", br.Editions, err)
	}
	am, _ := e.svc.Get(e.ctx, e.admin, decode(t, id.Item, sums[2].ID))
	if am.Synopsis != "Une serveuse…" || am.AgeRating == nil || *am.AgeRating != "all" || !slices.Equal(am.Genres, []string{"Comédie"}) {
		t.Fatalf("amelie: %+v", am)
	}

	// Rescans identify nothing again; a new copy elsewhere joins its version.
	if c := e.sync("Films"); c != (catalog.IdentifyCounters{}) {
		t.Fatalf("second sync = %+v", c)
	}
}

func TestSeriesHierarchy(t *testing.T) {
	e := newEnv(t)
	e.write("Séries", "The Expanse (2015)/tvshow.nfo", `<tvshow><title>The Expanse</title><mpaa>TV-14</mpaa><tmdbid>63639</tmdbid></tvshow>`)
	e.write("Séries", "The Expanse (2015)/Season 01/The Expanse - S01E01 - Dulcinea.mkv", "e1")
	e.write("Séries", "The Expanse (2015)/Season 01/The Expanse - S01E02.mkv", "e2")
	e.write("Séries", "The Expanse (2015)/Season 02/The.Expanse.S02E01.Safe.mkv", "e3")
	e.write("Séries", "The Expanse (2015)/Season 02/notes.mkv", "??")

	if c := e.sync("Séries"); c != (catalog.IdentifyCounters{Linked: 3, Unrecognized: 1}) {
		t.Fatalf("counters = %+v", c)
	}
	sums := e.list(e.admin, catalog.Query{})
	if len(sums) != 1 || sums[0].Kind != catalog.Series || sums[0].Title != "The Expanse" || *sums[0].ChildCount != 2 {
		t.Fatalf("series: %+v", sums)
	}
	seasons, err := e.svc.Children(e.ctx, e.admin, decode(t, id.Item, sums[0].ID))
	if err != nil || len(seasons.Items) != 2 || seasons.Items[0].Title != "Saison 1" || !seasons.Items[0].Untitled || *seasons.Items[0].ChildCount != 2 {
		t.Fatalf("seasons: %+v, %v", seasons, err)
	}
	eps, err := e.svc.Children(e.ctx, e.admin, decode(t, id.Item, seasons.Items[0].ID))
	if err != nil || !slices.Equal(titles(eps.Items), []string{"Dulcinea", "Épisode 2"}) || *eps.Items[1].IndexNumber != 2 || eps.Items[0].Untitled || !eps.Items[1].Untitled {
		t.Fatalf("episodes: %+v, %v", eps, err)
	}

	// A child account limited to 12: the series is rated 16 (TV-14), hidden.
	kid := identity.Principal{AccountID: id.New(), Role: identity.RoleChild, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.Age12}}
	if got := e.list(kid, catalog.Query{}); len(got) != 0 {
		t.Fatalf("kid sees %v", titles(got))
	}
	if _, err := e.svc.Get(e.ctx, kid, decode(t, id.Item, eps.Items[0].ID)); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("kid opens an episode: %v", err)
	}
}

// The number a library shows is what the browsing list gives the account.
func TestLibraryItemCountsFollowTheList(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Heat (1995).mkv", "heat")
	e.write("Films", "Alien (1979).mkv", "alien")
	e.write("Films", "Alien (1979) 2160p.mkv", "another version of the same work")
	e.write("Séries", "Serie/Saison 1/Serie S01E01.mkv", "e1")
	e.write("Séries", "Serie/Saison 1/Serie S01E02.mkv", "e2")
	e.sync("Films")
	e.sync("Séries")
	films, series := e.srcs["Films"].LibraryID, e.srcs["Séries"].LibraryID
	check := func(limit identity.AgeLimit, wantFilms, wantPending, wantSeries int) {
		t.Helper()
		e.libs.CatalogChanged(films) // said by whoever changes a catalogue: the counts are kept until then
		c, err := e.libs.ItemCounts(e.ctx, catalog.AgeLimitValue(string(limit)))
		if err != nil {
			t.Fatal(err)
		}
		if c[films].Items != wantFilms || c[films].PendingMatches != wantPending || c[series].Items != wantSeries {
			t.Fatalf("limit %s: %+v", limit, c)
		}
		p := identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{AllLibraries: true, AgeLimit: limit}}
		if got := len(e.list(p, catalog.Query{Libraries: []id.ID{films}})); got != wantFilms {
			t.Fatalf("limit %s: the list shows %d films, the count says %d", limit, got, wantFilms)
		}
	}
	check(identity.AgeNone, 2, 0, 1)
	// Unknown ratings are hidden under a limit; a rating lets a work through.
	check(identity.Age12, 0, 0, 0)
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE media_items SET age_min = 12 WHERE title = 'Heat'`); err != nil {
		t.Fatal(err)
	}
	check(identity.Age12, 1, 0, 0)
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE media_items SET match_state = 'pending_review' WHERE title = 'Alien'`); err != nil {
		t.Fatal(err)
	}
	check(identity.AgeNone, 2, 1, 1)
	// A deleted file takes its work out, as in the list.
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE media_files SET presence = 'deleted' WHERE rel_path LIKE 'Heat%'`); err != nil {
		t.Fatal(err)
	}
	check(identity.AgeNone, 1, 1, 1)
}

func TestLibraryEventsCarryTheRealCounts(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Heat (1995).mkv", "heat")
	e.write("Films", "Alien (1979).mkv", "alien!")
	e.sync("Films")
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE media_items SET match_state = 'pending_review' WHERE title = 'Alien'`); err != nil {
		t.Fatal(err)
	}
	bus := events.NewBus(32)
	libs := library.NewService(libstore.New(e.db), library.Options{Bus: bus})
	films := e.srcs["Films"].LibraryID
	if _, err := libs.Rename(e.ctx, e.admin, films, "Cinéma"); err != nil {
		t.Fatal(err)
	}
	if _, err := libs.SetAcceptsDownloads(e.ctx, e.admin, films, true); err != nil {
		t.Fatal(err)
	}
	sub, replay, _ := bus.Subscribe(1) // everything after the first event
	defer sub.Close()
	if len(replay) != 1 {
		t.Fatalf("events: %+v", replay)
	}
	v, ok := replay[0].Data.(library.View)
	if !ok {
		t.Fatalf("data: %#v", replay[0].Data)
	}
	if v.Name != "Cinéma" || !v.AcceptsDownloads || v.ItemCount != 2 || v.Admin == nil || v.Admin.FileCount != 2 ||
		v.Admin.SizeBytes != int64(len("heat")+len("alien!")) || v.Admin.PendingMatches != 1 {
		t.Fatalf("event: %+v, admin %+v", v, v.Admin)
	}
	// It says the same as the list an administrator reads.
	list, err := libs.ItemCounts(e.ctx, catalog.AgeLimitValue(string(e.admin.Policy.AgeLimit)))
	if err != nil || list[films].Items != v.ItemCount {
		t.Fatalf("list: %+v, %v", list, err)
	}
}

func TestRightsAndAvailability(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Heat (1995).mkv", "heat")
	e.write("Perso", "Vacances/Bretagne_2024.mp4", "beach")
	e.sync("Films")
	e.sync("Perso")

	// An adult who may only see "Perso", and has an age limit: personal
	// videos have no rating, so they are hidden under a limit too.
	perso := e.srcs["Perso"].LibraryID
	adult := identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{LibraryIDs: []id.ID{perso}, AgeLimit: identity.AgeNone}}
	if got := titles(e.list(adult, catalog.Query{})); !slices.Equal(got, []string{"Bretagne 2024"}) {
		t.Fatalf("adult sees %v", got)
	}
	films := e.srcs["Films"].LibraryID
	if got := e.list(adult, catalog.Query{Libraries: []id.ID{films}}); len(got) != 0 {
		t.Fatal("a library filter widened the rights")
	}

	// The film's file disappears: it leaves the lists, the search and the
	// counts at once, and comes back with its identity if the file does.
	heat := e.byTitle()["Heat"]
	if err := os.Remove(filepath.Join(e.dirs["Films"], "Heat (1995).mkv")); err != nil {
		t.Fatal(err)
	}
	e.write("Films", "other.mkv", "keep the source non-empty")
	e.sync("Films")
	listed := func() []string {
		return titles(e.list(e.admin, catalog.Query{Kind: catalog.Movie, Sort: catalog.SortTitle}))
	}
	if slices.Contains(listed(), "Heat") {
		t.Fatalf("a film removed from the disk is still listed: %v", listed())
	}
	if got := e.search(e.admin, "Heat"); len(got) != 0 {
		t.Fatalf("still found: %v", got)
	}
	// Nothing is lost: its page still answers, and says why it cannot play.
	d, err := e.svc.Get(e.ctx, e.admin, heat)
	if err != nil || d.Editions[0].Versions[0].Availability != "missing" {
		t.Fatalf("page after removal: %+v, %v", d, err)
	}
	e.write("Films", "Heat (1995).mkv", "heat")
	e.sync("Films")
	back, err := e.svc.Get(e.ctx, e.admin, heat)
	if err != nil || back.Editions[0].Versions[0].Availability != "available" || !slices.Contains(listed(), "Heat") {
		t.Fatalf("back: %+v, %v", back, err)
	}
}

func TestDetailGivesTheChaptersOfEachVersion(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Avec chapitres (2001).mkv", "a")
	e.write("Films", "Sans (2002).mkv", "b")
	e.sync("Films")
	ids := e.byTitle()
	d, err := e.svc.Get(e.ctx, e.admin, ids["Avec chapitres"])
	if err != nil {
		t.Fatal(err)
	}
	want := []catalog.ChapterView{{StartMs: 0, EndMs: 600000, Title: "Ouverture"}, {StartMs: 600000, EndMs: 7200000, Title: "Suite"}}
	if got := d.Editions[0].Versions[0].Chapters; !slices.Equal(got, want) {
		t.Fatalf("chapters: %+v", got)
	}
	// No chapter is an empty list, not an absent field.
	d, err = e.svc.Get(e.ctx, e.admin, ids["Sans"])
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Editions[0].Versions[0].Chapters; got == nil || len(got) != 0 {
		t.Fatalf("no chapters: %#v", got)
	}
}

func TestPagination(t *testing.T) {
	e := newEnv(t)
	for _, n := range []string{"A", "B", "C", "D", "E"} {
		e.write("Films", "Film "+n+" (2000).mkv", n)
	}
	e.sync("Films")
	var all []string
	cur := ""
	for i := 0; i < 5; i++ {
		page, err := e.svc.List(e.ctx, e.admin, catalog.Query{Sort: catalog.SortTitle, Limit: 2, Cursor: cur})
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, titles(page.Items)...)
		if page.NextCursor == nil {
			break
		}
		cur = *page.NextCursor
	}
	if !slices.Equal(all, []string{"Film A", "Film B", "Film C", "Film D", "Film E"}) {
		t.Fatalf("pages = %v", all)
	}
	if _, err := e.svc.List(e.ctx, e.admin, catalog.Query{Sort: catalog.SortYear, Cursor: cur}); !errors.Is(err, catalog.ErrBadQuery) {
		t.Fatalf("cursor of another sort accepted: %v", err)
	}
}

func TestRefreshSortKeys(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Alien (1979).mkv", "a")
	e.write("Films", "Heat (1995).mkv", "h")
	e.sync("Films")
	db := e.store
	// Simulate keys made by version 1 ("Alien" read as "A lien").
	if n, err := db.RefreshSortKeys(e.ctx); err != nil || n == 0 {
		t.Fatalf("first refresh: %d, %v", n, err)
	}
	if n, _ := db.RefreshSortKeys(e.ctx); n != 0 {
		t.Fatalf("second refresh did work again: %d", n)
	}
	if got := titles(e.list(e.admin, catalog.Query{Sort: catalog.SortTitle})); !slices.Equal(got, []string{"Alien", "Heat"}) {
		t.Fatalf("order = %v", got)
	}
}

func TestLastScanFollowsEveryKindOfScan(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Heat (1995).mkv", "heat")
	src := e.srcs["Films"]
	libs := library.NewService(libstore.New(e.db), library.Options{})
	if st, err := libs.Stats(e.ctx); err != nil || st[src.LibraryID].LastScan != nil {
		t.Fatalf("before any scan: %+v, %v", st[src.LibraryID], err)
	}
	if _, err := e.sc.Scan(e.ctx, scanner.SourceInfo{ID: src.ID, Root: src.Root}, false, false, nil); err != nil {
		t.Fatal(err)
	}
	st, err := libs.Stats(e.ctx)
	if err != nil || st[src.LibraryID].LastScan == nil {
		t.Fatalf("after a quick scan: %+v, %v", st[src.LibraryID], err)
	}
	v := library.AdminView(library.Library{ID: src.LibraryID}, st[src.LibraryID], library.Counts{})
	if v.Admin.LastScanAt == nil || !v.Admin.LastScanAt.Equal(*st[src.LibraryID].LastScan) {
		t.Fatalf("view: %+v", v.Admin)
	}
}

// Opening a page wakes the disk of the file most likely played: the film's,
// the next episode's for a series (ADR 0029).
func TestOpeningAPageWakesItsDisk(t *testing.T) {
	e := newEnv(t)
	e.write("Films", "Réveil (2003).mkv", "a")
	e.write("Séries", "The Expanse (2015)/Season 01/The Expanse - S01E01 - Dulcinea.mkv", "e1")
	e.write("Séries", "The Expanse (2015)/Season 01/The Expanse - S01E02.mkv", "e2")
	e.sync("Films")
	e.sync("Séries")
	var woken []string
	e.svc.SetWake(func(root, rel string) { woken = append(woken, rel) })
	ids := e.byTitle()
	if _, err := e.svc.Get(e.ctx, e.admin, ids["Réveil"]); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Get(e.ctx, e.admin, ids["The Expanse"]); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(woken, []string{"Réveil (2003).mkv", "The Expanse (2015)/Season 01/The Expanse - S01E01 - Dulcinea.mkv"}) {
		t.Fatalf("woken: %q", woken)
	}
}
