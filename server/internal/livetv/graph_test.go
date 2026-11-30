package livetv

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
)

// The playlists, redone as a graph (examples.IPTV): the same list gives the
// same channels and the same guide, whether Live TV reads it itself or a module
// reads it for it; the module only chooses, the server keeps the rest.

type fetchHost struct{}

func (fetchHost) Fetch(ctx context.Context, method, rawURL string, headers map[string][]string, body []byte) (engine.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(body))
	if err != nil {
		return engine.Response{}, err
	}
	req.Header = headers
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return engine.Response{}, errors.New("unreachable")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return engine.Response{Status: resp.StatusCode, Headers: resp.Header, Body: b}, nil
}

func (fetchHost) Log(string, string) {}

func iptvGraph(t *testing.T, settings map[string]any) (*engine.Engine, moduleCall) {
	t.Helper()
	manifest, graph, _, ok := examples.Starter("tv-iptv")
	if !ok {
		t.Fatal("no example tv-iptv")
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
	e := engine.New(prog, engine.Options{Host: fetchHost{}, Dir: t.TempDir()})
	e.SetSettings(settings)
	return e, func(ctx context.Context, method string, params, result any) error {
		b, _ := json.Marshal(params)
		out, err := e.Call(ctx, method, b)
		if err != nil {
			return err
		}
		b, _ = json.Marshal(out)
		return json.Unmarshal(b, result)
	}
}

func TestTheGraphReadsAListAsLiveTVDoes(t *testing.T) {
	var served string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/list.m3u" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, served)
	}))
	defer srv.Close()
	ctx := context.Background()
	e := newEnv(t)
	for _, list := range []string{sampleM3U, string(rune(0xfeff)) + sampleM3U, "#EXTM3U\n", "#EXTM3U\n#EXTINF:-1,Une\nhttps://a.example/1.m3u8\n"} {
		served = list
		want, werr := ParseM3U(strings.NewReader(list))
		_, call := iptvGraph(t, map[string]any{"playlist": srv.URL + "/list.m3u"})
		e.svc.mu.Lock()
		e.svc.modules = map[string]tvModule{"x.tv_iptv": {call: call}}
		e.svc.mu.Unlock()
		got, gerr := e.svc.fetchModule(ctx, Source{Kind: KindM3U, URL: "module:x.tv_iptv"})
		if (werr == nil) != (gerr == nil) {
			t.Fatalf("Live TV %v, the graph %v", werr, gerr)
		}
		// What a playlist stores of what it read; the graph does not count the
		// entries the parser skipped as the server does.
		got.Skipped, want.Skipped = 0, 0
		if want.Entries == nil {
			want.Entries = []PlaylistEntry{}
		}
		if got.Entries == nil {
			got.Entries = []PlaylistEntry{}
		}
		if !reflect.DeepEqual(want, got) {
			t.Errorf("Live TV %+v\nthe graph %+v", want, got)
		}
	}

	// Some groups only; another guide; a list that does not answer.
	served = sampleM3U
	_, call := iptvGraph(t, map[string]any{"playlist": srv.URL + "/list.m3u", "groups": " culture , Nothing", "guide": "https://guide.example/x.xml"})
	var a channelAnswer
	if err := call(ctx, MethodChannels, struct{}{}, &a); err != nil {
		t.Fatal(err)
	}
	if len(a.Channels) != 1 || a.Channels[0].Name != "Arte" || a.GuideURL != "https://guide.example/x.xml" {
		t.Fatalf("groups: %+v", a)
	}
	_, call = iptvGraph(t, map[string]any{"playlist": srv.URL + "/missing.m3u"})
	if err := call(ctx, MethodChannels, struct{}{}, &a); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("missing list: %v", err)
	}
}

func TestAModuleIsASourceOfItsOwn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "#EXTM3U\n#EXTINF:-1 group-title=\"Info\",France 24\nhttp://example.org/f24.m3u8\n#EXTINF:-1,Rien\nudp://239.0.0.1:1\n")
	}))
	defer srv.Close()
	ctx := context.Background()
	e := newEnv(t)
	_, call := iptvGraph(t, map[string]any{"playlist": srv.URL})
	e.svc.attachModule(ctx, "x.tv_iptv", "Listes IPTV", call, true, false)
	waitFor(t, func() bool {
		chs, _ := e.svc.Channels(ctx, viewer)
		return len(chs) == 1
	})
	chs, _ := e.svc.Channels(ctx, viewer)
	if chs[0].Name != "France 24" || chs[0].Group != "Info" || chs[0].SourceName != "Listes IPTV" {
		t.Fatalf("channels = %+v", chs)
	}
	// Not a playlist the administrator edits.
	if lists, _ := e.svc.Playlists(ctx, admin); len(lists) != 0 {
		t.Fatalf("playlists = %+v", lists)
	}
	// Started again: the same source, the same channel.
	e.svc.attachModule(ctx, "x.tv_iptv", "Listes IPTV", call, true, false)
	srcs, _ := e.store.Sources(ctx)
	if len(srcs) != 1 {
		t.Fatalf("sources = %+v", srcs)
	}
	// Stopped: its channels are hidden, kept; removed: gone.
	e.svc.detachModule("x.tv_iptv")
	if chs, _ := e.svc.Channels(ctx, viewer); len(chs) != 0 {
		t.Fatalf("stopped module still shown: %+v", chs)
	}
	if _, err := e.svc.fetchModule(ctx, srcs[0]); !errors.Is(err, ErrPlaylistFetch) {
		t.Fatalf("stopped module asked: %v", err)
	}
	if err := e.svc.forgetModule(ctx, "x.tv_iptv"); err != nil {
		t.Fatal(err)
	}
	if srcs, _ := e.store.Sources(ctx); len(srcs) != 0 {
		t.Fatalf("sources after purge = %+v", srcs)
	}
}
