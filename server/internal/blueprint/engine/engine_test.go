package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/build"
	"protoflix/server/internal/blueprint/examples"
	"protoflix/server/internal/modules/protocol"
)

// fakeHost answers requests with an HTTP client, as the server's broker would,
// and keeps the log.
type fakeHost struct {
	mu       sync.Mutex
	logs     []string
	requests []*http.Request
	bodies   []string
}

func (h *fakeHost) Fetch(ctx context.Context, method, url string, headers map[string][]string, body []byte) (Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(string(body)))
	if err != nil {
		return Response{}, err
	}
	req.Header = headers
	h.mu.Lock()
	h.requests = append(h.requests, req)
	h.bodies = append(h.bodies, string(body))
	h.mu.Unlock()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Response{}, errors.New("unreachable")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return Response{Status: resp.StatusCode, Headers: resp.Header, Body: b}, nil
}

func (h *fakeHost) Log(level, msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.logs = append(h.logs, level+": "+msg)
}

var subject = "Zm9vYmFyYmF6cXV4"

func compile(t *testing.T, b *build.B, env blueprint.Env) *blueprint.Program {
	t.Helper()
	g, err := blueprint.ParseBytes(b.JSON())
	if err != nil {
		t.Fatal(err)
	}
	p, err := blueprint.Check(g, env)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

var pageEnv = blueprint.Env{Surfaces: map[string]string{"page": "nav"}, Settings: map[string]string{"key": "secret", "url": "text"}}

func render(t *testing.T, e *Engine) (map[string]any, error) {
	t.Helper()
	return e.Render(context.Background(), protocol.SurfaceRequest{Surface: "page", Subject: subject, Locale: "fr"})
}

// A page whose blocks come from blocks: the graph built by body.
func pageGraph(body func(b *build.B)) *build.B {
	b := build.New()
	b.N("ev", "event.surface_render", M{"surface": "page"}, nil)
	body(b)
	return b
}

const feed = `<?xml version="1.0" encoding="ISO-8859-1"?>
<rss version="2.0"><channel><title>Les nouvelles</title>
<item><title>Premier &amp; seul</title><link>https://example.org/1</link><description>&lt;p&gt;Un caf` + "\xe9" + ` &lt;b&gt;chaud&lt;/b&gt;&lt;/p&gt;</description>
<pubDate>Sun, 08 Nov 2026 10:00:00 +0000</pubDate><guid>a1</guid></item>
<item><title>Second</title><link>https://example.org/2</link><guid>a2</guid></item>
<item><title>Trois</title><guid>a3</guid></item>
</channel></rss>`

// The described RSS module, against a fake feed: the row, the page and the
// check, made only of cards (ADR 0038, lot 4).
func TestRSSAgainstAFakeServer(t *testing.T) {
	status := http.StatusOK
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path != "/feed.xml" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, feed)
	}))
	defer srv.Close()
	manifest, err := os.ReadFile("../../../../api/blueprints/examples/rss-accueil/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := examples.Program(manifest, examples.RSS())
	if err != nil {
		t.Fatal(err)
	}
	if p.Analysis.ConfiguredSetting != "feed_url" || len(p.Analysis.Hosts) != 0 {
		t.Fatalf("analysis %+v", p.Analysis)
	}
	h := &fakeHost{}
	e := New(p, Options{Host: h, Dir: t.TempDir()})
	ctx := context.Background()
	if c := e.Check(ctx); c.State != protocol.CheckSetup {
		t.Fatalf("no address: %+v", c)
	}
	if err := e.Configure(ctx, map[string]any{"feed_url": srv.URL + "/feed.xml", "count": 2.0}); err != nil {
		t.Fatal(err)
	}
	if c := e.Check(ctx); c.State != protocol.CheckOK {
		t.Fatalf("check: %+v", c)
	}
	row, err := e.Render(ctx, protocol.SurfaceRequest{Surface: "row", Subject: subject, Locale: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	cards := row["blocks"].([]any)[0].(map[string]any)
	items := cards["items"].([]any)
	if cards["type"] != "cards" || cards["shape"] != "wide" || len(items) != 2 {
		t.Fatalf("row %v", row)
	}
	first := items[0].(map[string]any)
	if first["title"] != "Premier & seul" || first["subtitle"] != "2026-11-08" || first["id"] != "a1" {
		t.Errorf("first %v", first)
	}
	if second := items[1].(map[string]any); second["subtitle"] != "Les nouvelles" {
		t.Errorf("an article without date shows the feed: %v", second)
	}
	page, err := e.Render(ctx, protocol.SurfaceRequest{Surface: "page", Subject: subject, Locale: "en"})
	if err != nil {
		t.Fatal(err)
	}
	if page["title"] != "Les nouvelles" {
		t.Errorf("page %v", page)
	}
	list := page["blocks"].([]any)[1].(map[string]any)["items"].([]any)
	if d := list[0].(map[string]any)["detail"]; d != "Un café chaud" {
		t.Errorf("summary %q", d)
	}
	if a, err := e.Action(ctx, protocol.SurfaceActionRequest{SurfaceRequest: protocol.SurfaceRequest{Surface: "page", Subject: subject},
		Action: "reload"}); err != nil || a["type"] != "refresh" {
		t.Errorf("reload %v %v", a, err)
	}
	if got := h.requests[0].Header.Get("Accept"); !strings.Contains(got, "rss") {
		t.Errorf("Accept %q", got)
	}
	// A broken feed: the row says so, the check gives the reason.
	mu.Lock()
	status = http.StatusBadGateway
	mu.Unlock()
	row, err = e.Render(ctx, protocol.SurfaceRequest{Surface: "row", Subject: subject, Locale: "fr"})
	if err != nil || row["blocks"].([]any)[0].(map[string]any)["type"] != "notice" {
		t.Fatalf("broken row %v %v", row, err)
	}
	if c := e.Check(ctx); c.State != protocol.CheckError || !strings.Contains(c.Message, "502") {
		t.Errorf("broken check %+v", c)
	}
}

// The holes of an address are escaped: a value cannot change the host or the
// path's shape. A secret goes in a header, never in the address.
func TestRequestAddress(t *testing.T) {
	h := &fakeHost{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `{"ok":true}`) }))
	defer srv.Close()
	b := pageGraph(func(b *build.B) {
		b.N("key", "settings.get", M{"key": "key"}, nil)
		b.N("auth", "secret.format", M{"template": "Bearer {k}"}, M{"k": "←key.value"})
		b.N("get", "http.request", M{"method": "POST", "setting": "url", "path": "/a/{id}?q={q}", "headers": []string{"Authorization"}},
			M{"id": "../x/y", "q": "a&b=c", "header_1": "←auth.secret", "body": `{"x":1}`})
		b.N("txt", "ui.text", nil, M{"text": "←get.body"})
		b.N("ret", "return.page", nil, M{"blocks": "←txt.blocks"})
		b.Then("ev", "get", "ret")
	})
	e := New(compile(t, b, pageEnv), Options{Host: h, Dir: t.TempDir()})
	_ = e.Configure(context.Background(), map[string]any{"url": srv.URL + "/base/", "key": "s3cret"})
	if _, err := render(t, e); err != nil {
		t.Fatal(err)
	}
	r := h.requests[0]
	if r.URL.Host != strings.TrimPrefix(srv.URL, "http://") || r.URL.EscapedPath() != "/base/a/..%2Fx%2Fy" || r.URL.Query().Get("q") != "a&b=c" {
		t.Errorf("address %s", r.URL)
	}
	if r.Header.Get("Authorization") != "Bearer s3cret" || h.bodies[0] != `{"x":1}` || strings.Contains(r.URL.String(), "s3cret") {
		t.Errorf("headers %v body %q", r.Header, h.bodies[0])
	}
	for _, l := range h.logs {
		if strings.Contains(l, "s3cret") {
			t.Errorf("log %q", l)
		}
	}
}

// A setting holding several addresses: the graph picks one of them and never
// another; a query joins the address's own; a secret parameter is escaped.
func TestChosenAddressAndSecretParameter(t *testing.T) {
	h := &fakeHost{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "ok") }))
	defer srv.Close()
	ask := func(address string) error {
		b := pageGraph(func(b *build.B) {
			b.N("key", "settings.get", M{"key": "key"}, nil)
			b.N("get", "http.request", M{"method": "GET", "setting": "url", "path": "?t=search&q={q}", "secret_params": []string{"apikey"}},
				M{"q": "a b", "address": address, "param_1": "←key.value"})
			b.N("txt", "ui.text", nil, M{"text": "←get.body"})
			b.N("ret", "return.page", nil, M{"blocks": "←txt.blocks"})
			b.Then("ev", "get", "ret")
		})
		e := New(compile(t, b, pageEnv), Options{Host: h, Dir: t.TempDir()})
		_ = e.Configure(context.Background(), map[string]any{"url": srv.URL + "/one/?x=1 " + srv.URL + "/two/", "key": "k&y"})
		_, err := render(t, e)
		return err
	}
	if err := ask(srv.URL + "/two/"); err != nil {
		t.Fatal(err)
	}
	r := h.requests[0]
	if r.URL.Path != "/two/" || r.URL.Query().Get("t") != "search" || r.URL.Query().Get("q") != "a b" || r.URL.Query().Get("apikey") != "k&y" {
		t.Errorf("address %s", r.URL)
	}
	if err := ask(""); err != nil {
		t.Fatal(err)
	}
	if r := h.requests[1]; r.URL.Path != "/one/" || r.URL.Query().Get("x") != "1" || r.URL.Query().Get("t") != "search" {
		t.Errorf("first address %s", r.URL)
	}
	if err := ask("https://elsewhere.example/"); err == nil || len(h.requests) != 2 {
		t.Errorf("an address the administrator did not set was asked: %v", err)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "k&y") || strings.Contains(l, "k%26y") {
			t.Errorf("log %q", l)
		}
	}
}

// Graphs that would run too long or too large are stopped by the budget, and the
// stop cannot be caught.
func TestBudgets(t *testing.T) {
	cases := map[string]func(b *build.B){
		// A disguised loop: each card reads the one before twice, 2^30 computations.
		"diamond": func(b *build.B) {
			prev := "n0"
			b.N(prev, "number.math", M{"op": "add"}, M{"a": 1, "b": 1})
			for i := 1; i <= 30; i++ {
				id := fmt.Sprintf("d%d", i)
				b.N(id, "number.math", M{"op": "add"}, M{"a": "←" + prev + ".result", "b": "←" + prev + ".result"})
				prev = id
			}
			b.N("t", "number.format", M{"style": "plain"}, M{"number": "←" + prev + ".result"})
			b.N("txt", "ui.text", nil, M{"text": "←t.text"})
		},
		// A list that doubles: more memory than allowed.
		"doubling": func(b *build.B) {
			b.N("l0", "text.split", nil, M{"text": strings.Repeat("x,", 1000), "separator": ","})
			prev := "l0.list"
			for i := 1; i <= 20; i++ {
				id := fmt.Sprintf("c%d", i)
				b.N(id, "list.concat", M{"type": "text"}, M{"a": "←" + prev, "b": "←" + prev})
				prev = id + ".list"
			}
			b.N("n", "list.count", nil, M{"list": "←" + prev})
			b.N("t", "number.format", M{"style": "plain"}, M{"number": "←n.count"})
			b.N("txt", "ui.text", nil, M{"text": "←t.text"})
		},
		// Loops in loops: 10 000 × 10 000.
		"nested loops": func(b *build.B) {
			b.N("l", "text.split", nil, M{"text": strings.Repeat("x,", 5000), "separator": ","})
			b.N("outer", "flow.for_each", nil, M{"list": "←l.list"})
			b.N("inner", "flow.for_each", nil, M{"list": "←l.list"})
			b.N("log", "log.write", M{"level": "debug"}, M{"message": "←inner.item"})
			b.N("txt", "ui.text", nil, M{"text": "x"})
		},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			b := pageGraph(func(b *build.B) {
				body(b)
				b.N("try", "flow.try", nil, nil)
				b.N("ret", "return.page", nil, M{"blocks": "←txt.blocks"})
				b.N("caught", "return.page", nil, M{"blocks": "←txt.blocks"})
				if name == "nested loops" {
					b.Then("ev", "try.body", "outer.body", "inner.body", "log")
				} else {
					b.Then("ev", "try.body", "ret")
				}
				b.Then("try.catch", "caught")
			})
			e := New(compile(t, b, pageEnv), Options{Host: &fakeHost{}, Dir: t.TempDir()})
			start := time.Now()
			_, err := render(t, e)
			if err == nil || !protocol.IsCode(err, protocol.CodeUnavailable) {
				t.Fatalf("not stopped: %v", err)
			}
			if time.Since(start) > 3*time.Second {
				t.Errorf("stopped after %v", time.Since(start))
			}
			t.Log(err)
		})
	}
}

// Twenty requests at most in one run.
func TestRequestBudget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	b := pageGraph(func(b *build.B) {
		b.N("l", "text.split", nil, M{"text": strings.Repeat("x,", 30), "separator": ","})
		b.N("each", "flow.for_each", nil, M{"list": "←l.list"})
		b.N("get", "http.request", M{"method": "GET", "setting": "url"}, nil)
		b.N("txt", "ui.text", nil, M{"text": "x"})
		b.N("ret", "return.page", nil, M{"blocks": "←txt.blocks"})
		b.Then("ev", "each.body", "get")
		b.Then("each.done", "ret")
	})
	h := &fakeHost{}
	e := New(compile(t, b, pageEnv), Options{Host: h, Dir: t.TempDir()})
	_ = e.Configure(context.Background(), map[string]any{"url": srv.URL})
	if _, err := render(t, e); err == nil || len(h.requests) != 20 {
		t.Fatalf("%d requests, %v", len(h.requests), err)
	}
}

// What a run keeps is written only if it succeeds, within a quota.
func TestKeptValues(t *testing.T) {
	env := blueprint.Env{Surfaces: map[string]string{"page": "nav"}}
	mk := func(fail bool, size int) *build.B {
		b := pageGraph(func(b *build.B) {
			b.N("old", "store.get", M{"scope": "subject", "type": "number"}, M{"key": "n"})
			b.N("plus", "number.math", M{"op": "add"}, M{"a": "←old.value", "b": 1})
			b.N("set", "store.set", M{"scope": "subject"}, M{"key": "n", "value": "←plus.result"})
			b.N("big", "text.repeat", nil, M{"text": strings.Repeat("x", 1000), "count": size})
			b.N("setbig", "store.set", M{"scope": "module"}, M{"key": "big", "value": "←big.text"})
			b.N("t", "number.format", M{"style": "integer"}, M{"number": "←old.value"}) // read again: the value kept by this run
			b.N("txt", "ui.text", nil, M{"text": "←t.text"})
			b.N("ret", "return.page", nil, M{"blocks": "←txt.blocks"})
			if fail {
				b.N("boom", "flow.fail", nil, M{"message": "non"})
				b.Then("ev", "set", "boom")
			} else {
				b.Then("ev", "set", "setbig", "ret")
			}
		})
		return b
	}
	dir := t.TempDir()
	ok := New(compile(t, mk(false, 1), env), Options{Host: &fakeHost{}, Dir: dir})
	for want := 1; want <= 2; want++ {
		page, err := render(t, ok)
		if err != nil {
			t.Fatal(err)
		}
		if got := page["blocks"].([]any)[0].(map[string]any)["text"]; got != fmt.Sprint(want) {
			t.Fatalf("run %d: %v", want, got)
		}
	}
	if _, err := render(t, New(compile(t, mk(true, 1), env), Options{Host: &fakeHost{}, Dir: dir})); err == nil {
		t.Fatal("no failure")
	}
	if _, err := render(t, New(compile(t, mk(false, 1000), env), Options{Host: &fakeHost{}, Dir: dir, ModuleBytes: 64 << 10})); err == nil {
		t.Fatal("over the quota")
	}
	page, _ := render(t, ok)
	if got := page["blocks"].([]any)[0].(map[string]any)["text"]; got != "3" {
		t.Errorf("a failed run changed what was kept: %v", got)
	}
	// Another person starts from nothing.
	other, err := ok.Render(context.Background(), protocol.SurfaceRequest{Surface: "page", Subject: "YW5vdGhlcnBlcnNvbg"})
	if err != nil || other["blocks"].([]any)[0].(map[string]any)["text"] != "1" {
		t.Errorf("another person: %v %v", other, err)
	}
	// A pseudonym never makes a path.
	if _, err := ok.Render(context.Background(), protocol.SurfaceRequest{Surface: "page", Subject: "../../etc"}); err == nil {
		t.Error("bad subject accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "blueprint", "subjects", subject+".json")); err != nil {
		t.Error(err)
	}
}

// A run that takes too long stops at its time limit.
func TestTimeLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(5 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	b := pageGraph(func(b *build.B) {
		b.N("get", "http.request", M{"method": "GET", "setting": "url"}, nil)
		b.N("txt", "ui.text", nil, M{"text": "x"})
		b.N("ret", "return.page", nil, M{"blocks": "←txt.blocks"})
		b.Then("ev", "get", "ret")
	})
	lim := DefaultLimits
	lim.Render = 200 * time.Millisecond
	e := New(compile(t, b, pageEnv), Options{Host: &fakeHost{}, Dir: t.TempDir(), Limits: lim})
	_ = e.Configure(context.Background(), map[string]any{"url": srv.URL})
	start := time.Now()
	if _, err := render(t, e); err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
}

// A role's requests: the fields as the event's outputs, a refusal with the
// role's own code, and a session's memory kept between two requests.
func TestRoleRequests(t *testing.T) {
	b := build.New()
	b.Var("seen", "text", "session", "")
	b.N("ev_add", "event.transfer_add", nil, nil)
	b.N("before", "var.get", M{"name": "seen"}, nil)
	b.N("keep", "var.set", M{"name": "seen"}, M{"value": "←ev_add.magnet"})
	b.N("first", "value.is_empty", nil, M{"value": "←before.value"})
	b.N("if_first", "flow.if", nil, M{"condition": "←first.result"})
	b.N("again", "return.refusal", M{"kind": "unavailable"}, M{"message": "←before.value"})
	b.N("ret", "return.transfer", nil, M{"ref": "←ev_add.magnet", "ratio": 2, "size": 10, "done": true,
		"files": []any{M{"path": "a/b.mkv", "size": 10}}})
	b.Then("ev_add", "if_first.true", "keep", "ret")
	b.Then("if_first.false", "again")
	b.N("ev_status", "event.transfer_status", nil, nil)
	b.N("refused", "return.refusal", nil, M{"message": "non", "kind": "refused"})
	b.Then("ev_status", "refused")
	e := New(compile(t, b, blueprint.Env{}), Options{Host: &fakeHost{}, Dir: t.TempDir()})
	ctx := context.Background()
	out, err := e.Call(ctx, "transfer.add", json.RawMessage(`{"magnet":"m1"}`))
	if err != nil || out["ref"] != "m1" || out["ratio"] != 1.0 || out["size"] != int64(10) || out["done"] != true {
		t.Fatalf("%v %v", out, err)
	}
	if files, _ := out["files"].([]any); len(files) != 1 {
		t.Errorf("files %v", out["files"])
	}
	// The second request sees what the first kept, in memory.
	_, err = e.Call(ctx, "transfer.add", json.RawMessage(`{"magnet":"m2"}`))
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != "client_unavailable" || pe.Message != "m1" {
		t.Errorf("session: %v", err)
	}
	if _, err := e.Call(ctx, "transfer.status", json.RawMessage(`{"ref":"x"}`)); !errors.As(err, &pe) || pe.Code != "client_refused" {
		t.Errorf("refusal: %v", err)
	}
	if _, err := e.Call(ctx, "debrid.unlock", json.RawMessage(`{}`)); !errors.As(err, &pe) || pe.Code != protocol.CodeUnknown {
		t.Errorf("a role it does not take: %v", err)
	}
	// A role is taken whole: the server makes every request it brings.
	half := build.New()
	half.N("ev_add", "event.transfer_add", nil, nil)
	half.N("ret", "return.transfer", nil, M{"ref": "←ev_add.magnet"})
	half.Then("ev_add", "ret")
	g, _ := blueprint.ParseBytes(half.JSON())
	if _, err := blueprint.Check(g, blueprint.Env{}); err == nil || !strings.Contains(err.Error(), "event.transfer_status") {
		t.Errorf("half a role: %v", err)
	}
}

// The path a service gives goes after the host written out, as it is; it can
// never change the machine reached.
func TestRawPathAfterAWrittenHost(t *testing.T) {
	var asked []string
	h := hostFunc(func(rawURL string) { asked = append(asked, rawURL) })
	ask := func(path string) error {
		b := pageGraph(func(b *build.B) {
			b.N("get", "http.request", M{"method": "GET", "url": "https://files.example{+path}"}, M{"path": path})
			b.N("txt", "ui.text", nil, M{"text": "←get.body"})
			b.N("ret", "return.page", nil, M{"blocks": "←txt.blocks"})
			b.Then("ev", "get", "ret")
		})
		e := New(compile(t, b, pageEnv), Options{Host: h, Dir: t.TempDir()})
		_, err := render(t, e)
		return err
	}
	if err := ask("/download/a b"); err == nil {
		t.Error("a space went through")
	}
	for _, bad := range []string{"@evil.example/x", "//evil.example/x", "evil", `/x\y`, "/x#y"} {
		if err := ask(bad); err == nil {
			t.Errorf("%q went through", bad)
		}
	}
	if err := ask("/download/ABC/Film.srt?t=1"); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != "https://files.example/download/ABC/Film.srt?t=1" {
		t.Errorf("asked %v", asked)
	}
	// A JSON body: braces that are not holes are written as they are.
	g, _ := blueprint.ParseBytes(pageGraph(func(b *build.B) {
		b.N("body", "text.format", M{"template": `{"file_id":{n},"sub_format":"srt"}`}, M{"n": "7"})
		b.N("txt", "ui.text", nil, M{"text": "←body.text"})
		b.N("ret", "return.page", nil, M{"blocks": "←txt.blocks"})
		b.Then("ev", "ret")
	}).JSON())
	if _, err := blueprint.Check(g, pageEnv); err != nil {
		t.Errorf("a JSON template: %v", err)
	}
	g, _ = blueprint.ParseBytes(pageGraph(func(b *build.B) {
		b.N("body", "text.format", M{"template": "Bonjour {name"}, nil)
		b.N("txt", "ui.text", nil, M{"text": "←body.text"})
		b.N("ret", "return.page", nil, M{"blocks": "←txt.blocks"})
		b.Then("ev", "ret")
	}).JSON())
	if _, err := blueprint.Check(g, pageEnv); err == nil {
		t.Error("an unclosed hole was taken for text")
	}
}

type hostFunc func(rawURL string)

func (h hostFunc) Fetch(_ context.Context, _, rawURL string, _ map[string][]string, _ []byte) (Response, error) {
	h(rawURL)
	return Response{Status: 200, Body: []byte("ok")}, nil
}

func (hostFunc) Log(string, string) {}
