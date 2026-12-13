package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/engine"
	"protoflix/server/internal/blueprint/examples"
	"protoflix/server/internal/indexsearch"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/modules/internal/kit"
)

// The same module, redone as a graph (examples.Torznab): on the same answers of
// the same indexers, it finds the same magnets and names the same failures.

const oneItemXML = `<?xml version="1.0"?><rss xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>
<item><title>Lone</title><guid isPermaLink="false">magnet:?xt=urn:btih:cccc&amp;dn=lone</guid>
  <torznab:attr name="size" value="1234"/><torznab:attr name="seeders" value="5"/></item>
</channel></rss>`

const mixedXML = `<?xml version="1.0"?><rss xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>
<item><title>Enclosed</title><enclosure url="magnet:?xt=urn:btih:dddd" length="77"/><torznab:attr name="seeders" value="5"/></item>
<item><title>Twice</title><link>magnet:?xt=urn:btih:eeee</link><torznab:attr name="seeders" value="1"/></item>
<item><title>Twice again</title><link>magnet:?xt=urn:btih:eeee</link><torznab:attr name="seeders" value="40"/></item>
<item><title>Bad attr, good link</title><link>magnet:?xt=urn:btih:ffff</link><torznab:attr name="magneturl" value="http://no"/>
  <torznab:attr name="size" value="10"/><torznab:attr name="size" value="20"/></item>
<item><title>Not a magnet</title><link>magnet:?dn=nohash</link></item>
</channel></rss>`

const emptyXML = `<?xml version="1.0"?><rss><channel><title>Nothing</title></channel></rss>`

// world answers as the indexers would, by host.
func world(raw string) (int, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return 0, "", err
	}
	switch u.Hostname() {
	case "up.example":
		return 200, feedXML, nil
	case "one.example":
		return 200, oneItemXML, nil
	case "mixed.example":
		return 200, mixedXML, nil
	case "empty.example":
		return 200, emptyXML, nil
	case "refuse.example":
		return 200, `<?xml version="1.0"?><error code="100" description="Invalid API Key"/>`, nil
	case "broken.example":
		return 500, "oops", nil
	case "junk.example":
		return 200, "not xml at all", nil
	}
	return 0, "", errors.New("unreachable")
}

// graphHost is the server, for the engine.
type graphHost struct {
	mu    sync.Mutex
	asked []string
}

func (h *graphHost) Fetch(_ context.Context, _, raw string, _ map[string][]string, _ []byte) (engine.Response, error) {
	h.mu.Lock()
	h.asked = append(h.asked, raw)
	h.mu.Unlock()
	status, body, err := world(raw)
	if err != nil {
		return engine.Response{}, err
	}
	return engine.Response{Status: status, Body: []byte(body)}, nil
}

func (h *graphHost) Log(string, string) {}

func graphEngine(t *testing.T, settings map[string]any) (*engine.Engine, *graphHost) {
	t.Helper()
	manifest, graph, _, ok := examples.Starter("recherche-torznab")
	if !ok {
		t.Fatal("no example recherche-torznab")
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
	h := &graphHost{}
	e := engine.New(prog, engine.Options{Host: h, Dir: t.TempDir()})
	if err := e.Configure(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	return e, h
}

func goSearcher(settings map[string]any) *searcher {
	fetch := func(_ context.Context, _, raw string, _ map[string][]string, _ []byte) (kit.Response, error) {
		status, body, err := world(raw)
		return kit.Response{Status: status, Body: []byte(body)}, err
	}
	return &searcher{fetch: fetch, settings: func(k string) string { s, _ := settings[k].(string); return s }}
}

// normal orders what the module in Go gives in an order of its own (its indexers
// answer at the same time): by seeders, then magnet; the failures by name.
func normal(t *testing.T, a indexsearch.Answer) indexsearch.Answer {
	t.Helper()
	if !slices.IsSortedFunc(a.Results, func(x, y indexsearch.Result) int { return y.Seeders - x.Seeders }) {
		t.Errorf("not sorted by seeders: %+v", a.Results)
	}
	slices.SortStableFunc(a.Results, func(x, y indexsearch.Result) int {
		if x.Seeders != y.Seeders {
			return y.Seeders - x.Seeders
		}
		return strings.Compare(x.Magnet, y.Magnet)
	})
	slices.Sort(a.Failed)
	if a.Results == nil {
		a.Results = []indexsearch.Result{}
	}
	return a
}

func TestTheGraphSearchesAsTheModule(t *testing.T) {
	for name, indexers := range map[string]string{
		"one indexer":            "http://up.example:9117/api?x=1",
		"a lone item":            "https://one.example/torznab/",
		"magnets found anywhere": "https://mixed.example/api",
		"nothing found":          "https://empty.example/api",
		"failures of each kind":  "https://refuse.example/api https://broken.example/api https://junk.example/api https://down.example/api",
		"all at once":            "http://up.example:9117/api?x=1  https://one.example/torznab/ https://mixed.example/api https://refuse.example/api\nhttps://down.example/api",
		"none set":               "",
	} {
		t.Run(name, func(t *testing.T) {
			settings := map[string]any{"indexers": indexers, "api_key": "k"}
			want, err := goSearcher(settings).Query(context.Background(), indexsearch.Ask{Query: "un film"})
			if err != nil {
				t.Fatal(err)
			}
			e, h := graphEngine(t, settings)
			out, err := e.Search(context.Background(), "un film")
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(out)
			var got indexsearch.Answer
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatal(err)
			}
			// The server reads both the same way (indexsearch.Remote): compare what it keeps.
			want, got = normal(t, kept(t, want)), normal(t, kept(t, got))
			wb, _ := json.MarshalIndent(want, "", " ")
			gb, _ := json.MarshalIndent(got, "", " ")
			t.Logf("%d results, %d failed, %d asked", len(got.Results), len(got.Failed), len(h.asked))
			if string(wb) != string(gb) {
				t.Errorf("the module:\n%s\nthe graph:\n%s", wb, gb)
			}
			for _, raw := range h.asked {
				u, _ := url.Parse(raw)
				if q := u.Query(); q.Get("q") != "un film" || q.Get("t") != "search" || q.Get("apikey") != "k" {
					t.Errorf("asked %s", raw)
				}
				if strings.Contains(raw, "up.example") && u.Query().Get("x") != "1" {
					t.Errorf("the address's own query is lost: %s", raw)
				}
			}
		})
	}
}

// kept is what indexsearch.Remote keeps of an answer.
func kept(t *testing.T, a indexsearch.Answer) indexsearch.Answer {
	t.Helper()
	r := indexsearch.Remote{Call: func(_ context.Context, _ string, _, result any) error {
		b, _ := json.Marshal(a)
		return json.Unmarshal(b, result)
	}}
	out, err := r.Query(context.Background(), indexsearch.Ask{Query: "q"})
	if err != nil {
		t.Fatal(err)
	}
	// What the module alone does: results that are files and the reasons (1.1.0), pages
	// and what helps choose (1.2.0).
	out.More = false
	for i := range out.Results {
		x := &out.Results[i]
		x.Leechers, x.Grabs, x.Published, x.Kind, x.Health = nil, 0, "", "", ""
	}
	out.Results = slices.DeleteFunc(out.Results, func(x indexsearch.Result) bool { return x.Magnet == "" })
	for i, f := range out.Failed {
		out.Failed[i], _, _ = strings.Cut(f, " (")
	}
	return out
}

func TestTheGraphChecksAsTheModule(t *testing.T) {
	for name, indexers := range map[string]string{
		"none":    "",
		"all up":  "http://up.example:9117/api?x=1 https://one.example/torznab/",
		"one bad": "http://up.example:9117/api https://refuse.example/api",
		"one off": "https://down.example/api",
	} {
		t.Run(name, func(t *testing.T) {
			settings := map[string]any{"indexers": indexers, "api_key": "k"}
			s := goSearcher(settings)
			want := (&module{s: s}).Check(context.Background())
			e, _ := graphEngine(t, settings)
			got := e.Check(context.Background())
			if got.State != want.State {
				t.Fatalf("state: the module %+v, the graph %+v", want, got)
			}
			if want.State != protocol.CheckOK {
				host, _, _ := strings.Cut(want.Message, " : ")
				if !strings.HasPrefix(got.Message, host) {
					t.Errorf("message: the module %q, the graph %q", want.Message, got.Message)
				}
			}
		})
	}
}
