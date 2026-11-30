package musicbrainz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

// The same source, redone as a graph (examples.MusicBrainz): against the same
// MusicBrainz and the same archive, through the server's port on both sides,
// the same releases and the same covers.

const (
	album  = "0f5a2c3d-1111-4a4a-8b8b-0123456789ab"
	group  = "9e8d7c6b-2222-4b4b-9c9c-ba9876543210"
	noArt  = "aaaaaaaa-3333-4c4c-8d8d-aaaaaaaaaaaa"
	broken = "bbbbbbbb-4444-4d4d-9e9e-bbbbbbbbbbbb"
)

func fakeBrainz(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/ws/2/release/":
		q := r.URL.Query().Get("query")
		switch {
		case strings.Contains(q, "Busy"):
			w.WriteHeader(http.StatusServiceUnavailable)
		case strings.Contains(q, "Odd"):
			w.WriteHeader(http.StatusForbidden)
		case q == `release:"Kind of Blue" AND artist:"Miles Davis"`:
			io.WriteString(w, `{"releases":[{"id":"`+album+`","score":100,"title":"Kind of Blue","date":"1959-08-17","track-count":5,
				"artist-credit":[{"name":"Miles Davis"},{"name":"&"},{"name":"His Sextet"}],"release-group":{"id":"`+group+`"}},
				{"id":"`+noArt+`","score":81,"title":"Kind of Blue (Legacy)","date":"1997","track-count":10,"artist-credit":[{"name":"Miles Davis"}],"release-group":{"id":"`+group+`"}},
				{"id":"not-an-mbid","score":50,"title":"Bootleg"}]}`)
		case q == `release:"AC\/DC \(Live\)\: \"Best\"" AND artist:"AC\/DC"`:
			io.WriteString(w, `{"releases":[{"id":"`+broken+`","score":90,"title":"Live","date":"1992-10","track-count":14,"artist-credit":[{"name":"AC/DC"}]}]}`)
		default:
			io.WriteString(w, `{"releases":[]}`)
		}
	case strings.HasPrefix(r.URL.Path, "/release/"+album+"/front-500"), strings.HasPrefix(r.URL.Path, "/release-group/"+group+"/front-500"):
		// As the archive does: on to one of archive.org's machines.
		http.Redirect(w, r, "/ia800/items/front.jpg", http.StatusTemporaryRedirect)
	case r.URL.Path == "/ia800/items/front.jpg":
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01cover"))
	case strings.Contains(r.URL.Path, broken):
		w.WriteHeader(http.StatusBadGateway)
	default:
		http.NotFound(w, r)
	}
}

type graphHost struct{ base string }

func (h graphHost) Fetch(ctx context.Context, method, rawURL string, headers map[string][]string, body []byte) (engine.Response, error) {
	rawURL = strings.Replace(rawURL, "https://"+APIHost, h.base, 1)
	rawURL = strings.Replace(rawURL, "https://"+CoverHost, h.base, 1)
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(body))
	if err != nil {
		return engine.Response{}, err
	}
	req.Header = headers
	// The server's public client follows redirects between public hosts.
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return engine.Response{}, errors.New("unreachable")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return engine.Response{Status: resp.StatusCode, Headers: resp.Header, Body: b}, nil
}

func (graphHost) Log(string, string) {}

func through(call func(ctx context.Context, method string, params json.RawMessage) (any, error)) remote.MusicProvider {
	return remote.MusicProvider{Call: func(ctx context.Context, method string, params, result any) error {
		b, _ := json.Marshal(params)
		out, err := call(ctx, method, b)
		if err != nil {
			return err
		}
		b, _ = json.Marshal(out)
		return json.Unmarshal(b, result)
	}}
}

func TestTheGraphFindsAlbumsAsTheSource(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(fakeBrainz))
	defer srv.Close()
	loose := outbound.New(outbound.Options{AnyHost: true, AllowPrivate: true, AllowHTTP: true})
	client := New(Options{APIBase: srv.URL + "/ws/2", CoverBase: srv.URL, HTTP: loose, Files: loose})
	module := through(func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		return remote.HandleMusic(ctx, client, method, params)
	})
	manifest, graph, _, ok := examples.Starter("albums-musicbrainz")
	if !ok {
		t.Fatal("no example albums-musicbrainz")
	}
	env, _ := examples.Env(manifest)
	g, err := blueprint.ParseBytes(graph)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := blueprint.Check(g, env)
	if err != nil {
		t.Fatal(err)
	}
	e := engine.New(prog, engine.Options{Host: graphHost{srv.URL}, Dir: t.TempDir()})
	graphSide := through(func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		return e.Call(ctx, method, params)
	})
	ctx := context.Background()
	same := func(what string, want, got any, werr, gerr error) {
		t.Helper()
		for _, sentinel := range []error{metadata.ErrNotFound, metadata.ErrUnavailable} {
			if errors.Is(werr, sentinel) != errors.Is(gerr, sentinel) || (werr == nil) != (gerr == nil) {
				t.Errorf("%s: the module %v, the graph %v", what, werr, gerr)
				return
			}
		}
		if !reflect.DeepEqual(want, got) {
			t.Errorf("%s:\n the module %+v\n the graph  %+v", what, want, got)
		}
	}
	for _, s := range [][2]string{{"Kind of Blue", "Miles Davis"}, {`AC/DC (Live): "Best"`, "AC/DC"}, {"Nothing", "Nobody"}, {"Busy", "x"}, {"Odd", "x"}} {
		w, werr := module.Search(ctx, s[0], s[1])
		gg, gerr := graphSide.Search(ctx, s[0], s[1])
		same("search "+s[0], w, gg, werr, gerr)
		if s[0] == "Kind of Blue" && (len(gg) != 2 || gg[0].Artist != "Miles Davis & His Sextet") {
			t.Errorf("found %+v", gg)
		}
	}
	for _, c := range [][2]string{{"release", album}, {"release-group", group}, {"release", noArt}, {"release", broken}, {"label", album}, {"release", "nope"}} {
		w, werr := module.Cover(ctx, c[0], c[1])
		gg, gerr := graphSide.Cover(ctx, c[0], c[1])
		same("cover "+c[0]+" "+c[1], w, gg, werr, gerr)
	}
}
