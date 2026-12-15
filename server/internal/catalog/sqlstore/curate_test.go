package sqlstore_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

func curateEnv(t *testing.T) (*env, *fakeTMDB, *catalog.Matcher) {
	t.Helper()
	e := newEnv(t)
	f := &fakeTMDB{calls: map[string]int{}, imageBytes: []byte("\xff\xd8jpeg")}
	m := catalog.NewMatcher(e.store, nil)
	providers := func(string) metadata.Provider { return f }
	e.svc.SetReview(e.store, func(ctx context.Context, item id.ID, kind catalog.Kind, _, ext string) (id.ID, error) {
		return m.Apply(ctx, f, item, kind, ext)
	})
	e.svc.SetCuration(e.store, providers)
	e.write("Films", "Dune.2021.1080p.mkv", "dune")
	e.write("Films", "Solaris.mkv", "solaris")
	e.sync("Films")
	if _, err := m.MatchLibrary(e.ctx, f, e.srcs["Films"].LibraryID, nil); err != nil {
		t.Fatal(err)
	}
	return e, f, m
}

func TestSearchAtTheProvider(t *testing.T) {
	e, f, _ := curateEnv(t)
	got, err := e.svc.SearchProvider(e.ctx, e.admin, catalog.Movie, "Dune", 2021)
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v, %v", got, err)
	}
	if got[0].ExternalID != "438631" || got[0].Year == nil || *got[0].Year != 2021 || got[0].Score <= got[1].Score ||
		!strings.Contains(got[0].PosterURL, "/api/v1/admin/metadata/image?provider=tmdb&path=%2Fdune.jpg") || got[0].Overview == "" {
		t.Fatalf("first: %+v", got[0])
	}
	if _, err := e.svc.SearchProvider(e.ctx, e.account(identity.AgeNone), catalog.Movie, "Dune", 0); err == nil {
		t.Fatal("search open to a non-admin")
	}
	for _, c := range []struct {
		kind catalog.Kind
		q    string
	}{{catalog.Movie, " "}, {catalog.Movie, strings.Repeat("x", 201)}, {catalog.Season, "Dune"}} {
		if _, err := e.svc.SearchProvider(e.ctx, e.admin, c.kind, c.q, 0); err == nil {
			t.Errorf("accepted %q %s", c.q, c.kind)
		}
	}
	// A provider down says so, without its details.
	f.down = true
	_, err = e.svc.SearchProvider(e.ctx, e.admin, catalog.Movie, "Dune", 0)
	var ce interface{ ErrorCode() string }
	if !errors.As(err, &ce) || ce.ErrorCode() != "provider_unavailable" {
		t.Fatalf("down: %v", err)
	}
	f.down = false
	e.svc.SetCuration(e.store, func(string) metadata.Provider { return nil })
	if _, err := e.svc.SearchProvider(e.ctx, e.admin, catalog.Movie, "Dune", 0); !errors.As(err, &ce) || ce.ErrorCode() != "module_disabled" {
		t.Fatalf("disabled: %v", err)
	}
}

func TestReviewCandidatesCarryAPoster(t *testing.T) {
	e, _, _ := curateEnv(t)
	review, err := e.svc.Review(e.ctx, e.admin)
	if err != nil || len(review) != 1 || len(review[0].Candidates) != 2 {
		t.Fatalf("%+v, %v", review, err)
	}
	i := slices.IndexFunc(review[0].Candidates, func(c catalog.Candidate) bool { return c.ExternalID == "593" })
	if i < 0 {
		t.Fatalf("%+v", review[0].Candidates)
	}
	c := review[0].Candidates[i]
	if !strings.Contains(c.PosterURL, "path=%2Fsolaris") || c.Overview == "" {
		t.Fatalf("candidate: %+v", c)
	}
}

func TestChoosingImages(t *testing.T) {
	e, f, m := curateEnv(t)
	items := e.byTitle()
	dune := items["Dune"]
	list, err := e.svc.ItemImages(e.ctx, e.admin, dune)
	if err != nil || len(list) != 3 {
		t.Fatalf("%+v, %v", list, err)
	}
	selected := func(k string) []string {
		var out []string
		l, err := e.svc.ItemImages(e.ctx, e.admin, dune)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range l {
			if c.Kind == k && c.Selected {
				out = append(out, c.Path)
				if !c.Locked && c.Path == "/dune-alt.jpg" {
					t.Error("a chosen image is not locked")
				}
			}
		}
		return out
	}
	if got := selected("poster"); !slices.Equal(got, []string{"/dune.jpg"}) {
		t.Fatalf("automatic: %v", got)
	}
	before, _ := e.svc.Get(e.ctx, e.admin, dune)
	d, err := e.svc.ChooseArtwork(e.ctx, e.admin, dune, "poster", "/dune-alt.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if got := selected("poster"); !slices.Equal(got, []string{"/dune-alt.jpg"}) {
		t.Fatalf("chosen: %v", got)
	}
	// A new image gets a new URL: clients keep images for good.
	urlOf := func(views []catalog.ArtworkView) string {
		for _, v := range views {
			if v.Kind == "poster" {
				return v.URL
			}
		}
		return ""
	}
	if urlOf(d.Artwork) == urlOf(before.Artwork) || urlOf(d.Artwork) == "" {
		t.Fatalf("same url: %s", urlOf(d.Artwork))
	}
	// Matching again leaves it.
	if _, err := m.Apply(e.ctx, f, dune, catalog.Movie, "438631"); err != nil {
		t.Fatal(err)
	}
	if got := selected("poster"); !slices.Equal(got, []string{"/dune-alt.jpg"}) {
		t.Fatalf("after matching: %v", got)
	}
	// Back to automatic.
	if _, err := e.svc.ResetArtwork(e.ctx, e.admin, dune, "poster"); err != nil {
		t.Fatal(err)
	}
	if got := selected("poster"); !slices.Equal(got, []string{"/dune.jpg"}) {
		t.Fatalf("reset: %v", got)
	}
	// Refusals: an image of nothing, a work not identified, an account.
	if _, err := e.svc.ChooseArtwork(e.ctx, e.admin, dune, "poster", "/ailleurs.jpg"); err == nil {
		t.Fatal("unknown image accepted")
	}
	if _, err := e.svc.ChooseArtwork(e.ctx, e.admin, dune, "still", "/dune.jpg"); err == nil {
		t.Fatal("kind accepted")
	}
	if _, err := e.svc.ItemImages(e.ctx, e.admin, items["Solaris"]); err == nil {
		t.Fatal("images of a work not identified")
	}
	kid := e.account(identity.AgeNone)
	if _, err := e.svc.ChooseArtwork(e.ctx, kid, dune, "poster", "/dune-alt.jpg"); err == nil {
		t.Fatal("open to a non-admin")
	}
	if _, err := e.svc.ItemImages(e.ctx, kid, dune); err == nil {
		t.Fatal("open to a non-admin")
	}
}

func TestDismissAndAdminDetail(t *testing.T) {
	e, _, _ := curateEnv(t)
	items := e.byTitle()
	solaris, dune := items["Solaris"], items["Dune"]
	d, err := e.svc.Get(e.ctx, e.admin, solaris)
	if err != nil || d.Admin == nil || d.Admin.MatchState != catalog.PendingReview || len(d.Admin.ExternalIDs) != 0 {
		t.Fatalf("%+v, %v", d.Admin, err)
	}
	u, err := e.svc.Get(e.ctx, e.account(identity.AgeNone), dune)
	if err != nil || u.Admin != nil {
		t.Fatalf("admin part for an account: %+v, %v", u.Admin, err)
	}
	dd, _ := e.svc.Get(e.ctx, e.admin, dune)
	if dd.Admin.ExternalIDs["tmdb"] != "438631" || dd.Admin.MatchState != catalog.Auto {
		t.Fatalf("dune: %+v", dd.Admin)
	}
	title := "Dune, version longue"
	if _, err := e.svc.Correct(e.ctx, e.admin, dune, catalog.Correction{"title": json.RawMessage(strconv.Quote(title))}); err != nil {
		t.Fatal(err)
	}
	dd, _ = e.svc.Get(e.ctx, e.admin, dune)
	if !slices.Contains(dd.Admin.ManualFields, "title") {
		t.Fatalf("manual: %+v", dd.Admin)
	}
	if _, err := e.svc.Correct(e.ctx, e.admin, dune, catalog.Correction{"age_rating": json.RawMessage(`"12"`)}); err != nil {
		t.Fatal(err)
	}
	dd, _ = e.svc.Get(e.ctx, e.admin, dune)
	if !slices.Equal(dd.Admin.ManualFields, []string{"age_rating", "title"}) {
		t.Fatalf("named as in the API: %v", dd.Admin.ManualFields)
	}
	// Left as it is: out of the queue, not refused twice silently.
	if _, err := e.svc.Dismiss(e.ctx, e.account(identity.AgeNone), solaris); err == nil {
		t.Fatal("open to a non-admin")
	}
	got, err := e.svc.Dismiss(e.ctx, e.admin, solaris)
	if err != nil || got.Admin.MatchState != catalog.Manual {
		t.Fatalf("%+v, %v", got.Admin, err)
	}
	if r, _ := e.svc.Review(e.ctx, e.admin); len(r) != 0 {
		t.Fatalf("still in the queue: %+v", r)
	}
	if _, err := e.svc.Dismiss(e.ctx, e.admin, solaris); err == nil {
		t.Fatal("dismissed twice")
	}
	// Choosing later still identifies it.
	got, err = e.svc.Choose(e.ctx, e.admin, solaris, "tmdb", "2103")
	if err != nil || got.Admin.ExternalIDs["tmdb"] != "2103" {
		t.Fatalf("%+v, %v", got.Admin, err)
	}
}

func TestArtworkSizes(t *testing.T) {
	e, f, _ := curateEnv(t)
	dune := e.byTitle()["Dune"]
	d, _ := e.svc.Get(e.ctx, e.admin, dune)
	var poster id.ID
	for _, a := range d.Artwork {
		if a.Kind == "poster" {
			poster = decode(t, id.Artwork, strings.TrimPrefix(a.URL, "/api/v1/artwork/"))
		}
	}
	dir := t.TempDir()
	cache := &catalog.ArtworkCache{Dir: dir, Provider: func(string) metadata.Provider { return f }}
	for _, c := range []struct {
		w    int
		size string
	}{{0, "w780"}, {360, "w500"}, {720, "w780"}, {1440, "original"}, {2880, "original"}} {
		f.lastSize = ""
		img, err := e.svc.ArtworkAt(e.ctx, e.admin, cache, poster, c.w)
		if err != nil {
			t.Fatalf("w=%d: %v", c.w, err)
		}
		if _, err := os.Stat(img.Path); err != nil {
			t.Fatal(err)
		}
		if f.lastSize != "" && f.lastSize != c.size {
			t.Errorf("w=%d: asked %s, want %s", c.w, f.lastSize, c.size)
		}
	}
	n := f.calls["image"]
	if _, err := e.svc.ArtworkAt(e.ctx, e.admin, cache, poster, 360); err != nil || f.calls["image"] != n {
		t.Fatalf("not cached: %v, %d", err, f.calls["image"]-n)
	}
	// Rights hold at every size.
	e.sql("UPDATE media_items SET age_min = 18 WHERE id = ?", dune.Bytes())
	if _, err := e.svc.ArtworkAt(e.ctx, e.account(identity.Age12), cache, poster, 360); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("rights: %v", err)
	}
	// An original refused falls back on the usual size.
	f.failSize = "original"
	other := filepath.Join(t.TempDir(), "autre")
	big := &catalog.ArtworkCache{Dir: other, Provider: cache.Provider}
	if _, err := e.svc.ArtworkAt(e.ctx, e.admin, big, poster, 2880); err != nil || f.lastSize != "w780" {
		t.Fatalf("fallback: %v, %s", err, f.lastSize)
	}
	for _, c := range []struct {
		v  string
		ok bool
	}{{"", true}, {"360", true}, {"2880", true}, {"361", false}, {"-1", false}, {"x", false}, {"99999", false}} {
		if _, ok := catalog.ParseWidth(c.v); ok != c.ok {
			t.Errorf("width %q: %v", c.v, ok)
		}
	}
}

func TestArtworkCacheStaysWithinItsBudget(t *testing.T) {
	e, f, _ := curateEnv(t)
	f.imageBytes = make([]byte, 1000)
	f.imageBytes[0], f.imageBytes[1] = 0xff, 0xd8
	dir := t.TempDir()
	cache := &catalog.ArtworkCache{Dir: dir, MaxBytes: 2500, Provider: func(string) metadata.Provider { return f }}
	d, _ := e.svc.Get(e.ctx, e.admin, e.byTitle()["Dune"])
	var ids []id.ID
	for _, a := range d.Artwork {
		ids = append(ids, decode(t, id.Artwork, strings.TrimPrefix(a.URL, "/api/v1/artwork/")))
	}
	for _, a := range ids {
		for _, w := range []int{0, 360, 720, 1440, 2880} {
			if _, err := e.svc.ArtworkAt(e.ctx, e.admin, cache, a, w); err != nil {
				t.Fatal(err)
			}
		}
	}
	var total int64
	entries, _ := os.ReadDir(dir)
	for _, x := range entries {
		st, err := os.Stat(filepath.Join(dir, x.Name()))
		if err == nil {
			total += st.Size()
		}
	}
	if total > 2500 {
		t.Fatalf("%d bytes kept", total)
	}
}
