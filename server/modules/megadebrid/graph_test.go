package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/engine"
	"protoflix/server/internal/blueprint/examples"
	"protoflix/server/internal/debrid"
	"protoflix/server/internal/debrid/megadebrid"
	"protoflix/server/internal/debrid/remote"
	"protoflix/server/internal/modules/protocol"
)

// The same service, redone as a graph (examples.MegaDebrid): against the same
// Mega-Debrid, it links the same accounts, unlocks the same links, follows the
// same torrents and refuses with the same codes and words.

var (
	future = strconv.FormatInt(time.Now().Add(30*24*time.Hour).Unix(), 10)
	past   = strconv.FormatInt(time.Now().Add(-24*time.Hour).Unix(), 10)
)

func fakeMegaDebrid(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	_ = r.ParseForm()
	say := func(s string) { io.WriteString(w, s) }
	tokenOK := q.Get("token") == "T1"
	switch q.Get("action") {
	case "connectUser":
		switch login := q.Get("login"); {
		case login == "me" && q.Get("password") == "p w&=":
			say(`{"response_code":"ok","token":"T1","vip_end":"` + future + `","email":"me@example.org"}`)
		case login == "old":
			say(`{"response_code":"ok","token":"T2","vip_end":` + past + `}`)
		case login == "free":
			say(`{"response_code":"ok","token":"T3","vip_end":0}`)
		case login == "notoken":
			say(`{"response_code":"ok","vip_end":"0"}`)
		case login == "busy":
			w.WriteHeader(http.StatusServiceUnavailable)
		case login == "garbled":
			say(`<html>maintenance</html>`)
		default:
			say(`{"response_code":"UNKNOWN_USER","response_text":"Bad login or password"}`)
		}
	case "getLink":
		if !tokenOK {
			say(`{"response_code":"TOKEN_ERROR","response_text":"Token error"}`)
			return
		}
		switch r.PostForm.Get("link") {
		case "https://host.example/ok?a=1&b=2":
			say(`{"response_code":"ok","debridLink":" \"https://dl.example/f.mkv\" "}`)
		case "https://host.example/nolink":
			say(`{"response_code":"ok","debridLink":"ftp://dl.example/f"}`)
		case "https://host.example/vip":
			say(`{"response_code":"VIP_ONLY","response_text":"You need a premium account"}`)
		default:
			say(`{"response_code":"HOST_DOWN","response_text":"   "}`)
		}
	case "uploadTorrent":
		if !tokenOK {
			say(`{"response_code":"TOKEN_ERROR","response_text":"Token error"}`)
			return
		}
		if strings.Contains(r.PostForm.Get("magnet"), "dup") {
			say(`{"response_code":"ok","newTorrent":{"name":"","size":"0","hash":""}}`)
			return
		}
		say(`{"response_code":"ok","newTorrent":{"name":"Film","size":"1234567","hash":"abc"}}`)
	case "getTorrent":
		if !tokenOK {
			say(`{"response_code":"TOKEN_ERROR","response_text":"Token error"}`)
			return
		}
		switch r.PostForm.Get("hash") {
		case "abc":
			say(`{"response_code":"ok","status":{"name":"Film","size":"1234567","status":"downloading","progress":"55.5","speed":100,"peers":"3","ub_link":""}}`)
		case "done":
			say(`{"response_code":"ok","status":{"name":"Film","size":1234567,"progress":100,"speed":0,"peers":0,"ub_link":" https://dl.example/film.mkv "}}`)
		case "frac":
			say(`{"response_code":"ok","status":{"name":"Film","size":10,"progress":0.4,"speed":"7","peers":1}}`)
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}
}

func web(ctx context.Context, method, rawURL string, headers map[string][]string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	for k, vs := range headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, errors.New("unreachable")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, nil
}

// graphHost sends the graph's requests for www.mega-debrid.eu to the fake service.
type graphHost struct{ base string }

func (h graphHost) Fetch(ctx context.Context, method, rawURL string, headers map[string][]string, body []byte) (engine.Response, error) {
	rawURL = strings.Replace(rawURL, "https://"+megadebrid.Host+"/api.php", h.base+"/api.php", 1)
	status, b, err := web(ctx, method, rawURL, headers, body)
	return engine.Response{Status: status, Body: b}, err
}

func (graphHost) Log(string, string) {}

func graphOf(t *testing.T, base string) *engine.Engine {
	t.Helper()
	manifest, graph, _, ok := examples.Starter("debrid-megadebrid")
	if !ok {
		t.Fatal("no example debrid-megadebrid")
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
	return engine.New(prog, engine.Options{Host: graphHost{base}, Dir: t.TempDir()})
}

func moduleOf(base string) *megadebrid.Client {
	c := megadebrid.New(func(ctx context.Context, rawURL string, form url.Values) (int, []byte, error) {
		method, headers, body := "GET", map[string][]string(nil), []byte(nil)
		if form != nil {
			method = "POST"
			headers = map[string][]string{"Content-Type": {"application/x-www-form-urlencoded"}}
			body = []byte(form.Encode())
		}
		return web(ctx, method, rawURL, headers, body)
	})
	c.Base = base + "/api.php"
	c.MinInterval = 0
	return c
}

// Both sides seen as the server sees them: through remote.Handle for the module
// in Go, through the engine for the graph; a refusal by its code and words.
func handled(out any, err error) string {
	if err != nil {
		var pe *protocol.Error
		if errors.As(err, &pe) {
			return "refusal " + pe.Code + ": " + pe.Message
		}
		return "error " + err.Error()
	}
	b, _ := json.Marshal(out)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	// The engine writes every pin it was given; the module in Go leaves empty ones out.
	for k, v := range m {
		if v == "" || v == float64(0) || v == nil {
			delete(m, k)
		}
	}
	b, _ = json.Marshal(m)
	return string(b)
}

func TestTheGraphDebridsAsTheModule(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(fakeMegaDebrid))
	defer srv.Close()
	var mod debrid.Provider = moduleOf(srv.URL)
	g := graphOf(t, srv.URL)
	for _, c := range []struct {
		method string
		params map[string]string
	}{
		{remote.MethodConnect, map[string]string{"login": "me", "password": "p w&="}},
		{remote.MethodConnect, map[string]string{"login": "me", "password": "wrong"}},
		{remote.MethodConnect, map[string]string{"login": "old", "password": "x"}},
		{remote.MethodConnect, map[string]string{"login": "free", "password": "x"}},
		{remote.MethodConnect, map[string]string{"login": "notoken", "password": "x"}},
		{remote.MethodConnect, map[string]string{"login": "busy", "password": "x"}},
		{remote.MethodConnect, map[string]string{"login": "garbled", "password": "x"}},
		{remote.MethodUnlock, map[string]string{"token": "T1", "link": "https://host.example/ok?a=1&b=2"}},
		{remote.MethodUnlock, map[string]string{"token": "T1", "link": "https://host.example/nolink"}},
		{remote.MethodUnlock, map[string]string{"token": "T1", "link": "https://host.example/vip"}},
		{remote.MethodUnlock, map[string]string{"token": "T1", "link": "https://host.example/down"}},
		{remote.MethodUnlock, map[string]string{"token": "old", "link": "https://host.example/ok?a=1&b=2"}},
		{remote.MethodSubmit, map[string]string{"token": "T1", "magnet": "magnet:?xt=urn:btih:abc&dn=Film"}},
		{remote.MethodSubmit, map[string]string{"token": "T1", "magnet": "magnet:?xt=urn:btih:dup"}},
		{remote.MethodSubmit, map[string]string{"token": "T9", "magnet": "magnet:?xt=urn:btih:abc"}},
		{remote.MethodTorrent, map[string]string{"token": "T1", "ref": "abc"}},
		{remote.MethodTorrent, map[string]string{"token": "T1", "ref": "done"}},
		{remote.MethodTorrent, map[string]string{"token": "T1", "ref": "frac"}},
		{remote.MethodTorrent, map[string]string{"token": "T1", "ref": "gone"}},
	} {
		params, _ := json.Marshal(c.params)
		want := handled(remote.Handle(context.Background(), mod, c.method, params))
		got := handled(g.Call(context.Background(), c.method, params))
		if c.method == remote.MethodConnect && strings.HasPrefix(want, "{") {
			// premium_until: the same second, written the same way by the server.
			want, got = premium(t, want), premium(t, got)
		}
		if want != got {
			t.Errorf("%s %v:\n the module %s\n the graph  %s", c.method, c.params, want, got)
		}
	}
}

// premium reads premium_until as a time, whatever its writing.
func premium(t *testing.T, s string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	if p, ok := m["premium_until"].(string); ok {
		at, err := time.Parse(time.RFC3339, p)
		if err != nil {
			t.Fatalf("premium_until %q: %v", p, err)
		}
		m["premium_until"] = at.Unix()
	}
	b, _ := json.Marshal(m)
	return string(b)
}
