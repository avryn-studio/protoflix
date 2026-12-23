package sqlstore_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/requests"
	reqstore "protoflix/server/internal/requests/sqlstore"
)

// askSource is a source of films and series with a few works. 77 is both a film and a series.
type askSource struct {
	metadata.Provider
	details int
}

func (*askSource) Name() string { return "tmdb" }

func (*askSource) Search(_ context.Context, kind metadata.Kind, title string, year int) ([]metadata.Candidate, error) {
	var out []metadata.Candidate
	for _, c := range []struct {
		k metadata.Kind
		c metadata.Candidate
	}{
		{metadata.Movie, metadata.Candidate{ID: "1", Title: "Dune", Year: 2021, PosterPath: "/dune.jpg"}},
		{metadata.Movie, metadata.Candidate{ID: "2", Title: "Dune", Year: 1984}},
		{metadata.Movie, metadata.Candidate{ID: "3", Title: "Duel sombre", Year: 1999}},
		{metadata.Movie, metadata.Candidate{ID: "4", Title: "Dune sans âge", Year: 2000}},
		{metadata.Movie, metadata.Candidate{ID: "5", Title: "Blade Runner 2049", Year: 2017}},
		{metadata.Movie, metadata.Candidate{ID: "77", Title: "Homonyme", Year: 2001}},
		{metadata.Series, metadata.Candidate{ID: "77", Title: "Serie", Year: 2010}},
	} {
		if c.k == kind && strings.Contains(strings.ToLower(c.c.Title), strings.ToLower(title)) && (year == 0 || year == c.c.Year) {
			out = append(out, c.c)
		}
	}
	return out, nil
}

func (s *askSource) Details(_ context.Context, kind metadata.Kind, i string) (metadata.Details, error) {
	s.details++
	age := func(n int) *int { return &n }
	d, ok := map[string]metadata.Details{
		"movie-1":   {Title: "Dune", Year: 2021, AgeMin: age(10), Images: []metadata.Image{{Kind: "poster", Path: "/dune.jpg"}}},
		"movie-2":   {Title: "Dune", Year: 1984, AgeMin: age(0)},
		"movie-3":   {Title: "Duel sombre", Year: 1999, AgeMin: age(16)},
		"movie-4":   {Title: "Dune sans âge", Year: 2000},
		"movie-77":  {Title: "Homonyme", Year: 2001, AgeMin: age(0)},
		"series-77": {Title: "Serie", Year: 2010, AgeMin: age(0), Seasons: []metadata.SeasonRef{{Number: 1, Title: "Saison 1"}, {Number: 2, Title: "Saison 2"}, {Number: 3, Title: "Saison 3"}}},
	}[string(kind)+"-"+i]
	if !ok {
		var n int
		if _, err := fmt.Sscanf(i, "%d", &n); err != nil || n < 1000 {
			return metadata.Details{}, metadata.ErrNotFound
		}
		d = metadata.Details{Title: "Film " + i, AgeMin: age(0)}
	}
	d.ID = i
	return d, nil
}

type askEnv struct {
	*adviceEnv
	src    *askSource
	req    *requests.Service
	mod    *requests.Module
	news   []string
	keys   map[string]bool
	looked int
}

func newAskEnv(t *testing.T) *askEnv {
	a := &askEnv{adviceEnv: newAdviceEnv(t), src: &askSource{}, keys: map[string]bool{}}
	bus := events.NewBus(64)
	a.bus, _, _ = bus.Subscribe(0)
	a.req = requests.New(requests.Options{Store: reqstore.New(a.db), Accounts: a.house, Titles: a.svc, Bus: bus,
		Source: func() metadata.Provider { return a.src },
		Tell: func(_ context.Context, n requests.News) error {
			if a.keys[n.Key] { // as the notifications do
				return nil
			}
			a.keys[n.Key] = true
			who, what := "admins", map[requests.NewsKind]string{requests.NewRequest: "new from " + n.From, requests.TitleArrived: "arrived"}[n.Kind]
			if n.Kind != requests.NewRequest {
				who = a.house[n.Account].DisplayName
			}
			if n.Kind == requests.Answered {
				what = string(n.Request.State)
			}
			a.news = append(a.news, who+": "+n.Request.Title+" "+what)
			return nil
		},
		Look: func() { a.looked++ }, Now: func() time.Time { return a.now }})
	a.mod = &requests.Module{S: a.req}
	a.mod.Configure(a.ctx, true, map[string]any{"waiting_max": float64(3)})
	return a
}

func (a *askEnv) boss() *identity.Principal {
	p := a.person("Patron", identity.AgeNone)
	p.Role = identity.RoleAdmin
	a.sql(`UPDATE accounts SET role = 'admin' WHERE id = ?`, p.AccountID.Bytes())
	return p
}

func (a *askEnv) ask(p *identity.Principal, title string, season int, note string) (requests.View, error) {
	in := requests.Input{TitleID: title, Note: note}
	if season >= 0 {
		in.Season = &season
	}
	a.now = a.now.Add(time.Second)
	return a.req.Ask(a.ctx, *p, in)
}

func (a *askEnv) mustAsk(p *identity.Principal, title string, season int, note string) requests.View {
	a.t.Helper()
	v, err := a.ask(p, title, season, note)
	if err != nil {
		a.t.Fatal(err)
	}
	return v
}

func (a *askEnv) refuseAsk(p *identity.Principal, title string, season int, want error) {
	a.t.Helper()
	if _, err := a.ask(p, title, season, ""); !errors.Is(err, want) {
		a.t.Fatalf("ask %s: %v, want %v", title, err, want)
	}
}

func (a *askEnv) mine(p *identity.Principal) requests.List {
	a.t.Helper()
	l, err := a.req.Mine(a.ctx, *p)
	if err != nil {
		a.t.Fatal(err)
	}
	return l
}

func (a *askEnv) all(p *identity.Principal) []requests.AdminView {
	a.t.Helper()
	l, err := a.req.All(a.ctx, *p)
	if err != nil {
		a.t.Fatal(err)
	}
	return l
}

func (a *askEnv) decide(p *identity.Principal, r requests.AdminView, s requests.State, reason string) requests.AdminView {
	a.t.Helper()
	a.now = a.now.Add(time.Second)
	v, err := a.req.Decide(a.ctx, *p, decode(a.t, id.Request, r.ID), s, reason)
	if err != nil {
		a.t.Fatal(err)
	}
	return v
}

func (a *askEnv) heard(want ...string) {
	a.t.Helper()
	got := a.news
	a.news = nil
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		a.t.Fatalf("heard %q, want %q", got, want)
	}
}

// identified gives a work its TMDB id, as the matching does.
func (a *askEnv) identified(title, tmdb string, age int) {
	a.t.Helper()
	a.sql(`INSERT INTO external_ids (item_id, library_id, provider, external_id) SELECT id, library_id, 'tmdb', ? FROM media_items WHERE title = ? AND parent_id IS NULL`, tmdb, title)
	a.sql(`UPDATE media_items SET age_min = ? WHERE title = ?`, age, title)
}

// Two people ask for one title: one request, one word to the administrators,
// and neither learns of the other. Accepted, then arrived, each hears of it.
func TestARequestFromStartToEnd(t *testing.T) {
	a := newAskEnv(t)
	boss, lea, tom := a.boss(), a.person("Léa", identity.AgeNone), a.person("Tom", identity.AgeNone)

	found, err := a.req.Search(a.ctx, *lea, "dune 2021")
	if err != nil || len(found) != 1 || found[0].ID != "movie-1" || found[0].ItemID != nil || len(found[0].Asked) != 0 ||
		found[0].PosterURL == nil || *found[0].PosterURL != "/api/v1/me/requests/titles/movie-1/poster" {
		t.Fatalf("search: %+v %v", found, err)
	}
	if found, err = a.req.Search(a.ctx, *lea, "Blade Runner 2049"); err != nil || len(found) != 1 {
		t.Fatalf("a year in the name: %+v %v", found, err)
	}
	v := a.mustAsk(lea, "movie-1", -1, "  Pour\u202e dimanche\n soir ")
	if v.State != requests.Pending || v.Note != "Pour dimanche soir" || v.Title != "Dune" || v.Year == nil || *v.Year != 2021 || v.Season != nil {
		t.Fatalf("asked: %+v", v)
	}
	a.heard("admins: Dune new from Léa")
	if again := a.mustAsk(lea, "movie-1", -1, ""); again.ID != v.ID {
		t.Fatal("asked twice, two requests")
	}
	other := a.mustAsk(tom, "movie-1", -1, "Moi aussi")
	a.heard() // the administrators know already
	if other.ID == v.ID || other.State != requests.Pending || other.Note != "Moi aussi" {
		t.Fatalf("joined: %+v", other)
	}
	if found, _ = a.req.Search(a.ctx, *tom, "dune 2021"); len(found[0].Asked) != 1 || found[0].Asked[0].ID != other.ID {
		t.Fatalf("what Tom asked: %+v", found[0].Asked)
	}
	list := a.all(boss)
	if len(list) != 1 || len(list[0].Askers) != 2 || list[0].Askers[0].Name != "Léa" || list[0].Askers[0].Note != "Pour dimanche soir" || list[0].ItemID != nil {
		t.Fatalf("administrator's list: %+v", list)
	}

	if r := a.decide(boss, list[0], requests.Accepted, ""); r.State != requests.Accepted {
		t.Fatalf("accepted: %+v", r)
	}
	a.heard("Léa: Dune accepted", "Tom: Dune accepted")
	a.decide(boss, list[0], requests.Accepted, "")
	a.heard()

	// Nothing yet; then the catalogue learns what the file is.
	a.req.LookForArrivals(a.ctx)
	a.heard()
	a.identified("Dune", "1", 10)
	a.req.LookForArrivals(a.ctx)
	a.heard("Léa: Dune arrived", "Tom: Dune arrived")
	a.req.LookForArrivals(a.ctx)
	a.heard()
	if m := a.mine(lea).Items; len(m) != 1 || m[0].State != requests.Arrived || m[0].ItemID == nil || *m[0].ItemID != id.Encode(id.Item, a.items["Dune"]) {
		t.Fatalf("arrived: %+v", m)
	}
	if l := a.all(boss); l[0].State != requests.Arrived || !l[0].Askers[1].CanOpen {
		t.Fatalf("closed: %+v", l[0])
	}
	if _, err := a.req.Decide(a.ctx, *boss, decode(t, id.Request, list[0].ID), requests.Refused, ""); !errors.Is(err, requests.ErrClosed) {
		t.Fatalf("refused once arrived: %v", err)
	}
	a.refuseAsk(lea, "movie-1", -1, requests.ErrHere)

	// Out of its list, not of the other's.
	if err := a.req.Withdraw(a.ctx, *lea, decode(t, id.Ask, v.ID)); err != nil {
		t.Fatal(err)
	}
	if len(a.mine(lea).Items) != 0 || len(a.mine(tom).Items) != 1 {
		t.Fatal("withdrawn from the wrong list")
	}
	if err := a.req.Withdraw(a.ctx, *lea, decode(t, id.Ask, other.ID)); !errors.Is(err, requests.ErrNotFound) {
		t.Fatalf("someone else's: %v", err)
	}
	// Forgotten with time.
	a.now = a.now.Add(requests.Keep + time.Hour)
	a.req.LookForArrivals(a.ctx)
	if n := a.count(`SELECT count(*) FROM title_requests`); n != 0 {
		t.Fatalf("%d kept", n)
	}
}

func TestARequestRefused(t *testing.T) {
	a := newAskEnv(t)
	boss, lea, tom := a.boss(), a.person("Léa", identity.AgeNone), a.person("Tom", identity.AgeNone)
	v := a.mustAsk(lea, "movie-3", -1, "")
	r := a.all(boss)[0]
	if _, err := a.req.Decide(a.ctx, *boss, decode(t, id.Request, r.ID), requests.Accepted, "un mot"); !errors.Is(err, requests.ErrState) {
		t.Fatalf("a word on a yes: %v", err)
	}
	if _, err := a.req.Decide(a.ctx, *lea, decode(t, id.Request, r.ID), requests.Accepted, ""); !errors.Is(err, requests.ErrForbidden) {
		t.Fatalf("decided by an adult: %v", err)
	}
	a.news = nil
	a.decide(boss, r, requests.Refused, "Trop sombre")
	a.heard("Léa: Duel sombre refused")
	if m := a.mine(lea); m.Items[0].State != requests.Refused || m.Items[0].Reason != "Trop sombre" || m.Waiting != 0 {
		t.Fatalf("refused: %+v", m)
	}
	// Not again for this account, even once out of its list; at once for another.
	a.refuseAsk(lea, "movie-3", -1, requests.ErrRefused)
	if err := a.req.Withdraw(a.ctx, *lea, decode(t, id.Ask, v.ID)); err != nil {
		t.Fatal(err)
	}
	a.refuseAsk(lea, "movie-3", -1, requests.ErrRefused)
	if m := a.mustAsk(tom, "movie-3", -1, ""); m.State != requests.Pending || m.Reason != "" {
		t.Fatalf("Tom's own: %+v", m)
	}
	a.now = a.now.Add(requests.AgainAfter + time.Hour)
	a.mustAsk(lea, "movie-3", -1, "")
	if l := a.all(boss); len(l) != 1 || len(l[0].Askers) != 2 {
		t.Fatalf("a month later: %+v", l)
	}

	// The administrator changes their mind, unless the title is asked for anew meanwhile.
	x := a.mustAsk(lea, "movie-2", -1, "")
	_ = x
	first := a.all(boss)[0]
	a.decide(boss, first, requests.Refused, "")
	a.mustAsk(tom, "movie-2", -1, "")
	if _, err := a.req.Decide(a.ctx, *boss, decode(t, id.Request, first.ID), requests.Accepted, ""); !errors.Is(err, requests.ErrOpenAgain) {
		t.Fatalf("two open: %v", err)
	}
	// What was refused is not followed.
	a.news = nil
	a.identified("Alien", "2", 0)
	a.req.LookForArrivals(a.ctx)
	a.heard("Tom: Dune arrived")
}

func TestRequestLimits(t *testing.T) {
	a := newAskEnv(t)
	boss, lea := a.boss(), a.person("Léa", identity.AgeNone)
	first := a.mustAsk(lea, "movie-1", -1, "")
	a.mustAsk(lea, "movie-2", -1, "")
	a.mustAsk(lea, "movie-3", -1, "")
	if m := a.mine(lea); m.Waiting != 3 || m.WaitingMax == nil || *m.WaitingMax != 3 {
		t.Fatalf("counted: %+v", m)
	}
	a.refuseAsk(lea, "movie-4", -1, requests.ErrLimit)
	if err := a.req.Withdraw(a.ctx, *lea, decode(t, id.Ask, first.ID)); err != nil {
		t.Fatal(err)
	}
	if l := a.all(boss); len(l) != 2 {
		t.Fatalf("nobody asks for it any more: %+v", l)
	}
	a.mustAsk(lea, "movie-4", -1, "")
	a.decide(boss, a.all(boss)[0], requests.Accepted, "") // an answer gives the place back
	a.mustAsk(lea, "movie-1", -1, "")

	// A day's bound, withdrawn or not.
	var err error
	for i := 1000; i < 1100 && err == nil; i++ {
		var v requests.View
		if v, err = a.ask(lea, fmt.Sprintf("movie-%d", i), -1, ""); err == nil {
			t.Fatal("past the limit of three")
		}
		if errors.Is(err, requests.ErrLimit) {
			a.mod.Configure(a.ctx, true, map[string]any{"waiting_max": float64(100)})
			v, err = a.ask(lea, fmt.Sprintf("movie-%d", i), -1, "")
			for j := i + 1; err == nil; j++ {
				if j > i+40 {
					t.Fatal("no bound to a day")
				}
				v, err = a.ask(lea, fmt.Sprintf("movie-%d", j), -1, "")
			}
		}
		_ = v
	}
	if !errors.Is(err, requests.ErrTooMany) {
		t.Fatal(err)
	}
	// An administrator has none, and its own are accepted.
	for i := 2000; i < 2040; i++ {
		if v := a.mustAsk(boss, fmt.Sprintf("movie-%d", i), -1, ""); v.State != requests.Accepted {
			t.Fatalf("%+v", v)
		}
	}
	if m := a.mine(boss); m.WaitingMax != nil {
		t.Fatal("a limit for an administrator")
	}
	// Joining a request is an answer to it, for the others.
	a.news = nil
	a.mustAsk(boss, "movie-1", -1, "")
	a.heard("Léa: Dune accepted")
}

// Asked by all, given up by all, accepted in between: asked anew, it waits for an answer again.
func TestARequestGivenUp(t *testing.T) {
	a := newAskEnv(t)
	boss, lea, tom := a.boss(), a.person("Léa", identity.AgeNone), a.person("Tom", identity.AgeNone)
	v := a.mustAsk(lea, "movie-1", -1, "")
	r := a.all(boss)[0]
	a.decide(boss, r, requests.Accepted, "")
	if err := a.req.Withdraw(a.ctx, *lea, decode(t, id.Ask, v.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.req.Decide(a.ctx, *boss, decode(t, id.Request, r.ID), requests.Refused, ""); !errors.Is(err, requests.ErrNotFound) {
		t.Fatalf("answered to nobody: %v", err)
	}
	a.news = nil
	if v := a.mustAsk(tom, "movie-1", -1, ""); v.State != requests.Pending || v.DecidedAt != nil {
		t.Fatalf("Tom: %+v", v)
	}
	a.heard("admins: Dune new from Tom")
	a.decide(boss, a.all(boss)[0], requests.Accepted, "")
	// Joined once accepted: accepted from the start, with no date from before.
	if v := a.mustAsk(lea, "movie-1", -1, ""); v.State != requests.Accepted || v.DecidedAt == nil || v.DecidedAt.Before(v.AskedAt) {
		t.Fatalf("Léa: %+v", v)
	}
}

func TestRequestsUnderAnAgeLimit(t *testing.T) {
	a := newAskEnv(t)
	boss, kid := a.boss(), a.person("Zoé", identity.Age10)
	kid.Role = identity.RoleChild
	found, err := a.req.Search(a.ctx, *kid, "du")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, f := range found {
		ids = append(ids, f.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"movie-1", "movie-2"}) {
		t.Fatalf("shown to a child: %v", ids)
	}
	for _, title := range []string{"movie-3", "movie-4", "movie-999", "nope", "movie-../1"} {
		a.refuseAsk(kid, title, -1, requests.ErrNotFound)
		if _, err := a.req.Title(a.ctx, *kid, title); !errors.Is(err, requests.ErrNotFound) {
			t.Errorf("%s described: %v", title, err)
		}
		if _, err := a.req.Poster(a.ctx, *kid, title); !errors.Is(err, requests.ErrNotFound) {
			t.Errorf("%s shown: %v", title, err)
		}
	}
	a.mustAsk(kid, "movie-1", -1, "")
	if p, err := a.req.Poster(a.ctx, *kid, "movie-1"); err != nil || p != "/dune.jpg" {
		t.Fatalf("poster: %q %v", p, err)
	}
	// Here, above the limit: not arrived for the child; the administrator sees why.
	a.identified("Dune", "1", 12)
	a.news = nil
	a.req.LookForArrivals(a.ctx)
	a.heard()
	if l := a.all(boss); l[0].ItemID == nil || l[0].Askers[0].CanOpen || l[0].State != requests.Pending {
		t.Fatalf("administrator: %+v", l[0])
	}
	if m := a.mine(kid).Items; len(m) != 1 || m[0].ItemID != nil {
		t.Fatalf("child: %+v", m)
	}
	kid.Policy.AgeLimit = identity.AgeAll
	if len(a.mine(kid).Items) != 0 {
		t.Fatal("still listed under a lowered limit")
	}
	kid.Policy.AgeLimit = identity.Age12
	a.req.LookForArrivals(a.ctx)
	a.heard("Zoé: Dune arrived")
}

// A season on its own, a series that shares its number with a film.
func TestRequestsForASeason(t *testing.T) {
	a := newAskEnv(t)
	boss, lea := a.boss(), a.person("Léa", identity.AgeNone)
	a.identified("Serie", "77", 0) // it holds season 2
	if v := a.mustAsk(lea, "movie-77", -1, ""); v.ItemID != nil {
		t.Fatal("a film taken for the series of the same number")
	}
	a.refuseAsk(lea, "movie-77", 1, requests.ErrSeason)
	a.refuseAsk(lea, "series-77", 9, requests.ErrSeason)
	a.refuseAsk(lea, "series-77", 2, requests.ErrHere)
	a.refuseAsk(lea, "series-77", -1, requests.ErrHere)
	v := a.mustAsk(lea, "series-77", 3, "")
	if v.Season == nil || *v.Season != 3 {
		t.Fatalf("season: %+v", v)
	}
	d, err := a.req.Title(a.ctx, *lea, "series-77")
	if err != nil || len(d.Seasons) != 3 || d.Seasons[0].Here || !d.Seasons[1].Here || d.ItemID == nil || len(d.Asked) != 1 || *d.Asked[0].Season != 3 {
		t.Fatalf("detail: %+v %v", d, err)
	}
	a.decide(boss, a.all(boss)[0], requests.Accepted, "")
	a.news = nil
	a.req.LookForArrivals(a.ctx)
	a.heard()
	a.write("Séries", "Serie/Saison 3/Serie S03E01.mkv", "e31")
	a.sync("Séries")
	a.req.LookForArrivals(a.ctx)
	a.heard("Léa: Serie arrived")
}

// A private space neither answers a request nor shows in one, its owner's included; a file still coming does not either.
func TestRequestsSayNothingOfAPrivateSpace(t *testing.T) {
	a := newAskEnv(t)
	boss, lea := a.boss(), a.person("Léa", identity.AgeNone)
	films := a.srcs["Films"].LibraryID
	a.identified("Dune", "1", 0)
	a.svc.SetPrivate(func(_ context.Context, p identity.Principal) (id.ID, bool) {
		return films, p.AccountID == lea.AccountID
	})
	if v := a.mustAsk(lea, "movie-1", -1, ""); v.ItemID != nil {
		t.Fatal("found in her own space")
	}
	a.news = nil
	a.req.LookForArrivals(a.ctx)
	a.heard()
	if a.all(boss)[0].Askers[0].CanOpen {
		t.Fatal("the administrator learns of it")
	}
	a.svc.SetPrivate(nil)
	a.sql(`UPDATE media_files SET presence = 'settling'`)
	a.req.LookForArrivals(a.ctx)
	a.heard()
	a.sql(`UPDATE media_files SET presence = 'present'`)
	a.req.LookForArrivals(a.ctx)
	a.heard("Léa: Dune arrived")
}

func TestRequestsOff(t *testing.T) {
	a := newAskEnv(t)
	boss, lea := a.boss(), a.person("Léa", identity.AgeNone)
	v := a.mustAsk(lea, "movie-1", -1, "")
	r := a.all(boss)[0]
	a.mod.Configure(a.ctx, false, nil)
	p := *lea
	_, e1 := a.req.Mine(a.ctx, p)
	_, e2 := a.req.Search(a.ctx, p, "dune")
	_, e3 := a.ask(lea, "movie-2", -1, "")
	_, e4 := a.req.Title(a.ctx, p, "movie-1")
	_, e5 := a.req.Poster(a.ctx, p, "movie-1")
	e6 := a.req.Withdraw(a.ctx, p, decode(t, id.Ask, v.ID))
	_, e7 := a.req.All(a.ctx, *boss)
	_, e8 := a.req.Decide(a.ctx, *boss, decode(t, id.Request, r.ID), requests.Accepted, "")
	for i, err := range []error{e1, e2, e3, e4, e5, e6, e7, e8} {
		if !errors.Is(err, requests.ErrOff) {
			t.Errorf("%d: %v", i+1, err)
		}
	}
	a.news = nil
	a.identified("Dune", "1", 0)
	a.req.LookForArrivals(a.ctx)
	a.heard()
	// On again: what arrived meanwhile is looked for.
	looked := a.looked
	a.mod.Configure(a.ctx, true, nil)
	if a.looked == looked {
		t.Fatal("not looked for")
	}
	a.req.LookForArrivals(a.ctx)
	a.heard("Léa: Dune arrived")
	// Another server's link has nothing to ask here.
	p.Peer = "lnk_x"
	if _, err := a.req.Mine(a.ctx, p); !errors.Is(err, requests.ErrForbidden) {
		t.Fatalf("a linked server: %v", err)
	}
	if err := a.mod.Purge(a.ctx); err != nil || a.count(`SELECT count(*) FROM title_request_askers`) != 0 {
		t.Fatalf("purge: %v", err)
	}
}

// The source is asked once for what it said already, and each account has its bound.
func TestRequestSearchesAreBounded(t *testing.T) {
	a := newAskEnv(t)
	kid := a.person("Zoé", identity.Age12)
	for range 3 {
		if _, err := a.req.Search(a.ctx, *kid, "dune"); err != nil {
			t.Fatal(err)
		}
	}
	if a.src.details != 3 {
		t.Fatalf("details read %d times", a.src.details)
	}
	var err error
	for i := 0; i < 40 && err == nil; i++ {
		_, err = a.req.Search(a.ctx, *kid, "dune")
	}
	if !errors.Is(err, requests.ErrTooFast) {
		t.Fatal(err)
	}
	a.now = a.now.Add(time.Minute)
	if _, err := a.req.Search(a.ctx, *kid, strings.Repeat("x", 201)); !errors.Is(err, requests.ErrQuery) {
		t.Fatal(err)
	}
	if _, err := a.req.Search(a.ctx, *kid, "  "); !errors.Is(err, requests.ErrQuery) {
		t.Fatal(err)
	}
}

// Held, as « Prévenez-moi » will use it: the film's own rights only.
func TestHeldTellsOneKindFromAnother(t *testing.T) {
	a := newAskEnv(t)
	lea := a.person("Léa", identity.AgeNone)
	a.identified("Serie", "77", 0)
	film, series := catalog.WorkRef{Kind: catalog.Movie, TMDB: "77", Season: catalog.WholeWork}, catalog.WorkRef{Kind: catalog.Series, TMDB: "77", Season: catalog.WholeWork}
	got, err := a.svc.Held(a.ctx, *lea, []catalog.WorkRef{film, series})
	if err != nil || len(got) != 1 || got[series] != a.items["Serie"] {
		t.Fatalf("held: %v %v", got, err)
	}
}
