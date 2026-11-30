package livetv

import (
	"context"
	"encoding/json"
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
	"protoflix/server/internal/blueprint/engine"
	"protoflix/server/internal/blueprint/examples"
	"protoflix/server/internal/livetv/freebox"
	"protoflix/server/internal/modules/protocol"
)

// The Freebox, redone as a graph (examples.Freebox): on the same box, the same
// channels as the line-up built in; paired on the module's page, the same
// recordings, opened by the server in a session the graph signed in.

type bouquetBox struct {
	t   *testing.T
	srv *httptest.Server

	mu      sync.Mutex
	status  string
	session string
	signins int
	ranges  []string
}

func (f *bouquetBox) host() string { return strings.TrimPrefix(f.srv.URL, "http://") }

func (f *bouquetBox) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ok := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": v}) }
	no := func(code string) {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error_code": code, "msg": "non"})
	}
	h := f.host()
	stream := func(service, q, host string) map[string]any {
		return map[string]any{"rtsp": "rtsp://" + host + "/fbxtv_pub/stream?namespace=1&service=" + service + "&flavour=" + q, "quality": strings.ToUpper(q)}
	}
	signed := func() bool { return f.session != "" && r.Header.Get("X-Fbx-App-Auth") == f.session }
	switch r.URL.Path {
	case "/api_version":
		_ = json.NewEncoder(w).Encode(freebox.Info{UID: "u1", APIVersion: "8.2", APIBaseURL: "/api/", DeviceType: "FreeboxServer7,1"})
	case "/api/v8/tv/bouquets/freeboxtv/channels/":
		ok([]map[string]any{
			{"number": 2, "sub_number": 0, "uuid": "uuid-webtv-201", "pub_service": true, "available": true, "streams": []any{stream("201", "sd", h), stream("201", "hd", h), stream("201", "ld", "mafreebox.freebox.fr")}},
			{"number": 3, "sub_number": 4, "uuid": "uuid-webtv-302", "pub_service": true, "available": true, "streams": []any{stream("302", "hd", h)}},
			{"number": 3, "sub_number": 0, "uuid": "uuid-webtv-301", "pub_service": true, "available": true, "streams": []any{stream("301", "hd", h)}},
			{"number": 5, "sub_number": 0, "uuid": "uuid-webtv-500", "pub_service": true, "available": true, "streams": []any{stream("500", "hd", "elsewhere.example")}},
			{"number": 6, "sub_number": 0, "uuid": "uuid-webtv-600", "pub_service": false, "available": true, "streams": []any{}},
			{"number": 7, "sub_number": 0, "uuid": "uuid-webtv-700", "pub_service": true, "available": false, "streams": []any{stream("700", "hd", h)}},
			{"number": 8, "sub_number": 0, "uuid": "uuid-webtv-800", "pub_service": true, "available": true, "streams": []any{stream("800", "", h)}},
		})
	case "/api/v8/tv/channels/":
		ok(map[string]any{
			"uuid-webtv-201": map[string]any{"uuid": "uuid-webtv-201", "name": "France 2", "logo_url": "/api/v8/tv/img/channels/logos68x60/uuid-webtv-201.png"},
			"uuid-webtv-301": map[string]any{"uuid": "uuid-webtv-301", "name": "France 3"},
			"uuid-webtv-302": map[string]any{"uuid": "uuid-webtv-302", "name": "France 3 Régions"},
			"uuid-webtv-500": map[string]any{"name": "Ailleurs"},
			"uuid-webtv-600": map[string]any{"name": "Pas en multiposte"},
			"uuid-webtv-700": map[string]any{"name": "Hors abonnement"},
			"uuid-webtv-800": map[string]any{"name": " Arte "},
		})
	case "/api/v8/login/authorize/":
		ok(map[string]any{"app_token": "app-token", "track_id": 7})
	case "/api/v8/login/authorize/7":
		ok(map[string]any{"status": f.status})
	case "/api/v8/login/":
		ok(map[string]any{"challenge": "chal-" + time.Now().Format("150405.000000")})
	case "/api/v8/login/session/":
		var in struct{ AppID, Password string }
		_ = json.NewDecoder(r.Body).Decode(&struct {
			AppID    *string `json:"app_id"`
			Password *string `json:"password"`
		}{&in.AppID, &in.Password})
		if f.status != freebox.StatusGranted || len(in.Password) != 40 {
			no("invalid_token")
			return
		}
		f.signins++
		f.session = "session-" + in.Password[:8]
		ok(map[string]any{"session_token": f.session, "permissions": map[string]bool{"pvr": true}})
	case "/api/v8/pvr/finished/":
		if !signed() {
			no("auth_required")
			return
		}
		ok([]map[string]any{{"id": 3, "name": "Journal", "subname": "de 20 h", "channel_name": "France 2", "start": 1700000000, "end": 1700001800, "byte_size": 12, "state": "finished", "path": "L0Rpc3F1ZS9FbnJlZ2lzdHJlbWVudHMvSm91cm5hbC50cw=="}})
	case "/api/v8/dl/L0Rpc3F1ZS9FbnJlZ2lzdHJlbWVudHMvSm91cm5hbC50cw==":
		if !signed() {
			no("auth_required")
			return
		}
		f.ranges = append(f.ranges, r.Header.Get("Range"))
		w.Header().Set("Content-Type", "text/html") // whatever the box says, the server serves a stream
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.WriteString(w, "TS-BYTES")
	default:
		http.NotFound(w, r)
	}
}

type sealedFetchHost struct {
	fetchHost
	*engine.LocalSealer
}

func TestTheFreeboxGraphDoesWhatTheFreeboxDoes(t *testing.T) {
	box := &bouquetBox{t: t, status: freebox.StatusPending}
	box.srv = httptest.NewServer(http.HandlerFunc(box.serve))
	defer box.srv.Close()
	ctx := context.Background()

	// The line-up built in.
	c, err := freebox.New(freebox.Options{Host: box.host(), AppID: AppID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Discover(ctx); err != nil {
		t.Fatal(err)
	}
	bq, err := c.Bouquet(ctx)
	if err != nil {
		t.Fatal(err)
	}
	names, err := c.TVChannels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A real box has no port: its name alone, as the line-up compares it.
	want, _ := freebox.Lineup(bq, names, strings.Split(c.Host(), ":")[0])

	// The graph, for a module source.
	manifest, graph, _, ok := examples.Starter("tv-freebox")
	if !ok {
		t.Fatal("no example tv-freebox")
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
	dir := t.TempDir()
	host := &sealedFetchHost{LocalSealer: engine.NewLocalSealer()}
	eng := engine.New(prog, engine.Options{Host: host, Dir: dir})
	eng.SetSettings(map[string]any{"box": box.srv.URL + "/", "recordings": true, "guide": "https://guide.example/tv.xml"})
	call := func(ctx context.Context, method string, params, result any) error {
		b, _ := json.Marshal(params)
		out, err := eng.Call(ctx, method, b)
		if err != nil {
			return err
		}
		b, _ = json.Marshal(out)
		return json.Unmarshal(b, result)
	}
	e := newEnv(t)
	e.svc.attachModule(ctx, "x.tv_freebox", "Freebox (TV)", call, true, true)
	waitFor(t, func() bool {
		chs, _ := e.svc.Channels(ctx, viewer)
		return len(chs) == 3
	})
	got, err := e.svc.fetchModule(ctx, Source{Kind: KindM3U, URL: "module:x.tv_freebox"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Entries) != len(want) || got.GuideURL != "https://guide.example/tv.xml" {
		t.Fatalf("the module %+v\nbuilt in %+v", got, want)
	}
	for i, w := range want {
		g := got.Entries[i]
		if g.Number != w.Number || g.Name != w.Name || len(g.Variants) != len(w.Variants) {
			t.Fatalf("channel %d: the module %+v, built in %+v", i, g, w)
		}
		for j := range w.Variants {
			if g.Variants[j].Quality != w.Variants[j].Quality || g.Variants[j].URL != w.Variants[j].URL {
				t.Errorf("channel %d variant %d: the module %+v, built in %+v", i, j, g.Variants[j], w.Variants[j])
			}
		}
	}
	if got.Entries[0].Logo != box.srv.URL+"/api/v8/tv/img/channels/logos68x60/uuid-webtv-201.png" {
		t.Errorf("logo %q", got.Entries[0].Logo)
	}

	// Not paired: no recordings, and the page says so.
	render := func() string {
		out, err := eng.Render(ctx, protocol.SurfaceRequest{Surface: "pairing", Audience: "admin", Locale: "fr", Subject: "Zm9vYmFyYmF6cXV4"})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(out)
		return string(b)
	}
	act := func(action string) map[string]any {
		out, err := eng.Action(ctx, protocol.SurfaceActionRequest{Surface: "pairing", Action: action, Audience: "admin", Locale: "fr", Subject: "Zm9vYmFyYmF6cXV4"})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if !strings.Contains(render(), "pas encore associée") {
		t.Fatalf("page: %s", render())
	}
	var a struct {
		Recordings []recordingAnswer `json:"recordings"`
	}
	if err := call(ctx, MethodRecordings, struct{}{}, &a); err == nil {
		t.Fatal("recordings without pairing")
	}
	// Paired: asked, waiting, granted.
	act("pair")
	if !strings.Contains(render(), "Validez la demande") {
		t.Fatalf("page: %s", render())
	}
	if out := act("check_pairing"); !strings.Contains(fmtJSON(out), "attend encore") {
		t.Fatalf("pending: %v", out)
	}
	box.mu.Lock()
	box.status = freebox.StatusGranted
	box.mu.Unlock()
	act("check_pairing")
	if !strings.Contains(render(), "est associée") {
		t.Fatalf("page: %s", render())
	}
	// The token is sealed in the module's folder: never in clear.
	assertNotOnDisk(t, dir, "app-token")

	// The recordings, as the box lists them, then one opened by the server.
	recs, err := e.svc.Recordings(ctx, viewer)
	if err != nil || len(recs) != 1 {
		t.Fatalf("recordings %+v %v", recs, err)
	}
	r := recs[0]
	if r.Title != "Journal" || r.Subtitle != "de 20 h" || r.Channel != "France 2" || !r.Start.Equal(time.Unix(1700000000, 0)) || !r.End.Equal(time.Unix(1700001800, 0)) || r.Size != 12 {
		t.Fatalf("recording %+v", r)
	}
	f, err := e.svc.OpenRecording(ctx, viewer, r.ID, "bytes=0-")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(f.Body)
	f.Body.Close()
	if string(body) != "TS-BYTES" || f.Status != http.StatusPartialContent || f.Header.Get("Content-Type") != "video/mp2t" {
		t.Fatalf("opened %q %d %v", body, f.Status, f.Header)
	}
	box.mu.Lock()
	if len(box.ranges) != 1 || box.ranges[0] != "bytes=0-" {
		t.Errorf("ranges %v", box.ranges)
	}
	// An expired session: signed in again, once.
	box.session = "another"
	signins := box.signins
	box.mu.Unlock()
	if recs, err := e.svc.Recordings(ctx, viewer); err != nil || len(recs) != 1 {
		t.Fatalf("after expiry %+v %v", recs, err)
	}
	box.mu.Lock()
	if box.signins != signins+1 {
		t.Errorf("signed in %d times again", box.signins-signins)
	}
	box.mu.Unlock()
	// Revoked on the box: the token is forgotten, the page asks again.
	box.mu.Lock()
	box.status, box.session = freebox.StatusUnknown, ""
	box.mu.Unlock()
	if err := call(ctx, MethodRecordings, struct{}{}, &a); err == nil {
		t.Fatal("recordings with a revoked token")
	}
	if !strings.Contains(render(), "pas encore associée") {
		t.Fatalf("page after revocation: %s", render())
	}
	if _, err := e.svc.OpenRecording(ctx, viewer, r.ID, ""); err == nil {
		t.Fatalf("opened after revocation: %v", err)
	}
}

func fmtJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func assertNotOnDisk(t *testing.T, dir, secret string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if b, _ := os.ReadFile(p); strings.Contains(string(b), secret) {
			t.Errorf("%s holds %q in clear", p, secret)
		}
		return nil
	})
}

// A module's streams and recordings may be on the local network when allowed,
// never on the cloud's metadata; a playlist the administrator added keeps its
// own rule.
func TestAModulesStreamsNeverReachTheMetadata(t *testing.T) {
	ctx := context.Background()
	mod := Source{Kind: KindM3U, URL: "module:x.tv", AllowLocal: true}
	for _, u := range []string{"rtsp://169.254.169.254/x", "http://169.254.169.254/latest/meta-data", "http://[fe80::1]/x"} {
		if err := streamAllowed(ctx, mod, u); err == nil {
			t.Errorf("%s allowed", u)
		}
	}
	for _, u := range []string{"rtsp://192.168.1.254/fbxtv_pub/stream", "http://10.0.0.2:8080/x.ts"} {
		if err := streamAllowed(ctx, mod, u); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	mod.AllowLocal = false
	if err := streamAllowed(ctx, mod, "rtsp://192.168.1.254/x"); err == nil {
		t.Error("the local network without the administrator's word")
	}
	for _, u := range []string{"rtsp://user:pw@box.example/x", "udp://239.0.0.1:1234", "file:///etc/passwd", "rtsp:///x"} {
		if moduleStream(u) {
			t.Errorf("%s accepted", u)
		}
	}
}
