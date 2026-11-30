package tmdb

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/outbound"
)

const key = "0123456789abcdef0123456789abcdef"

// fake answers like TMDB for a few documented shapes.
func fake(t *testing.T) (*httptest.Server, *Client) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := r.URL.Query().Get("api_key") == key || r.Header.Get("Authorization") == "Bearer v4token"
		if !ok && !strings.HasPrefix(r.URL.Path, "/img/") {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"status_code":7,"status_message":"Invalid API key"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/3/movie/438631/images":
			if r.URL.Query().Get("include_image_language") != "fr,en,null" {
				t.Errorf("images query: %s", r.URL.RawQuery)
			}
			w.Write([]byte(`{"posters":[{"file_path":"/a.jpg","iso_639_1":"fr","width":2000,"height":3000},{"file_path":"/../secret.jpg"},{"file_path":"/x.svg"}],
				"backdrops":[{"file_path":"/b.jpg","iso_639_1":null}],"logos":[{"file_path":"/c.png","iso_639_1":"en"}]}`))
		case "/3/configuration":
			w.Write([]byte(`{"images":{}}`))
		case "/3/search/movie":
			if r.URL.Query().Get("query") != "Dune" || r.URL.Query().Get("language") != "fr-FR" {
				t.Errorf("search query: %s", r.URL.RawQuery)
			}
			w.Write([]byte(`{"results":[{"id":438631,"title":"Dune","original_title":"Dune","release_date":"2021-09-15","popularity":120.5,"overview":"Paul.","poster_path":"/dune.jpg"},
				{"id":841,"title":"Dune","original_title":"Dune","release_date":"1984-12-14","popularity":30,"poster_path":"/../x.svg"}]}`))
		case "/3/movie/438631":
			w.Write([]byte(`{"id":438631,"title":"Dune","original_title":"Dune","release_date":"2021-09-15","overview":"L'histoire de Paul Atreides…",
				"poster_path":"/default.jpg","backdrop_path":"/back.jpg","genres":[{"name":"Science-Fiction"},{"name":"Aventure"}],
				"release_dates":{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"PG-13"}]},
				                            {"iso_3166_1":"FR","release_dates":[{"certification":""},{"certification":"12"}]}]},
				"external_ids":{"imdb_id":"tt1160419"},
				"images":{"posters":[{"file_path":"/en.jpg","iso_639_1":"en","width":2000,"height":3000},{"file_path":"/fr.jpg","iso_639_1":"fr","width":1000,"height":1500}],
				          "backdrops":[{"file_path":"/textless.jpg","iso_639_1":null,"width":3840,"height":2160}],
				          "logos":[{"file_path":"/logo-fr.svg","iso_639_1":"fr"},{"file_path":"/logo-en.png","iso_639_1":"en"}]}}`))
		case "/3/tv/63639":
			w.Write([]byte(`{"id":63639,"name":"The Expanse","original_name":"The Expanse","first_air_date":"2015-12-14",
				"content_ratings":{"results":[{"iso_3166_1":"FR","rating":"12"}]},"external_ids":{"imdb_id":"tt3230854","tvdb_id":280619},"images":{}}`))
		case "/3/tv/63639/season/1":
			w.Write([]byte(`{"name":"Saison 1","overview":"","poster_path":"/s1.jpg","episodes":[{"episode_number":1,"name":"Dulcinée","overview":"…","still_path":"/e1.jpg"}]}`))
		case "/3/find/tt1160419":
			w.Write([]byte(`{"movie_results":[{"id":438631}],"tv_results":[]}`))
		case "/img/w780/fr.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write([]byte("\xff\xd8jpeg"))
		case "/img/w780/page.jpg":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<script>"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	hc := outbound.New(outbound.Options{Hosts: []string{u.Host}, AllowHTTP: true, AllowPrivate: true})
	return srv, New(Options{Key: key, APIBase: srv.URL + "/3", ImageBase: srv.URL + "/img", HTTP: hc})
}

func TestSearchDetailsSeasonFind(t *testing.T) {
	_, c := fake(t)
	ctx := context.Background()
	if err := c.Check(ctx); err != nil {
		t.Fatal(err)
	}
	cands, err := c.Search(ctx, metadata.Movie, "Dune", 2021)
	if err != nil || len(cands) != 2 || cands[0].ID != "438631" || cands[0].Year != 2021 {
		t.Fatalf("search: %+v, %v", cands, err)
	}
	d, err := c.Details(ctx, metadata.Movie, "438631")
	if err != nil {
		t.Fatal(err)
	}
	if d.Title != "Dune" || d.Year != 2021 || d.AgeMin == nil || *d.AgeMin != 12 || d.IDs["imdb"] != "tt1160419" ||
		!slices.Equal(d.Genres, []string{"Science-Fiction", "Aventure"}) {
		t.Fatalf("details: %+v", d)
	}
	// French poster preferred, textless backdrop; no logo in French.
	if len(d.Images) != 2 || d.Images[0].Path != "/fr.jpg" || d.Images[1].Path != "/textless.jpg" {
		t.Fatalf("images: %+v", d.Images)
	}
	s, err := c.Details(ctx, metadata.Series, "63639")
	if err != nil || s.Title != "The Expanse" || *s.AgeMin != 12 || s.IDs["tvdb"] != "280619" {
		t.Fatalf("series: %+v, %v", s, err)
	}
	season, err := c.Season(ctx, "63639", 1)
	if err != nil || len(season.Episodes) != 1 || season.Episodes[0].Title != "Dulcinée" || season.Episodes[0].Still.Path != "/e1.jpg" {
		t.Fatalf("season: %+v, %v", season, err)
	}
	if got, err := c.FindByExternal(ctx, metadata.Movie, "imdb", "tt1160419"); got != "438631" || err != nil {
		t.Fatalf("find: %q, %v", got, err)
	}
	if _, err := c.Details(ctx, metadata.Movie, "../../evil"); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("path injection: %v", err)
	}
}

func TestBadKeyAndBearer(t *testing.T) {
	srv, c := fake(t)
	ctx := context.Background()
	bad := New(Options{Key: "wrong", APIBase: c.o.APIBase, HTTP: c.http})
	if err := bad.Check(ctx); !errors.Is(err, metadata.ErrUnauthorized) {
		t.Fatalf("bad key: %v", err)
	}
	v4 := New(Options{Key: "v4token", APIBase: srv.URL + "/3", HTTP: c.http})
	if err := v4.Check(ctx); err != nil {
		t.Fatalf("v4 token: %v", err)
	}
}

func TestImages(t *testing.T) {
	_, c := fake(t)
	ctx := context.Background()
	b, ct, err := c.Image(ctx, "/fr.jpg", "w780")
	if err != nil || ct != "image/jpeg" || len(b) == 0 {
		t.Fatalf("image: %v %q", err, ct)
	}
	for _, p := range []struct{ path, size string }{{"/logo.svg", "w780"}, {"/../x.jpg", "w780"}, {"/fr.jpg", "w780/../../3"}} {
		if _, _, err := c.Image(ctx, p.path, p.size); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("%v accepted: %v", p, err)
		}
	}
	if _, _, err := c.Image(ctx, "/page.jpg", "w780"); err == nil {
		t.Error("non-image content accepted")
	}
}

func TestImageChoices(t *testing.T) {
	_, c := fake(t)
	got, err := c.Images(context.Background(), metadata.Movie, "438631")
	if err != nil {
		t.Fatal(err)
	}
	want := []metadata.Image{{Kind: "poster", Path: "/a.jpg", Language: "fr", Width: 2000, Height: 3000}, {Kind: "backdrop", Path: "/b.jpg"}, {Kind: "logo", Path: "/c.png", Language: "en"}}
	if !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
	if _, err := c.Images(context.Background(), metadata.Movie, "../../x"); !errors.Is(err, metadata.ErrNotFound) {
		t.Fatalf("odd id: %v", err)
	}
	found, err := c.Search(context.Background(), metadata.Movie, "Dune", 0)
	if err != nil || found[0].Overview != "Paul." || found[0].PosterPath != "/dune.jpg" || found[1].PosterPath != "" {
		t.Fatalf("%+v, %v", found, err)
	}
}
