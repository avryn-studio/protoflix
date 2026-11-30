package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/engine"
	"protoflix/server/internal/blueprint/examples"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/transfer"
	"protoflix/server/modules/internal/kit"
)

// The same module, redone as a graph (examples.QBittorrent): against the same
// qBittorrent, it gives the same states, the same files and the same refusals.

// fakeQBittorrent answers as the WebUI API v2 does: a form sign-in that sets a
// cookie, 403 without it, then the torrents.
type fakeQBittorrent struct {
	mu        sync.Mutex
	password  string // "" lets anyone in, without a session
	blocked   bool   // the client refuses this address after too many tries
	noContent bool   // a recent version: 204 to a good sign-in
	sessions  int    // a new cookie at each sign-in; the old one expires
	info      map[string]string
	files     map[string]string
	refuseAdd bool
}

func (f *fakeQBittorrent) cookie() string { return "QBT_SID_8080=s" + string(rune('0'+f.sessions)) }

func (f *fakeQBittorrent) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/api/v2/auth/login" {
		_ = r.ParseForm()
		switch {
		case f.blocked:
			w.WriteHeader(http.StatusForbidden)
		case r.PostForm.Get("username") == "me" && r.PostForm.Get("password") == f.password:
			f.sessions++
			w.Header().Add("Set-Cookie", f.cookie()+"; HttpOnly; SameSite=Strict; path=/")
			if f.noContent {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			io.WriteString(w, "Ok.")
		default:
			io.WriteString(w, "Fails.")
		}
		return
	}
	if f.password != "" && (f.sessions == 0 || r.Header.Get("Cookie") != f.cookie()) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, "Forbidden")
		return
	}
	switch r.URL.Path {
	case "/api/v2/torrents/add":
		if f.refuseAdd {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		io.WriteString(w, "Ok.")
	case "/api/v2/torrents/info":
		if t, ok := f.info[r.URL.Query().Get("hashes")]; ok {
			io.WriteString(w, "["+t+"]")
			return
		}
		io.WriteString(w, "[]")
	case "/api/v2/torrents/files":
		io.WriteString(w, f.files[r.URL.Query().Get("hash")])
	default:
		http.NotFound(w, r)
	}
}

func web(ctx context.Context, method, url string, headers map[string][]string, body []byte) (int, map[string][]string, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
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

type graphHost struct{}

func (graphHost) Fetch(ctx context.Context, method, url string, headers map[string][]string, body []byte) (engine.Response, error) {
	status, h, b, err := web(ctx, method, url, headers, body)
	return engine.Response{Status: status, Headers: h, Body: b}, err
}

func (graphHost) Log(string, string) {}

func graphOf(t *testing.T, settings map[string]any) *engine.Engine {
	t.Helper()
	manifest, graph, _, ok := examples.Starter("client-qbittorrent")
	if !ok {
		t.Fatal("no example client-qbittorrent")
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
	e := engine.New(prog, engine.Options{Host: graphHost{}, Dir: t.TempDir()})
	if err := e.Configure(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	return e
}

func moduleOf(settings map[string]any) *client {
	fetch := func(ctx context.Context, method, url string, headers map[string][]string, body []byte) (kit.Response, error) {
		status, h, b, err := web(ctx, method, url, headers, body)
		return kit.Response{Status: status, Headers: h, Body: b}, err
	}
	return &client{fetch: fetch, settings: func(k string) string { s, _ := settings[k].(string); return s }}
}

type outcome struct {
	Status transfer.Status
	Code   string
	Msg    string
}

func ofModule(st transfer.Status, err error) outcome {
	if err != nil {
		return outcome{Code: transfer.CodeOf(err), Msg: err.Error()}
	}
	return outcome{Status: st}
}

func ofGraph(t *testing.T, out map[string]any, err error) outcome {
	t.Helper()
	if err != nil {
		var pe *protocol.Error
		if !errors.As(err, &pe) {
			t.Fatalf("not a protocol error: %v", err)
		}
		return outcome{Code: pe.Code, Msg: pe.Message}
	}
	b, _ := json.Marshal(out)
	var st transfer.Status
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	return outcome{Status: st}
}

const (
	hDownloading = "1111111111111111111111111111111111111111"
	hFinished    = "2222222222222222222222222222222222222222"
	hChecking    = "3333333333333333333333333333333333333333"
	hBroken      = "4444444444444444444444444444444444444444"
	hUnknown     = "5555555555555555555555555555555555555555"
	hMoving      = "6666666666666666666666666666666666666666"
)

func world() (map[string]string, map[string]string) {
	info := map[string]string{
		hDownloading: `{"hash":"` + hDownloading + `","name":"Film","total_size":1000,"progress":0.25,"dlspeed":512,"num_seeds":7,"state":"downloading"}`,
		hFinished:    `{"hash":"` + hFinished + `","name":"Série","total_size":30,"progress":1,"dlspeed":0,"num_seeds":0,"state":"uploading"}`,
		hChecking:    `{"hash":"` + hChecking + `","name":"Vérif","total_size":10,"progress":1,"dlspeed":0,"num_seeds":0,"state":"checkingUP"}`,
		hBroken:      `{"hash":"` + hBroken + `","name":"Perdu","total_size":10,"progress":0.5,"dlspeed":0,"num_seeds":0,"state":"missingFiles"}`,
		hMoving:      `{"hash":"` + hMoving + `","name":"Déplacé","total_size":10,"progress":1,"dlspeed":0,"num_seeds":0,"state":"moving"}`,
	}
	files := map[string]string{
		hFinished: `[{"name":"Série/E01.mkv","size":10,"priority":1,"progress":1},{"name":"Série/E02.mkv","size":10,"priority":7,"progress":1},` +
			`{"name":"Série/extra.nfo","size":10,"priority":0,"progress":0}]`,
	}
	return info, files
}

func TestTheGraphFollowsTransfersAsTheModule(t *testing.T) {
	for name, c := range map[string]struct {
		fake     *fakeQBittorrent
		password string
	}{
		"open to this address": {fake: &fakeQBittorrent{}},
		"signed in":            {fake: &fakeQBittorrent{password: "pw"}, password: "pw"},
		"204 at sign-in":       {fake: &fakeQBittorrent{password: "pw", noContent: true}, password: "pw"},
		"wrong password":       {fake: &fakeQBittorrent{password: "pw"}, password: "nope"},
		"address blocked":      {fake: &fakeQBittorrent{password: "pw", blocked: true}, password: "pw"},
		"add refused":          {fake: &fakeQBittorrent{password: "pw", refuseAdd: true}, password: "pw"},
	} {
		t.Run(name, func(t *testing.T) {
			// Two clients, each with its own state, since both sign in.
			mk := func() (*fakeQBittorrent, *httptest.Server) {
				info, files := world()
				fake := &fakeQBittorrent{password: c.fake.password, blocked: c.fake.blocked, noContent: c.fake.noContent, refuseAdd: c.fake.refuseAdd, info: info, files: files}
				return fake, httptest.NewServer(fake)
			}
			mFake, mSrv := mk()
			defer mSrv.Close()
			gFake, gSrv := mk()
			defer gSrv.Close()
			settings := func(url string) map[string]any {
				return map[string]any{"url": url + "/", "username": "me", "password": c.password, "local_folder": "/srv/dl"}
			}
			mod := moduleOf(settings(mSrv.URL))
			g := graphOf(t, settings(gSrv.URL))
			compare := func(what string, want, got outcome) {
				t.Helper()
				wb, _ := json.Marshal(want)
				gb, _ := json.Marshal(got)
				if string(wb) != string(gb) {
					t.Errorf("%s:\n the module %s\n the graph  %s", what, wb, gb)
				}
			}
			for _, h := range []string{hDownloading, hFinished, hChecking, hBroken, hUnknown, hMoving} {
				st, err := mod.Status(context.Background(), h)
				out, gerr := g.Call(context.Background(), transfer.MethodStatus, mustJSON(map[string]string{"ref": h}))
				compare("status "+h[:4], ofModule(st, err), ofGraph(t, out, gerr))
			}
			// The session expires on both sides: one more sign-in, then the same answers.
			mFake.mu.Lock()
			mFake.sessions += 2
			mFake.mu.Unlock()
			gFake.mu.Lock()
			gFake.sessions += 2
			gFake.mu.Unlock()
			for _, m := range []string{"magnet:?xt=urn:btih:" + hFinished, "magnet:?xt=urn:btih:" + strings.ToUpper(hDownloading) + "&dn=Film&tr=udp%3A%2F%2Ft",
				"magnet:?xt=urn:btih:" + hUnknown, "magnet:?dn=no-hash"} {
				st, err := mod.Add(context.Background(), m)
				out, gerr := g.Call(context.Background(), transfer.MethodAdd, mustJSON(map[string]string{"magnet": m}))
				want, got := ofModule(st, err), ofGraph(t, out, gerr)
				if strings.Contains(m, "no-hash") {
					want.Msg, got.Msg = "", ""
				}
				compare("add "+m, want, got)
			}
			want := (&module{c: mod}).Check(context.Background())
			got := g.Check(context.Background())
			if want.State != got.State || want.Message != got.Message {
				t.Errorf("check: the module %+v, the graph %+v", want, got)
			}
		})
	}
}

func mustJSON(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
