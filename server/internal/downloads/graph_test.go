package downloads

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"testing"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/engine"
	"protoflix/server/internal/blueprint/examples"
)

type noHost struct{}

func (noHost) Fetch(context.Context, string, string, map[string][]string, []byte) (engine.Response, error) {
	return engine.Response{}, fmt.Errorf("no network here")
}
func (noHost) Log(string, string) {}

// The policy, redone as a graph (examples.Downloads): on every link and every
// state of the debrid account and of the clients, the same route and the same
// name as the server's own choice.
func TestTheGraphRoutesAsTheServer(t *testing.T) {
	manifest, graph, _, ok := examples.Starter("routes-telechargements")
	if !ok {
		t.Fatal("no example routes-telechargements")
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
	e := engine.New(prog, engine.Options{Host: noHost{}, Dir: t.TempDir()})
	sources := []struct{ kind, source string }{
		{"url", "https://1fichier.com/?abc123"},
		{"url", "https://www.Uptobox.com/xyz/Film%20Un.mkv"},
		{"url", "https://mega.nz/file/abc#key"},
		{"url", "https://cdn.example.org/films/Le%20Film%20(2001).mkv"},
		{"url", "https://cdn.example.org/films/dir/"},
		{"url", "https://cdn.example.org/"},
		{"url", "https://cdn.example.org"},
		{"url", "http://user@files.example.org:8080/a%2Fb.mkv?x=1"},
		{"url", "https://rapidgator.net/file/1/Serie.S01E01.mkv.html"},
		{"url", "https://trbt.cc/hpk5u3h7mu01.html"},
		{"magnet", "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Un+Film+%282001%29&tr=udp"},
		{"magnet", "magnet:?dn=+Espaces+&xt=urn:btih:0123456789abcdef0123456789abcdef01234567"},
		{"magnet", "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"},
	}
	n := 0
	for _, s := range sources {
		for mask := 0; mask < 32; mask++ {
			q := RouteQuestion{Kind: s.kind, Source: s.source, Debrid: mask&1 != 0, RouteTorrents: mask&2 != 0, RouteHosters: mask&4 != 0, Client: mask&8 != 0, Hoster: mask&16 != 0}
			want := DefaultRoute(q)
			params, _ := json.Marshal(q)
			out, err := e.Call(context.Background(), MethodRoute, params)
			if err != nil {
				t.Fatalf("%+v: %v", q, err)
			}
			b, _ := json.Marshal(out)
			var got RouteAnswer
			_ = json.Unmarshal(b, &got)
			if got != want {
				t.Errorf("%+v:\n the server %+v\n the graph  %+v", q, want, got)
			}
			n++
		}
	}
	t.Logf("%d choices compared", n)
}

// A policy module that fails, or names a route that does not exist, or a name
// with a path in it: the server decides, and its checks stay.
func TestTheServerKeepsTheLastWord(t *testing.T) {
	q := RouteQuestion{Kind: "url", Source: "https://cdn.example.org/Film.mkv"}
	for name, c := range map[string]struct {
		answer RouteAnswer
		err    error
		want   RouteAnswer
	}{
		"no answer":       {err: fmt.Errorf("down"), want: DefaultRoute(q)},
		"an unknown road": {answer: RouteAnswer{Route: "teleport"}, want: DefaultRoute(q)},
		"a path as name":  {answer: RouteAnswer{Route: "debrid", Name: "../../etc/passwd"}, want: RouteAnswer{Route: "debrid", Name: "Film.mkv"}},
		"its own choice":  {answer: RouteAnswer{Route: "client", Name: "Mon film.mkv"}, want: RouteAnswer{Route: "client", Name: "Mon film.mkv"}},
	} {
		s := &Service{log: slog.Default()}
		s.policy = func(_ context.Context, _ string, _, result any) error {
			if c.err != nil {
				return c.err
			}
			*result.(*RouteAnswer) = c.answer
			return nil
		}
		if got := s.route(context.Background(), q); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
