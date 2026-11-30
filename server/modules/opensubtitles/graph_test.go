package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/engine"
	"protoflix/server/internal/blueprint/examples"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/subtitles"
	"protoflix/server/modules/internal/kit"
)

// The same module, redone as a graph (examples.OpenSubtitles): against the same
// OpenSubtitles, it signs in the same way, finds the same subtitles, fetches the
// same files, follows the same quota and refuses with the same reasons.

// world answers as OpenSubtitles does. Each side has its own, since both sign in.
type world struct {
	mu        sync.Mutex
	password  string // the account's
	vip       bool
	expire    bool // the first search answers 401: the token expired
	busy      int  // the next requests answer 429, with this Retry-After
	busyCount int  // that many of them
	searchErr int  // the search answers this status
	quota406  bool // the download answers 406
	negative  bool // the download says remaining -1
	searches  []string
	logins    int
}

func (w *world) answer(method, raw string, h map[string][]string, body []byte) (int, map[string][]string, []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !strings.HasPrefix(raw, "https://www.") && (h["Api-Key"] == nil || h["Api-Key"][0] != "key") {
		return 403, nil, []byte(`{"message":"no api key"}`)
	}
	if w.busyCount > 0 && !strings.HasPrefix(raw, "https://www.") {
		w.busyCount--
		return 429, map[string][]string{"Retry-After": {fmt.Sprint(w.busy)}}, []byte(`{"message":"Throttle limit reached"}`)
	}
	u, _ := url.Parse(raw)
	signed := h["Authorization"] != nil && h["Authorization"][0] == "Bearer tok"
	switch {
	case strings.HasSuffix(u.Path, "/login"):
		w.logins++
		var in map[string]string
		_ = json.Unmarshal(body, &in)
		if in["username"] != "me" || in["password"] != w.password {
			return 401, nil, []byte(`{"message":"Invalid username/password"}`)
		}
		base := "api.opensubtitles.com"
		if w.vip {
			base = "vip-api.opensubtitles.com"
		}
		return 200, nil, []byte(`{"token":"tok","base_url":"` + base + `"}`)
	case strings.HasSuffix(u.Path, "/infos/user"):
		return 200, nil, []byte(`{"data":{"allowed_downloads":20,"remaining_downloads":17}}`)
	case strings.HasSuffix(u.Path, "/subtitles"):
		if w.vip && u.Host != "vip-api.opensubtitles.com" {
			return 400, nil, []byte(`{"message":"use the vip host"}`)
		}
		w.searches = append(w.searches, u.RawQuery)
		if w.expire && signed {
			w.expire = false
			return 401, nil, []byte(`{"message":"token expired"}`)
		}
		if w.searchErr != 0 {
			if w.searchErr == 403 {
				return 403, nil, []byte(`{"errors":["You cannot consume this service"]}`)
			}
			return w.searchErr, nil, []byte(`oops`)
		}
		return 200, nil, []byte(`{"data":[
			{"attributes":{"language":"fr","release":"Film.2001.1080p","download_count":512,"hearing_impaired":true,"moviehash_match":true,"fps":23.976,"files":[{"file_id":42}]}},
			{"attributes":{"language":"en","release":"Film AI","download_count":3,"ai_translated":true,"files":[{"file_id":7}]}},
			{"attributes":{"language":"fr","release":"two cds","files":[{"file_id":1},{"file_id":2}]}}]}`)
	case strings.HasSuffix(u.Path, "/download"):
		var in struct {
			FileID int64 `json:"file_id"`
		}
		_ = json.Unmarshal(body, &in)
		if w.quota406 {
			return 406, nil, []byte(`{"message":"You have downloaded your allowed 5 subtitles for 24h","remaining":-1,"reset_time_utc":"2099-01-01T07:30:00.000Z"}`)
		}
		if w.negative {
			return 200, nil, []byte(`{"link":"https://www.opensubtitles.com/download/x/a.srt","remaining":-1,"reset_time_utc":"2099-01-01T07:30:00Z"}`)
		}
		if in.FileID != 42 {
			return 404, nil, []byte(`{"message":"not found"}`)
		}
		return 200, nil, []byte(`{"link":"https://www.opensubtitles.com/download/ABC/subfile/Film.srt?t=1","file_name":"Film.srt","remaining":16,"reset_time_utc":"2099-01-01T23:59:59.999Z"}`)
	case u.Host == "www.opensubtitles.com" && strings.HasPrefix(u.Path, "/download/"):
		return 200, nil, []byte("1\n00:00:01,000 --> 00:00:02,000\nBonjour \xe9t\xe9\n")
	}
	return 500, nil, []byte("unexpected " + raw)
}

type graphHost struct{ w *world }

func (h graphHost) Fetch(_ context.Context, method, raw string, headers map[string][]string, body []byte) (engine.Response, error) {
	status, hh, b := h.w.answer(method, raw, headers, body)
	return engine.Response{Status: status, Headers: hh, Body: b}, nil
}

func (graphHost) Log(string, string) {}

func graphOf(t *testing.T, w *world, settings map[string]any) *engine.Engine {
	t.Helper()
	manifest, graph, _, ok := examples.Starter("sous-titres-opensubtitles")
	if !ok {
		t.Fatal("no example sous-titres-opensubtitles")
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
	e := engine.New(prog, engine.Options{Host: graphHost{w}, Dir: t.TempDir()})
	if err := e.Configure(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	return e
}

func moduleOf(w *world, settings map[string]any) *client {
	fetch := func(_ context.Context, method, raw string, h map[string][]string, body []byte) (kit.Response, error) {
		status, hh, b := w.answer(method, raw, h, body)
		return kit.Response{Status: status, Headers: hh, Body: b}, nil
	}
	// The module in Go has its key compiled in; the graph reads it from its settings.
	key, _ := settings["api_key"].(string)
	return &client{fetch: fetch, settings: func(k string) string { s, _ := settings[k].(string); return s }, key: key}
}

// seen is an answer as the server keeps it (subtitles.Remote), or its refusal:
// code, reason, words, and the wait to the nearest few seconds.
func seen(t *testing.T, method string, out any, err error) string {
	t.Helper()
	r := subtitles.Remote{Call: func(_ context.Context, _ string, _, result any) error {
		if err != nil {
			return err
		}
		b, _ := json.Marshal(out)
		return json.Unmarshal(b, result)
	}}
	var v any
	var rerr error
	if method == subtitles.MethodSearch {
		v, rerr = r.Search(context.Background(), subtitles.Query{})
	} else {
		v, rerr = r.Fetch(context.Background(), "x")
	}
	if rerr != nil {
		var se *subtitles.Error
		if errors.As(rerr, &se) {
			return fmt.Sprintf("refusal %s %s: %s (wait ~%ds)", se.Code, se.Reason, se.Msg, (int(se.Wait.Seconds())+2)/5*5)
		}
		return "error " + rerr.Error()
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func TestTheGraphFindsSubtitlesAsTheModule(t *testing.T) {
	queries := []map[string]any{
		{"kind": "movie", "imdb_id": "tt0133093", "tmdb_id": "603", "languages": []string{"en", "fr"}, "moviehash": "8E245D9679D31E12", "title": "The Matrix"},
		{"kind": "movie", "tmdb_id": "0603", "languages": []string{"fr"}, "title": "The Matrix", "year": 1999},
		{"kind": "episode", "parent_imdb_id": "tt0944947", "season": 1, "episode": 2, "languages": []string{"fr"}, "title": "Winter"},
		{"kind": "episode", "imdb_id": "tt1480055", "parent_imdb_id": "tt0944947", "season": 1, "episode": 1, "languages": []string{"fr"}},
		{"kind": "movie", "title": "Un Film, l'été", "year": 2001, "languages": []string{"fr", "pt-BR"}},
	}
	fetches := []string{"42", "0042", "abc", "0", "7"}
	for name, c := range map[string]struct {
		settings map[string]any
		world    func() *world
	}{
		"anonymous":            {map[string]any{"api_key": "key"}, func() *world { return &world{} }},
		"an account":           {map[string]any{"api_key": "key", "username": " me ", "password": "pw"}, func() *world { return &world{password: "pw"} }},
		"a VIP account":        {map[string]any{"api_key": "key", "username": "me", "password": "pw"}, func() *world { return &world{password: "pw", vip: true} }},
		"a wrong password":     {map[string]any{"api_key": "key", "username": "me", "password": "nope"}, func() *world { return &world{password: "pw"} }},
		"no application key":   {map[string]any{"api_key": "other"}, func() *world { return &world{} }},
		"a token that expired": {map[string]any{"api_key": "key", "username": "me", "password": "pw"}, func() *world { return &world{password: "pw", expire: true} }},
		"a short busy spell":   {map[string]any{"api_key": "key"}, func() *world { return &world{busy: 1, busyCount: 1} }},
		"a long busy spell":    {map[string]any{"api_key": "key"}, func() *world { return &world{busy: 10, busyCount: 1} }},
		"busy twice":           {map[string]any{"api_key": "key"}, func() *world { return &world{busy: 1, busyCount: 2} }},
		"the service refuses":  {map[string]any{"api_key": "key"}, func() *world { return &world{searchErr: 403} }},
		"the service fails":    {map[string]any{"api_key": "key"}, func() *world { return &world{searchErr: 500} }},
		"the day is spent":     {map[string]any{"api_key": "key", "username": "me", "password": "pw"}, func() *world { return &world{password: "pw", quota406: true} }},
		"spent, anonymous":     {map[string]any{"api_key": "key"}, func() *world { return &world{negative: true} }},
	} {
		t.Run(name, func(t *testing.T) {
			mw, gw := c.world(), c.world()
			mod := moduleOf(mw, c.settings)
			g := graphOf(t, gw, c.settings)
			ctx := context.Background()
			for i, q := range queries {
				params, _ := json.Marshal(q)
				mo, merr := subtitles.Handle(ctx, mod, subtitles.MethodSearch, params)
				gout, gerr := g.Call(ctx, subtitles.MethodSearch, params)
				want, got := seen(t, subtitles.MethodSearch, mo, merr), seen(t, subtitles.MethodSearch, gout, gerr)
				if want != got {
					t.Errorf("search %d:\n the module %s\n the graph  %s", i, want, got)
				}
			}
			mw.mu.Lock()
			gw.mu.Lock()
			if strings.Join(mw.searches, " | ") != strings.Join(gw.searches, " | ") {
				t.Errorf("searched:\n the module %q\n the graph  %q", mw.searches, gw.searches)
			}
			if mw.logins != gw.logins {
				t.Errorf("signed in: the module %d times, the graph %d", mw.logins, gw.logins)
			}
			mw.mu.Unlock()
			gw.mu.Unlock()
			for _, id := range fetches {
				params, _ := json.Marshal(map[string]string{"id": id})
				mo, merr := subtitles.Handle(ctx, mod, subtitles.MethodFetch, params)
				gout, gerr := g.Call(ctx, subtitles.MethodFetch, params)
				want, got := seen(t, subtitles.MethodFetch, mo, merr), seen(t, subtitles.MethodFetch, gout, gerr)
				if want != got {
					t.Errorf("fetch %s:\n the module %s\n the graph  %s", id, want, got)
				}
			}
			want := (&module{c: mod}).Check(ctx)
			got := g.Check(ctx)
			if want.State != got.State || (want.State == protocol.CheckOK) != (got.State == protocol.CheckOK) {
				t.Errorf("check: the module %+v, the graph %+v", want, got)
			}
		})
	}
}
