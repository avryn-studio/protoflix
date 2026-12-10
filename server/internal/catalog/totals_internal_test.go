package catalog

import (
	"context"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

type countingStore struct {
	ReadStore
	n, calls int
}

func (c *countingStore) CountTop(context.Context, Query) (int, error) {
	c.calls++
	return c.n, nil
}

// The total of a grid is counted once, then kept until a change is heard; another view,
// a text search or a change made while counting never reuse a count.
func TestTotalsKeptUntilTheCatalogueChanges(t *testing.T) {
	ctx := context.Background()
	st := &countingStore{n: 50000}
	s := &Service{store: st}
	lib := id.New()
	q := Query{Libraries: []id.ID{lib}, Kind: Movie, AgeLimit: 99}

	for range 3 {
		if n, _ := s.total(ctx, q); n != 50000 {
			t.Fatalf("total %d", n)
		}
	}
	if st.calls != 1 {
		t.Fatalf("%d counts for the same view, want 1", st.calls)
	}

	// Another view: its own count.
	q12 := q
	q12.AgeLimit = 12
	s.total(ctx, q12)
	if st.calls != 2 {
		t.Fatalf("an age limit shared a count: %d", st.calls)
	}

	// A change: the next page counts again, and sees it.
	st.n = 50001
	s.ForgetTotals()
	if n, _ := s.total(ctx, q); n != 50001 || st.calls != 3 {
		t.Fatalf("after a change: total %d, %d counts", n, st.calls)
	}

	// A search is never kept.
	qs := q
	qs.Text = "alien"
	s.total(ctx, qs)
	s.total(ctx, qs)
	if st.calls != 5 {
		t.Fatalf("a search reused its count: %d", st.calls)
	}
}

// A change heard while a count runs: that count is not kept, it may predate the change.
func TestTotalCountedAcrossAChangeIsNotKept(t *testing.T) {
	ctx := context.Background()
	s := &Service{}
	st := &forgettingStore{s: s}
	s.store = st
	q := Query{Libraries: []id.ID{id.New()}, AgeLimit: 99}
	s.total(ctx, q)
	s.total(ctx, q)
	if st.calls != 2 {
		t.Fatalf("a count made across a change was kept: %d counts", st.calls)
	}
}

type forgettingStore struct {
	ReadStore
	s     *Service
	calls int
}

func (f *forgettingStore) CountTop(context.Context, Query) (int, error) {
	f.calls++
	f.s.ForgetTotals() // a scan finished meanwhile
	return 1, nil
}

type musicCounting struct {
	MusicStore
	counted, quiet int
}

func (m *musicCounting) MusicAlbums(_ context.Context, q MusicQuery) ([]AlbumRow, int, error) {
	if q.NoTotal {
		m.quiet++
		return nil, 0, nil
	}
	m.counted++
	return nil, 4000, nil
}

func (m *musicCounting) MusicArtists(_ context.Context, q MusicQuery) ([]ArtistRow, int, error) {
	if q.NoTotal {
		m.quiet++
		return nil, 0, nil
	}
	m.counted++
	return nil, 1500, nil
}

func (m *musicCounting) MusicArtistVisible(context.Context, MusicQuery, id.ID) (ArtistRow, error) {
	return ArtistRow{}, nil
}

func (m *musicCounting) SearchTracks(context.Context, MusicQuery) ([]TrackHit, error) {
	return nil, nil
}

// Music lists keep their total like the grid; a search or an artist's page, which never
// show one, do not count at all.
func TestMusicTotalsKept(t *testing.T) {
	ctx := context.Background()
	lib := id.New()
	st := &musicCounting{}
	s := &Service{visible: func(context.Context, identity.Principal) ([]id.ID, error) { return []id.ID{lib}, nil }}
	s.EnableMusic(MusicOptions{Store: st})
	p := identity.Principal{Role: identity.RoleAdmin}

	for _, cursor := range []string{"", "60", "120"} {
		pg, err := s.Albums(ctx, p, MusicQuery{}, cursor)
		if err != nil || pg.Total != 4000 {
			t.Fatalf("albums at %q: total %d, %v", cursor, pg.Total, err)
		}
		ap, err := s.Artists(ctx, p, MusicQuery{}, cursor)
		if err != nil || ap.Total != 1500 {
			t.Fatalf("artists at %q: total %d, %v", cursor, ap.Total, err)
		}
	}
	if st.counted != 2 || st.quiet != 4 {
		t.Fatalf("3 pages of each: %d counts, %d pages without, want 2 and 4", st.counted, st.quiet)
	}
	s.ForgetTotals()
	if _, err := s.Albums(ctx, p, MusicQuery{}, ""); err != nil || st.counted != 3 {
		t.Fatalf("after a change: %d counts, %v", st.counted, err)
	}
	counted := st.counted
	if _, err := s.SearchMusic(ctx, p, "love", 20); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ArtistOf(ctx, p, id.New()); err != nil {
		t.Fatal(err)
	}
	if st.counted != counted {
		t.Fatalf("a search or an artist's page counted: %d", st.counted-counted)
	}
}
