package tmdb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/engine"
	"protoflix/server/internal/blueprint/examples"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/metadata/remote"
	"protoflix/server/internal/platform/outbound"
)

// The same source, redone as a graph (examples.TMDB): against the same TMDB,
// seen through the server's own port (metadata/remote) on both sides, it finds
// the same candidates, gives the same details, seasons, ids, images and
// trailers, and fails the same way.

func person(id int, name, extra string) string {
	return fmt.Sprintf(`{"id":%d,"name":%q,"profile_path":"/p%d.jpg"%s}`, id, name, id, extra)
}

func fakeTMDB(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if strings.HasPrefix(r.URL.Path, "/t/p/") {
		switch {
		case strings.HasSuffix(r.URL.Path, "/poster.jpg"):
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01fake jpeg body"))
		case strings.HasSuffix(r.URL.Path, "/page.png"):
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<html></html>"))
		default:
			http.NotFound(w, r)
		}
		return
	}
	if q.Get("api_key") != "0123456789abcdef0123456789abcdef" && r.Header.Get("Authorization") != "Bearer v4token" {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"status_code":7,"status_message":"Invalid API key"}`)
		return
	}
	say := func(s string) { w.Header().Set("Content-Type", "application/json"); io.WriteString(w, s) }
	switch r.URL.Path {
	case "/3/configuration":
		say(`{"images":{}}`)
	case "/3/search/movie":
		switch {
		case q.Get("query") == "Boom":
			w.WriteHeader(http.StatusInternalServerError)
		case q.Get("language") == "en-US":
			say(`{"results":[{"id":1,"title":"The Lives of Others","original_title":"Das Leben der Anderen","release_date":"2006-03-23","popularity":12.5,"overview":"In 1984...","poster_path":"/en1.jpg"},
				{"id":2,"title":"Other Lives","original_title":"Other Lives","release_date":"","popularity":1}]}`)
		case q.Get("query") == "La Vie des autres":
			say(`{"results":[{"id":1,"title":"La Vie des autres","original_title":"Das Leben der Anderen","release_date":"2006-03-23","popularity":12.5,"overview":"En 1984...","poster_path":"/fr1.jpg"}]}`)
		default:
			say(`{"results":[{"id":3,"title":"Leben","original_title":"Das Leben","release_date":"","popularity":0.5,"overview":"","poster_path":"/../x.svg"},
				{"id":1,"title":"La Vie des autres","original_title":"Das Leben der Anderen","release_date":"2006-03-23","popularity":12.5,"overview":"En 1984...","poster_path":"/fr1.jpg"}]}`)
		}
	case "/3/search/tv":
		if q.Get("first_air_date_year") != "2015" {
			say(`{"results":[]}`)
			return
		}
		say(`{"results":[{"id":63639,"name":"The Expanse","original_name":"The Expanse","first_air_date":"2015-12-14","popularity":80,"overview":"Space."}]}`)
	case "/3/movie/438631":
		crew := []string{}
		for i := 1; i <= 7; i++ {
			crew = append(crew, person(100+i, fmt.Sprintf("Director %d", i), `,"job":"Director"`))
		}
		crew = append(crew, person(200, "Writer A", `,"job":"Screenplay"`), person(201, "Writer B", `,"job":"Writer"`), person(202, "Novel", `,"job":"Novel"`))
		cast := []string{}
		for i := 1; i <= 22; i++ {
			role := fmt.Sprintf("Role %d", i)
			if i == 2 {
				role = "Shai-Hulud (voice) (uncredited)"
			}
			cast = append(cast, person(300+i, fmt.Sprintf("Actor %d", i), fmt.Sprintf(`,"character":%q`, role)))
		}
		say(`{"id":438631,"title":"Dune","original_title":"Dune","release_date":"2021-09-15","overview":"Paul.",
			"poster_path":"/default.jpg","backdrop_path":"/back.jpg","genres":[{"name":"Science-Fiction"},{"name":"Action & Adventure"},{"name":"Kids"}],
			"release_dates":{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"PG-13"}]},
				{"iso_3166_1":"FR","release_dates":[{"certification":""},{"certification":"12"},{"certification":"16"}]},
				{"iso_3166_1":"DE","release_dates":[{"certification":"12"}]}]},
			"external_ids":{"imdb_id":"tt1160419","tvdb_id":null},
			"belongs_to_collection":{"id":726871,"name":"Dune - Saga","poster_path":"/saga.jpg","backdrop_path":"/../bad.jpg"},
			"credits":{"cast":[` + strings.Join(cast, ",") + `],"crew":[` + strings.Join(crew, ",") + `]},
			"images":{"posters":[{"file_path":"/en.jpg","iso_639_1":"en","width":2000,"height":3000},{"file_path":"/fr.jpg","iso_639_1":"fr","width":1000,"height":1500}],
				"backdrops":[{"file_path":"/with-text.jpg","iso_639_1":"en"},{"file_path":"/textless.jpg","iso_639_1":null,"width":3840,"height":2160}],
				"logos":[{"file_path":"/logo-fr.svg","iso_639_1":"fr"},{"file_path":"/logo-en.png","iso_639_1":"en"}]}}`)
	case "/3/movie/550":
		say(`{"id":550,"title":"Fight Club","release_date":"1999","poster_path":"/550.jpg","images":{"posters":[],"backdrops":[],"logos":[]},
			"release_dates":{"results":[{"iso_3166_1":"BR","release_dates":[{"certification":"18"}]}]},"external_ids":{}}`)
	case "/3/tv/63639":
		say(`{"id":63639,"name":"The Expanse","original_name":"The Expanse","first_air_date":"2015-12-14","genres":[{"name":"Sci-Fi & Fantasy"}],
			"content_ratings":{"results":[{"iso_3166_1":"FR","rating":"10"},{"iso_3166_1":"US","rating":"TV-14"},{"iso_3166_1":"FR","rating":"12"}]},
			"external_ids":{"imdb_id":"tt3230854","tvdb_id":280619},"created_by":[` + person(9, "Mark Fergus", "") + `],
			"images":{"posters":[{"file_path":"/de.jpg","iso_639_1":"de"},{"file_path":"/de2.jpg","iso_639_1":"de"}],"logos":[{"file_path":"/l.png","iso_639_1":"de"}]}}`)
	case "/3/tv/63639/season/1":
		say(`{"name":"Saison 1","overview":"Le début.","poster_path":"/s1.jpg","episodes":[{"episode_number":1,"name":"Dulcinée","overview":"…","still_path":"/e1.jpg"},
			{"episode_number":2,"name":"Le Chant","overview":"","still_path":""}]}`)
	case "/3/find/tt1160419":
		say(`{"movie_results":[{"id":438631}],"tv_results":[]}`)
	case "/3/find/280619":
		say(`{"movie_results":[],"tv_results":[{"id":63639}]}`)
	case "/3/movie/438631/images":
		posters := []string{}
		for i := 0; i < 45; i++ {
			posters = append(posters, fmt.Sprintf(`{"file_path":"/p%d.jpg","iso_639_1":"fr","width":10,"height":15}`, i))
		}
		say(`{"posters":[` + strings.Join(posters, ",") + `,{"file_path":"/../secret.jpg"}],"backdrops":[{"file_path":"/b.jpg","iso_639_1":null}],"logos":[{"file_path":"/c.png","iso_639_1":"en"},{"file_path":"/c.svg"}]}`)
	case "/3/movie/438631/videos", "/3/tv/63639/videos":
		if q.Get("language") == "en-US" {
			say(`{"results":[{"iso_639_1":"en","name":"Teaser","key":"tEn","site":"YouTube","type":"Teaser","official":true},
				{"iso_639_1":"en","name":"Fan","key":"fan","site":"YouTube","type":"Trailer","official":false},
				{"iso_639_1":"en","name":"Trailer","key":"trEn","site":"YouTube","type":"Trailer","official":true},
				{"iso_639_1":"en","name":"Clip","key":"clip","site":"YouTube","type":"Clip","official":true},
				{"iso_639_1":"en","name":"Vimeo","key":"vim","site":"Vimeo","type":"Trailer","official":true}]}`)
			return
		}
		say(`{"results":[{"iso_639_1":"fr","name":"Bande-annonce","key":"trFr","site":"YouTube","type":"Trailer","official":true}]}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		say(`{"status_code":34,"status_message":"The resource you requested could not be found."}`)
	}
}

func web(ctx context.Context, method, rawURL string, headers map[string][]string, body []byte) (int, map[string][]string, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(body))
	if err != nil {
		return 0, nil, nil, err
	}
	for k, vs := range headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, nil, errors.New("unreachable")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, b, nil
}

type graphHost struct{ base string }

func (h graphHost) Fetch(ctx context.Context, method, rawURL string, headers map[string][]string, body []byte) (engine.Response, error) {
	rawURL = strings.Replace(rawURL, "https://"+APIHost, h.base, 1)
	rawURL = strings.Replace(rawURL, "https://"+ImageHost, h.base, 1)
	status, hh, b, err := web(ctx, method, rawURL, headers, body)
	return engine.Response{Status: status, Headers: hh, Body: b}, err
}

func (graphHost) Log(string, string) {}

// through gives a provider as the server sees it, whatever answers.
func through(call func(ctx context.Context, method string, params json.RawMessage) (any, error)) remote.Provider {
	return remote.Provider{Call: func(ctx context.Context, method string, params, result any) error {
		b, _ := json.Marshal(params)
		out, err := call(ctx, method, b)
		if err != nil {
			return err
		}
		b, _ = json.Marshal(out)
		return json.Unmarshal(b, result)
	}}
}

func TestTheGraphDescribesWorksAsTheSource(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(fakeTMDB))
	defer srv.Close()
	for _, c := range []struct{ name, key, language string }{
		{"v3 key, French", "0123456789abcdef0123456789abcdef", "fr-FR"},
		{"v4 token, English", "v4token", "en-US"},
		{"v3 key, German", "0123456789abcdef0123456789abcdef", "de-DE"},
		{"a wrong key", "nope", "fr-FR"},
	} {
		t.Run(c.name, func(t *testing.T) {
			client := New(Options{Key: c.key, Language: c.language, APIBase: srv.URL + "/3", ImageBase: srv.URL + "/t/p",
				HTTP: outbound.New(outbound.Options{AnyHost: true, AllowPrivate: true, AllowHTTP: true})})
			module := through(func(ctx context.Context, method string, params json.RawMessage) (any, error) {
				return remote.Handle(ctx, client, method, params)
			})
			manifest, graph, _, ok := examples.Starter("fiches-tmdb")
			if !ok {
				t.Fatal("no example fiches-tmdb")
			}
			env, err := examples.Env(manifest)
			if err != nil {
				t.Fatal(err)
			}
			g, err := blueprint.ParseBytes(graph)
			if err != nil {
				t.Fatal(err)
			}
			prog, err := blueprint.Check(g, env)
			if err != nil {
				t.Fatal(err)
			}
			e := engine.New(prog, engine.Options{Host: graphHost{srv.URL}, Dir: t.TempDir()})
			_ = e.Configure(context.Background(), map[string]any{"api_key": c.key, "language": c.language, "external_videos": true})
			graphSide := through(func(ctx context.Context, method string, params json.RawMessage) (any, error) {
				return e.Call(ctx, method, params)
			})
			ctx := context.Background()
			same := func(what string, want, got any, werr, gerr error) {
				t.Helper()
				for _, sentinel := range []error{metadata.ErrNotFound, metadata.ErrUnauthorized, metadata.ErrUnavailable} {
					if errors.Is(werr, sentinel) != errors.Is(gerr, sentinel) {
						t.Errorf("%s: the module %v, the graph %v", what, werr, gerr)
						return
					}
				}
				if (werr == nil) != (gerr == nil) {
					t.Errorf("%s: the module %v, the graph %v", what, werr, gerr)
					return
				}
				if !reflect.DeepEqual(want, got) {
					wb, _ := json.MarshalIndent(want, "", " ")
					gb, _ := json.MarshalIndent(got, "", " ")
					t.Errorf("%s:\n the module %s\n the graph  %s", what, wb, gb)
				}
			}
			for _, s := range []struct {
				kind  metadata.Kind
				title string
				year  int
			}{{metadata.Movie, "La Vie des autres", 2006}, {metadata.Movie, "Das Leben", 0}, {metadata.Series, "The Expanse", 2015}, {metadata.Movie, "Boom", 0}} {
				w, werr := module.Search(ctx, s.kind, s.title, s.year)
				gg, gerr := graphSide.Search(ctx, s.kind, s.title, s.year)
				same("search "+s.title, w, gg, werr, gerr)
			}
			for _, d := range []struct {
				kind metadata.Kind
				id   string
			}{{metadata.Movie, "438631"}, {metadata.Movie, "550"}, {metadata.Series, "63639"}, {metadata.Movie, "999"}} {
				w, werr := module.Details(ctx, d.kind, d.id)
				gg, gerr := graphSide.Details(ctx, d.kind, d.id)
				if testing.Verbose() && gerr == nil {
					age := -1
					if gg.AgeMin != nil {
						age = *gg.AgeMin
					}
					t.Logf("%s: %d credits, %d images, genres %v, age %d, ids %v, saga %v", d.id, len(gg.Credits), len(gg.Images), gg.Genres, age, gg.IDs, gg.Collection != nil)
				}
				same("details "+d.id, w, gg, werr, gerr)
				wi, werr := module.Images(ctx, d.kind, d.id)
				gi, gerr := graphSide.Images(ctx, d.kind, d.id)
				same("images "+d.id, wi, gi, werr, gerr)
				wv, werr := module.Videos(ctx, d.kind, d.id)
				gv, gerr := graphSide.Videos(ctx, d.kind, d.id)
				same("videos "+d.id, wv, gv, werr, gerr)
			}
			for _, n := range []int{1, 9} {
				w, werr := module.Season(ctx, "63639", n)
				gg, gerr := graphSide.Season(ctx, "63639", n)
				same(fmt.Sprint("season ", n), w, gg, werr, gerr)
			}
			for _, f := range []struct {
				kind     metadata.Kind
				provider string
				id       string
			}{{metadata.Movie, "imdb", "tt1160419"}, {metadata.Series, "tvdb", "280619"}, {metadata.Series, "imdb", "tt1160419"}, {metadata.Movie, "anidb", "1"},
				{metadata.Movie, "imdb", "tt1/../x"}} {
				w, werr := module.FindByExternal(ctx, f.kind, f.provider, f.id)
				gg, gerr := graphSide.FindByExternal(ctx, f.kind, f.provider, f.id)
				same("find "+f.provider+" "+f.id, w, gg, werr, gerr)
			}
			for _, im := range []struct{ path, size string }{{"/poster.jpg", "w500"}, {"/gone.jpg", "original"}, {"/page.png", "w92"}, {"/poster.jpg", "huge"}} {
				wd, wct, werr := module.Image(ctx, im.path, im.size)
				gd, gct, gerr := graphSide.Image(ctx, im.path, im.size)
				same("image "+im.path+" "+im.size, []any{wd, wct}, []any{gd, gct}, werr, gerr)
			}
		})
	}
}
