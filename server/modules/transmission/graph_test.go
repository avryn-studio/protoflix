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
	"testing"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/engine"
	"protoflix/server/internal/blueprint/examples"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/transfer"
	"protoflix/server/modules/internal/kit"
)

// The same module, redone as a graph (examples.Transmission): against the same
// Transmission, it gives the same states, the same files and the same refusals.

// fakeTransmission answers as Transmission does: a 409 and a session number
// first, Basic sign-in when a user is set, then the RPC methods.
type fakeTransmission struct {
	user, password string
	status         int    // a status to answer with instead, when not 0
	result         string // the RPC result, "success" when empty
	body           string // a body to answer with instead
	torrents       map[string]string
}

func (f *fakeTransmission) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/transmission/rpc" {
		http.NotFound(w, r)
		return
	}
	if r.Header.Get(sessionHeader) != "s1" {
		w.Header().Set(sessionHeader, "s1")
		w.WriteHeader(http.StatusConflict)
		return
	}
	if f.user != "" {
		if u, p, _ := r.BasicAuth(); u != f.user || p != f.password {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	}
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	if f.body != "" {
		io.WriteString(w, f.body)
		return
	}
	var q struct {
		Method    string `json:"method"`
		Arguments struct {
			IDs []string `json:"ids"`
		} `json:"arguments"`
	}
	_ = json.NewDecoder(r.Body).Decode(&q)
	result := f.result
	if result == "" {
		result = "success"
	}
	args := "{}"
	if q.Method == "torrent-get" {
		var list []string
		for _, id := range q.Arguments.IDs {
			if t, ok := f.torrents[id]; ok {
				list = append(list, t)
			}
		}
		args = `{"torrents":[` + strings.Join(list, ",") + `]}`
	}
	io.WriteString(w, `{"result":`+quote(result)+`,"arguments":`+args+`}`)
}

func quote(s string) string { b, _ := json.Marshal(s); return string(b) }

// web reaches the fake server the way the broker would.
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
	manifest, graph, _, ok := examples.Starter("client-transmission")
	if !ok {
		t.Fatal("no example client-transmission")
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

// outcome is what the server keeps of an answer: the state as transfer.Remote
// reads it, or the refusal's code (and its words when they come from neither side's network library).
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
	downloading = `{"name":"Film","sizeWhenDone":1000,"percentDone":0.5,"leftUntilDone":500,"metadataPercentComplete":1,"rateDownload":300,"peersSendingToUs":4,"status":4,"error":0,"errorString":"","files":[]}`
	finished    = `{"name":"Série","sizeWhenDone":30,"percentDone":1,"leftUntilDone":0,"metadataPercentComplete":1,"rateDownload":0,"peersSendingToUs":0,"status":6,"error":2,"errorString":"tracker","files":[` +
		`{"name":"Série/E01.mkv","length":10,"bytesCompleted":10},{"name":"Série/E02.mkv","length":10,"bytesCompleted":10},{"name":"Série/extra.nfo","length":10,"bytesCompleted":0}]}`
	checking = `{"name":"Vérif","sizeWhenDone":10,"percentDone":1,"leftUntilDone":0,"metadataPercentComplete":1,"rateDownload":0,"peersSendingToUs":0,"status":2,"error":0,"errorString":"","files":[{"name":"a","length":10,"bytesCompleted":10}]}`
	broken   = `{"name":"Plein","sizeWhenDone":10,"percentDone":0.1,"leftUntilDone":9,"metadataPercentComplete":1,"rateDownload":0,"peersSendingToUs":0,"status":0,"error":3,"errorString":"No space left on device","files":[]}`
)

const (
	hashDownloading = "1111111111111111111111111111111111111111"
	hashFinished    = "2222222222222222222222222222222222222222"
	hashChecking    = "3333333333333333333333333333333333333333"
	hashBroken      = "4444444444444444444444444444444444444444"
	hashUnknown     = "5555555555555555555555555555555555555555"
)

func TestTheGraphFollowsTransfersAsTheModule(t *testing.T) {
	torrents := map[string]string{hashDownloading: downloading, hashFinished: finished, hashChecking: checking, hashBroken: broken}
	for name, c := range map[string]struct {
		fake fakeTransmission
		user string
	}{
		"no sign-in":           {fake: fakeTransmission{torrents: torrents}},
		"signed in":            {fake: fakeTransmission{user: "me", password: "pw", torrents: torrents}, user: "me"},
		"wrong password":       {fake: fakeTransmission{user: "me", password: "other", torrents: torrents}, user: "me"},
		"server error":         {fake: fakeTransmission{status: 500}},
		"refused by the RPC":   {fake: fakeTransmission{result: "invalid or corrupt torrent file", torrents: torrents}},
		"an unreadable answer": {fake: fakeTransmission{body: "<html>proxy</html>"}},
	} {
		t.Run(name, func(t *testing.T) {
			fake := c.fake
			srv := httptest.NewServer(&fake)
			defer srv.Close()
			settings := map[string]any{"url": srv.URL + "/", "username": c.user, "password": "pw", "local_folder": "/srv/dl"}
			mod := moduleOf(settings)
			g := graphOf(t, settings)
			compare := func(what string, want, got outcome) {
				t.Helper()
				wb, _ := json.Marshal(want)
				gb, _ := json.Marshal(got)
				if string(wb) != string(gb) {
					t.Errorf("%s:\n the module %s\n the graph  %s", what, wb, gb)
				}
			}
			for _, h := range []string{hashDownloading, hashFinished, hashChecking, hashBroken, hashUnknown} {
				st, err := mod.Status(context.Background(), h)
				out, gerr := g.Call(context.Background(), transfer.MethodStatus, mustJSON(map[string]string{"ref": h}))
				compare("status "+h[:4], ofModule(st, err), ofGraph(t, out, gerr))
			}
			for _, m := range []string{"magnet:?xt=urn:btih:" + hashFinished, "magnet:?xt=urn:btih:" + strings.ToUpper(hashDownloading) + "&dn=Film",
				"magnet:?xt=urn:btih:EERREERREERREERREERREERREERREERR", "magnet:?dn=no-hash"} {
				st, err := mod.Add(context.Background(), m)
				out, gerr := g.Call(context.Background(), transfer.MethodAdd, mustJSON(map[string]string{"magnet": m}))
				want, got := ofModule(st, err), ofGraph(t, out, gerr)
				// The two say a magnet without a hash in their own words.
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
