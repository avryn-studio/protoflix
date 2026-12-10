package sqlstore_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// account inserts a real account (the tables reference it).
func (e *env) account(limit identity.AgeLimit) identity.Principal {
	e.t.Helper()
	a := id.New()
	if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
		VALUES (?, ?, ?, 'x', 'adult', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, a.Bytes(), a.String()+"@x.test", a.String()+"@x.test"); err != nil {
		e.t.Fatal(err)
	}
	return identity.Principal{AccountID: a, Role: identity.RoleAdult, Policy: identity.Policy{AllLibraries: true, AgeLimit: limit}}
}

func (e *env) progress(p identity.Principal, item id.ID, pos int64, done bool, at int64) {
	e.t.Helper()
	c := 0
	if done {
		c = 1
	}
	if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO playback_progress (account_id, item_id, position_ms, duration_ms, completed, client_event_at, updated_at)
		VALUES (?, ?, ?, 100000, ?, ?, ?)`, p.AccountID.Bytes(), item.Bytes(), pos, c, at, at); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) watched(p identity.Principal, item id.ID, at int64) {
	e.t.Helper()
	if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO watch_history (id, account_id, item_id, watched_at) VALUES (?, ?, ?, ?)`,
		id.New().Bytes(), p.AccountID.Bytes(), item.Bytes(), at); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) sql(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Writer().ExecContext(e.ctx, q, args...); err != nil {
		e.t.Fatal(err)
	}
}

// byTitle finds top-level items by title.
func (e *env) byTitle() map[string]id.ID {
	e.t.Helper()
	out := map[string]id.ID{}
	for _, s := range e.list(e.admin, catalog.Query{Sort: catalog.SortTitle}) {
		i, err := id.Decode(id.Item, s.ID)
		if err != nil {
			e.t.Fatal(err)
		}
		out[s.Title] = i
	}
	return out
}

func (e *env) episodes(series id.ID) []id.ID {
	e.t.Helper()
	seasons, err := e.svc.Children(e.ctx, e.admin, series)
	if err != nil || len(seasons.Items) == 0 {
		e.t.Fatalf("seasons: %+v %v", seasons, err)
	}
	var out []id.ID
	for _, se := range seasons.Items {
		sid, _ := id.Decode(id.Item, se.ID)
		eps, err := e.svc.Children(e.ctx, e.admin, sid)
		if err != nil {
			e.t.Fatal(err)
		}
		for _, ep := range eps.Items {
			i, _ := id.Decode(id.Item, ep.ID)
			out = append(out, i)
		}
	}
	return out
}

func personalEnv(t *testing.T) (*env, map[string]id.ID) {
	t.Helper()
	e := newEnv(t)
	e.write("Films", "Heat (1995).mkv", "heat")
	e.write("Films", "Alien (1979).mkv", "alien")
	e.write("Films", "Dune (2021).mkv", "dune")
	e.write("Séries", "Serie/Saison 2/Serie S02E03.mkv", "e3")
	e.write("Séries", "Serie/Saison 2/Serie S02E04.mkv", "e4")
	e.sync("Films")
	e.sync("Séries")
	return e, e.byTitle()
}

func listTitles(t *testing.T, e *env, p identity.Principal) []string {
	t.Helper()
	page, err := e.svc.MyList(e.ctx, p, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	return titles(page.Items)
}

func TestMyList(t *testing.T) {
	e, items := personalEnv(t)
	alice, bob := e.account(identity.AgeNone), e.account(identity.AgeNone)
	for _, n := range []string{"Heat", "Alien", "Serie"} {
		if err := e.svc.AddToList(e.ctx, alice, items[n]); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond) // the order is the time added
	}
	if got := listTitles(t, e, alice); !slices.Equal(got, []string{"Serie", "Alien", "Heat"}) {
		t.Fatalf("list: %v", got)
	}
	// Private: another account, an administrator included, has its own.
	if got := listTitles(t, e, bob); len(got) != 0 {
		t.Fatalf("bob sees %v", got)
	}
	admin := e.account(identity.AgeNone)
	admin.Role = identity.RoleAdmin
	if got := listTitles(t, e, admin); len(got) != 0 {
		t.Fatalf("an administrator sees %v", got)
	}
	// Twice changes nothing; removing is idempotent and only touches mine.
	if err := e.svc.AddToList(e.ctx, alice, items["Heat"]); err != nil {
		t.Fatal(err)
	}
	if got := listTitles(t, e, alice); got[2] != "Heat" {
		t.Fatalf("second add moved it: %v", got)
	}
	if err := e.svc.RemoveFromList(e.ctx, bob, items["Heat"]); err != nil {
		t.Fatal(err)
	}
	if got := listTitles(t, e, alice); len(got) != 3 {
		t.Fatalf("bob removed from alice's list: %v", got)
	}
	for range 2 {
		if err := e.svc.RemoveFromList(e.ctx, alice, items["Heat"]); err != nil {
			t.Fatal(err)
		}
	}
	// Only works: not an episode, and nothing that cannot be seen.
	if err := e.svc.AddToList(e.ctx, alice, e.episodes(items["Serie"])[0]); !errors.Is(err, catalog.ErrNotListable) {
		t.Fatalf("episode: %v", err)
	}
	if err := e.svc.AddToList(e.ctx, alice, id.New()); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	kid := e.account(identity.Age12)
	if err := e.svc.AddToList(e.ctx, kid, items["Alien"]); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("hidden from this account: %v", err)
	}

	// Pages.
	page, err := e.svc.MyList(e.ctx, alice, "", 1)
	if err != nil || len(page.Items) != 1 || page.NextCursor == nil || page.Items[0].Title != "Serie" {
		t.Fatalf("page 1: %+v %v", page, err)
	}
	page, err = e.svc.MyList(e.ctx, alice, *page.NextCursor, 1)
	if err != nil || len(page.Items) != 1 || page.NextCursor != nil || page.Items[0].Title != "Alien" {
		t.Fatalf("page 2: %+v %v", page, err)
	}
	if _, err := e.svc.MyList(e.ctx, alice, "nope", 1); !errors.Is(err, catalog.ErrBadQuery) {
		t.Fatalf("bad cursor: %v", err)
	}

	// Access lost: hidden, not erased.
	e.sql(`UPDATE media_items SET age_min = 16 WHERE title = 'Alien'`)
	limited := alice
	limited.Policy.AgeLimit = identity.Age12
	if got := listTitles(t, e, limited); slices.Contains(got, "Alien") {
		t.Fatalf("over the age limit: %v", got)
	}
	if got := listTitles(t, e, alice); !slices.Contains(got, "Alien") {
		t.Fatalf("erased: %v", got)
	}
	other := alice
	other.Policy.AllLibraries, other.Policy.LibraryIDs = false, []id.ID{e.srcs["Séries"].LibraryID}
	if got := listTitles(t, e, other); !slices.Equal(got, []string{"Serie"}) {
		t.Fatalf("library no longer visible: %v", got)
	}
	// All files deleted: hidden as in the browsing list.
	e.sql(`UPDATE media_files SET presence = 'deleted' WHERE rel_path LIKE 'Alien%'`)
	if got := listTitles(t, e, alice); slices.Contains(got, "Alien") {
		t.Fatalf("deleted: %v", got)
	}
}

func TestContinue(t *testing.T) {
	e, items := personalEnv(t)
	alice, bob := e.account(identity.AgeNone), e.account(identity.AgeNone)
	eps := e.episodes(items["Serie"])
	e.progress(alice, items["Heat"], 5000, false, 100)
	e.progress(alice, items["Alien"], 90000, true, 300) // finished
	e.progress(alice, items["Dune"], 0, false, 400)     // barely opened
	e.progress(alice, eps[0], 1000, false, 200)
	e.progress(alice, eps[1], 2000, false, 250) // the later episode wins
	e.progress(bob, items["Dune"], 7000, false, 500)

	got, err := e.svc.Continue(e.ctx, alice, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("entries: %+v", got)
	}
	ep := got[0]
	if ep.Item.Kind != catalog.Episode || ep.ParentTitle != "Serie" || ep.SeasonNumber == nil || *ep.SeasonNumber != 2 || ep.Item.IndexNumber == nil || *ep.Item.IndexNumber != 4 ||
		ep.PositionMs != 2000 || ep.DurationMs != 100000 || ep.UpdatedAt.UnixMilli() != 250 {
		t.Fatalf("episode: %+v", ep)
	}
	if ep.ParentID != id.Encode(id.Item, items["Serie"]) {
		t.Fatalf("parent_id: %s", ep.ParentID)
	}
	if ep.Item.Availability != "available" {
		t.Fatalf("availability: %+v", ep.Item)
	}
	film := got[1]
	if film.Item.Title != "Heat" || film.ParentTitle != "" || film.ParentID != "" || film.SeasonNumber != nil || film.PositionMs != 5000 {
		t.Fatalf("film: %+v", film)
	}
	// The limit counts works, not episodes.
	if one, err := e.svc.Continue(e.ctx, alice, 1); err != nil || len(one) != 1 || one[0].Item.Kind != catalog.Episode {
		t.Fatalf("limit: %+v %v", one, err)
	}
	if b, err := e.svc.Continue(e.ctx, bob, 0); err != nil || len(b) != 1 || b[0].Item.Title != "Dune" {
		t.Fatalf("bob: %+v %v", b, err)
	}
	// The limit applies through the series' rating, and an empty answer is a list.
	limited := alice
	limited.Policy.AgeLimit = identity.Age12
	e.sql(`UPDATE media_items SET age_min = 12 WHERE title = 'Serie' AND parent_id IS NULL`)
	if l, err := e.svc.Continue(e.ctx, limited, 0); err != nil || len(l) != 1 || l[0].ParentTitle != "Serie" {
		t.Fatalf("rated series: %+v %v", l, err)
	}
	none := alice
	none.Policy.AllLibraries, none.Policy.LibraryIDs = false, nil
	if n, err := e.svc.Continue(e.ctx, none, 0); err != nil || n == nil || len(n) != 0 {
		t.Fatalf("no library: %#v %v", n, err)
	}
	// The episode's own file is gone: not playable, so not offered.
	e.sql(`UPDATE media_files SET presence = 'deleted' WHERE rel_path LIKE '%S02E04%'`)
	if l, err := e.svc.Continue(e.ctx, alice, 0); err != nil || l[0].Item.IndexNumber == nil || *l[0].Item.IndexNumber != 3 {
		t.Fatalf("file gone: %+v %v", l, err)
	}
}

func TestContinueGoesOnToTheNextEpisode(t *testing.T) {
	e, items := personalEnv(t)
	e.write("Séries", "Serie/Saison 1/Serie S01E01.mkv", "s1e1")
	e.write("Séries", "Serie/Saison 3/Serie S03E01.mkv", "s3e1")
	e.sync("Séries")
	byNumber := map[string]id.ID{}
	seasons, err := e.svc.Children(e.ctx, e.admin, items["Serie"])
	if err != nil {
		t.Fatal(err)
	}
	for _, se := range seasons.Items {
		sid, _ := id.Decode(id.Item, se.ID)
		eps, err := e.svc.Children(e.ctx, e.admin, sid)
		if err != nil {
			t.Fatal(err)
		}
		for _, ep := range eps.Items {
			i, _ := id.Decode(id.Item, ep.ID)
			byNumber[fmt.Sprintf("S%dE%d", *se.IndexNumber, *ep.IndexNumber)] = i
		}
	}
	if len(byNumber) != 4 {
		t.Fatalf("episodes: %v", byNumber)
	}
	next := func(p identity.Principal) string {
		t.Helper()
		got, err := e.svc.Continue(e.ctx, p, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 0 {
			return "none"
		}
		if len(got) > 1 {
			t.Fatalf("one entry per work: %+v", got)
		}
		r := got[0]
		kind := "resume"
		if r.UpNext {
			kind = "next"
		}
		if r.ParentTitle != "Serie" || r.DurationMs == 0 {
			t.Fatalf("entry: %+v", r)
		}
		return fmt.Sprintf("%s S%dE%d at %d", kind, *r.SeasonNumber, *r.Item.IndexNumber, r.PositionMs)
	}
	for _, c := range []struct {
		name string
		acts func(p identity.Principal)
		want string
	}{
		{"finished: the next in the season", func(p identity.Principal) {
			e.progress(p, byNumber["S2E3"], 90000, true, 100)
		}, "next S2E4 at 0"},
		{"last of a season: the next season", func(p identity.Principal) {
			e.progress(p, byNumber["S2E4"], 90000, true, 100)
		}, "next S3E1 at 0"},
		{"the next already seen is skipped", func(p identity.Principal) {
			e.progress(p, byNumber["S2E4"], 90000, true, 50)
			e.progress(p, byNumber["S2E3"], 90000, true, 100)
		}, "next S3E1 at 0"},
		{"rewatching an old one leads on from it", func(p identity.Principal) {
			e.progress(p, byNumber["S3E1"], 90000, true, 50)
			e.progress(p, byNumber["S1E1"], 90000, true, 100)
		}, "next S2E3 at 0"},
		{"the next begun keeps its position", func(p identity.Principal) {
			e.progress(p, byNumber["S2E4"], 7000, false, 50)
			e.progress(p, byNumber["S2E3"], 90000, true, 100)
		}, "next S2E4 at 7000"},
		{"an episode under way wins", func(p identity.Principal) {
			e.progress(p, byNumber["S2E3"], 90000, true, 50)
			e.progress(p, byNumber["S3E1"], 5000, false, 100)
		}, "resume S3E1 at 5000"},
		{"past the last: what was left under way", func(p identity.Principal) {
			e.progress(p, byNumber["S2E3"], 5000, false, 50)
			e.progress(p, byNumber["S3E1"], 90000, true, 100)
		}, "resume S2E3 at 5000"},
		{"the whole series seen: gone", func(p identity.Principal) {
			for _, n := range []string{"S1E1", "S2E3", "S2E4", "S3E1"} {
				e.progress(p, byNumber[n], 90000, true, 100)
			}
		}, "none"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := e.account(identity.AgeNone)
			c.acts(p)
			if got := next(p); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
	// Another account's progress does not count; it has its own next episode.
	alice, bob := e.account(identity.AgeNone), e.account(identity.AgeNone)
	e.progress(alice, byNumber["S2E3"], 90000, true, 100)
	e.progress(bob, byNumber["S2E4"], 90000, true, 100)
	e.progress(bob, byNumber["S1E1"], 90000, true, 200)
	if got := next(bob); got != "next S2E3 at 0" {
		t.Fatalf("bob: %s", got)
	}
	// A finished film leaves, a next episode off the disk is passed over.
	carol := e.account(identity.AgeNone)
	e.progress(carol, items["Heat"], 90000, true, 300)
	e.progress(carol, byNumber["S2E3"], 90000, true, 100)
	e.sql(`UPDATE media_files SET presence = 'missing' WHERE rel_path LIKE '%S02E04%'`)
	if got := next(carol); got != "next S3E1 at 0" {
		t.Fatalf("carol: %s", got)
	}
}

func TestSeriesPageOffersTheNextEpisode(t *testing.T) {
	e, items := personalEnv(t)
	e.write("Séries", "Serie/Specials/Serie S00E01.mkv", "special")
	e.sync("Séries")
	eps := e.episodes(items["Serie"])
	numbered := map[int]id.ID{} // by episode number in season 2
	seasons, _ := e.svc.Children(e.ctx, e.admin, items["Serie"])
	var season2 id.ID
	for _, se := range seasons.Items {
		if *se.IndexNumber == 2 {
			season2, _ = id.Decode(id.Item, se.ID)
		}
	}
	children, _ := e.svc.Children(e.ctx, e.admin, season2)
	for _, c := range children.Items {
		i, _ := id.Decode(id.Item, c.ID)
		numbered[*c.IndexNumber] = i
	}
	if len(eps) != 3 || len(numbered) != 2 {
		t.Fatalf("episodes: %d, season 2: %v", len(eps), numbered)
	}
	next := func(p identity.Principal, item id.ID) string {
		t.Helper()
		d, err := e.svc.Get(e.ctx, p, item)
		if err != nil {
			t.Fatal(err)
		}
		if d.NextEpisodeID == nil {
			return ""
		}
		return *d.NextEpisodeID
	}
	enc := func(i id.ID) string { return id.Encode(id.Item, i) }
	alice := e.account(identity.AgeNone)
	if got := next(alice, items["Serie"]); got != enc(numbered[3]) {
		t.Fatalf("not started: %s, a regular episode first, not the special", got)
	}
	e.progress(alice, numbered[3], 90000, true, 100)
	if got := next(alice, items["Serie"]); got != enc(numbered[4]) {
		t.Fatalf("after episode 3: %s", got)
	}
	if got := next(alice, season2); got != enc(numbered[4]) {
		t.Fatalf("the season's page: %s", got)
	}
	bob := e.account(identity.AgeNone)
	if got := next(bob, items["Serie"]); got != enc(numbered[3]) {
		t.Fatalf("another account: %s", got)
	}
	e.progress(alice, numbered[4], 90000, true, 200)
	if got := next(alice, items["Serie"]); got != "" {
		t.Fatalf("everything regular seen after the last: %s", got)
	}
	// A film has none.
	if got := next(alice, items["Heat"]); got != "" {
		t.Fatalf("film: %s", got)
	}
}

func TestHistory(t *testing.T) {
	e, items := personalEnv(t)
	alice, bob := e.account(identity.AgeNone), e.account(identity.AgeNone)
	eps := e.episodes(items["Serie"])
	e.watched(alice, items["Heat"], 100)
	e.watched(alice, eps[1], 200)
	e.watched(alice, items["Heat"], 300) // watched again
	e.watched(bob, items["Alien"], 400)

	page, err := e.svc.History(e.ctx, alice, "", 2)
	if err != nil || len(page.Items) != 2 || page.NextCursor == nil {
		t.Fatalf("page 1: %+v %v", page, err)
	}
	if page.Items[0].Item.Title != "Heat" || page.Items[0].ParentID != "" || page.Items[0].WatchedAt.UnixMilli() != 300 || page.Items[1].ParentTitle != "Serie" ||
		page.Items[1].ParentID != id.Encode(id.Item, items["Serie"]) ||
		page.Items[1].SeasonNumber == nil || *page.Items[1].SeasonNumber != 2 {
		t.Fatalf("entries: %+v", page.Items)
	}
	page, err = e.svc.History(e.ctx, alice, *page.NextCursor, 2)
	if err != nil || len(page.Items) != 1 || page.NextCursor != nil || page.Items[0].WatchedAt.UnixMilli() != 100 {
		t.Fatalf("page 2: %+v %v", page, err)
	}
	if _, err := e.svc.History(e.ctx, alice, "nope", 2); !errors.Is(err, catalog.ErrBadQuery) {
		t.Fatalf("bad cursor: %v", err)
	}
	// A cursor of the list does not serve here.
	e.svc.AddToList(e.ctx, alice, items["Heat"])
	e.svc.AddToList(e.ctx, alice, items["Alien"])
	lp, err := e.svc.MyList(e.ctx, alice, "", 1)
	if err != nil || lp.NextCursor == nil {
		t.Fatalf("list page: %+v %v", lp, err)
	}
	if _, err := e.svc.History(e.ctx, alice, *lp.NextCursor, 2); !errors.Is(err, catalog.ErrBadQuery) {
		t.Fatalf("foreign cursor: %v", err)
	}

	// Rights apply; clearing touches only the account and only its history.
	limited := alice
	limited.Policy.AgeLimit = identity.Age12
	if p, err := e.svc.History(e.ctx, limited, "", 0); err != nil || len(p.Items) != 0 {
		t.Fatalf("unrated under a limit: %+v %v", p, err)
	}
	e.progress(alice, items["Dune"], 5000, false, 100) // started, never finished: not in the history
	e.progress(alice, items["Heat"], 100000, true, 300)
	e.progress(alice, eps[1], 100000, true, 200)
	e.progress(bob, items["Heat"], 100000, true, 300)
	hasProgress := func(p identity.Principal, item id.ID) bool {
		t.Helper()
		var n int
		if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT count(*) FROM playback_progress WHERE account_id = ? AND item_id = ?`,
			p.AccountID.Bytes(), item.Bytes()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}

	// One viewing goes, by its own ID: the other one of the same work stays in
	// the history, but the work leaves « Reprendre » (the owner's decision,
	// 2026-12-01): where alice stood in it goes, nobody else's.
	all, _ := e.svc.History(e.ctx, alice, "", 0)
	if len(all.Items) != 3 || all.Items[0].ID == all.Items[2].ID || !strings.HasPrefix(all.Items[0].ID, "hst_") {
		t.Fatalf("entry ids: %+v", all.Items)
	}
	heat, err := id.Decode(id.HistoryEntry, all.Items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RemoveFromHistory(e.ctx, bob, heat); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("bob removed alice's entry: %v", err)
	}
	if err := e.svc.RemoveFromHistory(e.ctx, alice, heat); err != nil {
		t.Fatal(err)
	}
	left, _ := e.svc.History(e.ctx, alice, "", 0)
	if len(left.Items) != 2 || left.Items[0].ID != all.Items[1].ID || left.Items[1].ID != all.Items[2].ID {
		t.Fatalf("after removing one: %+v", left.Items)
	}
	if hasProgress(alice, items["Heat"]) || !hasProgress(bob, items["Heat"]) || !hasProgress(alice, eps[1]) || !hasProgress(alice, items["Dune"]) {
		t.Fatal("removing an entry: only that work's resume point of that account goes")
	}
	if err := e.svc.RemoveFromHistory(e.ctx, alice, heat); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("removed twice: %v", err)
	}

	// What each account listened to through the music player (ADR 0057).
	plays := func(p identity.Principal) int {
		t.Helper()
		var n int
		if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT count(*) FROM music_plays WHERE account_id = ?`, p.AccountID.Bytes()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, p := range []identity.Principal{alice, bob} {
		if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO music_plays (account_id, song, artist, played_ms, at) VALUES (?, 'trk', 'Nekfeu', 200000, 1)`, p.AccountID.Bytes()); err != nil {
			t.Fatal(err)
		}
	}

	if err := e.svc.ClearHistory(e.ctx, alice); err != nil {
		t.Fatal(err)
	}
	if plays(alice) != 0 || plays(bob) != 1 {
		t.Fatalf("clearing alice's history: her music plays go, bob's stay (%d, %d)", plays(alice), plays(bob))
	}
	if p, _ := e.svc.History(e.ctx, alice, "", 0); len(p.Items) != 0 {
		t.Fatalf("after clearing: %+v", p)
	}
	if p, _ := e.svc.History(e.ctx, bob, "", 0); len(p.Items) != 1 {
		t.Fatalf("bob's history: %+v", p)
	}
	// The works of the history leave « Reprendre » with it; one started and
	// never finished was not in it and keeps its place.
	if hasProgress(alice, eps[1]) || !hasProgress(alice, items["Dune"]) || !hasProgress(bob, items["Heat"]) {
		t.Fatal("clearing: the history's works must lose their resume point, and only those")
	}
	if c, _ := e.svc.Continue(e.ctx, alice, 0); len(c) != 1 || c[0].Item.Title != "Dune" {
		t.Fatalf("« Reprendre » after clearing: %+v", c)
	}
}

func TestAccountDeletionTakesItsListAlong(t *testing.T) {
	e, items := personalEnv(t)
	alice := e.account(identity.AgeNone)
	if err := e.svc.AddToList(e.ctx, alice, items["Heat"]); err != nil {
		t.Fatal(err)
	}
	e.sql(`DELETE FROM accounts WHERE id = ?`, alice.AccountID.Bytes())
	var n int
	if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT count(*) FROM account_lists`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d rows, %v", n, err)
	}
}

// TestContinueAfterAChainOfEpisodes replays an evening on the TV (2026-12-06):
// the viewer opens S02E17 from the home screen's row, the player goes on by
// itself to E18, E19, E20, starts E21, and the TV is turned off a few seconds
// later. Each next episode's session begins before the one before it saves
// its end. « Reprendre », and the series' own next episode, must name E21 the
// next day, not E17 where the evening began.
func TestContinueAfterAChainOfEpisodes(t *testing.T) {
	e, _ := personalEnv(t)
	for n := 16; n <= 22; n++ {
		e.write("Séries", fmt.Sprintf("Lost/Saison 2/Lost S02E%02d.mkv", n), fmt.Sprintf("lost%d", n))
	}
	e.sync("Séries")
	lost := e.byTitle()["Lost"]
	ep := map[int]id.ID{}
	for i, x := range e.episodes(lost) {
		ep[16+i] = x
	}
	if len(ep) != 7 {
		t.Fatalf("episodes: %v", ep)
	}
	alice := e.account(identity.AgeNone)
	// What the player sends: the latest client event wins, as UpsertProgress does.
	save := func(n int, pos int64, done bool, at int64) {
		t.Helper()
		c := 0
		if done {
			c = 1
		}
		e.sql(`INSERT INTO playback_progress (account_id, item_id, position_ms, duration_ms, completed, client_event_at, updated_at)
			VALUES (?, ?, ?, 2600000, ?, ?, ?)
			ON CONFLICT (account_id, item_id) DO UPDATE SET position_ms = excluded.position_ms, completed = excluded.completed,
				client_event_at = excluded.client_event_at, updated_at = excluded.updated_at
			WHERE excluded.client_event_at >= playback_progress.client_event_at`,
			alice.AccountID.Bytes(), ep[n].Bytes(), pos, c, at, at)
	}
	resume := func() string {
		t.Helper()
		got, err := e.svc.Continue(e.ctx, alice, 0)
		if err != nil || len(got) != 1 {
			t.Fatalf("« Reprendre »: %+v %v", got, err)
		}
		kind := "resume"
		if got[0].UpNext {
			kind = "next"
		}
		return fmt.Sprintf("%s E%d", kind, *got[0].Item.IndexNumber)
	}
	seriesNext := func() id.ID {
		t.Helper()
		d, err := e.svc.Get(e.ctx, alice, lost)
		if err != nil || d.NextEpisodeID == nil {
			t.Fatalf("series' next episode: %+v %v", d.NextEpisodeID, err)
		}
		return decode(t, id.Item, *d.NextEpisodeID)
	}

	save(16, 2551048, true, 1_000) // the evening before
	if got := resume(); got != "next E17" {
		t.Fatalf("before the evening: %s", got)
	}
	at := int64(10_000)
	for n := 17; n <= 20; n++ {
		save(n, 0, false, at)            // the session starts: nothing seen yet
		save(n, 600_000, false, at+600)  // saved while it plays
		save(n+1, 0, false, at+2_550)    // the next one begins over the credits...
		save(n, 2556000, true, at+2_560) // ...before this one's last save
		if got, want := resume(), fmt.Sprintf("next E%d", n+1); got != want {
			t.Fatalf("after E%d: %s, want %s", n, got, want)
		}
		at += 2_600
	}
	save(21, 1_000, false, at) // E21 plays a second, then the TV goes off
	if got := resume(); got != "resume E21" {
		t.Fatalf("the next day: %s", got)
	}
	if got := seriesNext(); got != ep[21] {
		t.Fatalf("the series' next episode: %v, want E21 %v", got, ep[21])
	}
}
