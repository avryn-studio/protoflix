package livetv

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/livetv/freebox"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
)

// ---------- XMLTV ----------

func TestParseXMLTVTime(t *testing.T) {
	got, err := ParseXMLTVTime("20240101120000 +0100")
	if err != nil || !got.Equal(time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %v %v", got, err)
	}
	if _, err := ParseXMLTVTime("2024"); err == nil {
		t.Fatal("short time accepted")
	}
}

func TestNormalizeName(t *testing.T) {
	for in, want := range map[string]string{"France 2 HD": "france2", "france2": "france2", "Arte": "arte", "Téva": "teva", "TF1 Séries Films": "tf1seriesfilms"} {
		if got := NormalizeName(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

// ---------- hub ----------

type fakeRunner struct {
	mu      sync.Mutex
	started int
	fail    bool
	procs   []*fakeProc
}

type fakeProc struct {
	done chan struct{}
	once sync.Once
}

func (p *fakeProc) Done() <-chan struct{} { return p.done }
func (p *fakeProc) Err() error            { return nil }
func (p *fakeProc) Stop()                 { p.once.Do(func() { close(p.done) }) }

func (r *fakeRunner) Start(_ context.Context, spec StreamSpec) (Process, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.started++
	p := &fakeProc{done: make(chan struct{})}
	r.procs = append(r.procs, p)
	if r.fail {
		p.Stop()
		return p, nil
	}
	_ = os.WriteFile(filepath.Join(spec.Dir, PlaylistName), []byte("#EXTM3U\n"), 0o600)
	_ = os.WriteFile(filepath.Join(spec.Dir, "seg0.ts"), []byte("ts"), 0o600)
	return p, nil
}

func newHub(t *testing.T, r Runner, max int) *Hub {
	h, err := NewHub(filepath.Join(t.TempDir(), "live"), r, max, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h
}

func TestHubSharesStreamsAndLimits(t *testing.T) {
	r := &fakeRunner{}
	h := newHub(t, r, 2)
	ctx := context.Background()
	for _, k := range []string{"a-hd", "a-hd", "b-hd"} {
		if err := h.Open(ctx, k, "rtsp://mafreebox.freebox.fr/x"); err != nil {
			t.Fatal(err)
		}
	}
	if r.started != 2 || h.Active() != 2 {
		t.Fatalf("started %d, active %d", r.started, h.Active())
	}
	if err := h.Open(ctx, "c-hd", "rtsp://mafreebox.freebox.fr/x"); !errors.Is(err, ErrTunerBusy) {
		t.Fatalf("third stream: %v", err)
	}
	f, err := h.File("a-hd", "seg0.ts")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	for _, bad := range []string{"../x", "index.m3u8/../../etc", "seg.ts", "SEG1.ts"} {
		if _, err := h.File("a-hd", bad); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q served: %v", bad, err)
		}
	}
}

func TestHubIdleStopFreesSlot(t *testing.T) {
	r := &fakeRunner{}
	h := newHub(t, r, 1)
	now := time.Now()
	h.now = func() time.Time { return now }
	ctx := context.Background()
	if err := h.Open(ctx, "a-hd", "rtsp://mafreebox.freebox.fr/x"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	h.reapOnce()
	if h.Active() != 0 {
		t.Fatal("idle stream not stopped")
	}
	select {
	case <-r.procs[0].done:
	default:
		t.Fatal("process not stopped")
	}
	if err := h.Open(ctx, "b-hd", "rtsp://mafreebox.freebox.fr/x"); err != nil {
		t.Fatalf("slot not freed: %v", err)
	}
}

func TestHubFailedStartFreesSlot(t *testing.T) {
	r := &fakeRunner{fail: true}
	h := newHub(t, r, 1)
	if err := h.Open(context.Background(), "a-hd", "rtsp://mafreebox.freebox.fr/x"); !errors.Is(err, ErrStreamFailed) {
		t.Fatalf("err = %v", err)
	}
	if h.Active() != 0 {
		t.Fatal("failed stream still counted")
	}
}

func TestHubCleansLeftovers(t *testing.T) {
	root := filepath.Join(t.TempDir(), "live")
	_ = os.MkdirAll(filepath.Join(root, "old"), 0o700)
	h, err := NewHub(root, &fakeRunner{}, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if _, err := os.Stat(filepath.Join(root, "old")); !os.IsNotExist(err) {
		t.Fatal("leftover stream dir kept")
	}
}

func TestFFmpegArgs(t *testing.T) {
	args, err := FFmpegArgs(StreamSpec{InputURL: "rtsp://mafreebox.freebox.fr/fbxtv_pub/stream?service=201&flavour=hd"})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"-protocol_whitelist rtsp,rtp,udp,tcp", "bwdif", "-c:v libx264", "-force_key_frames expr:gte(t,n_forced*2) -g 300", "-af aresample=rematrix_maxval=8:out_chlayout=stereo,alimiter=limit=0.891:level=false:latency=true -c:a aac", "seg%d.ts", "index.m3u8"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	if _, err := FFmpegArgs(StreamSpec{InputURL: "file:///etc/passwd"}); err == nil {
		t.Fatal("file input accepted")
	}
}

// ---------- service with a fake Freebox ----------

type fakeBox struct {
	mu       sync.Mutex
	status   string
	srv      *httptest.Server
	revoked  bool
	playlist string
	requests int
}

func newFakeBox(t *testing.T) *fakeBox {
	f := &fakeBox{status: freebox.StatusPending}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	host := strings.TrimPrefix(f.srv.URL, "http://")
	f.playlist = "#EXTM3U\n" +
		"#EXTINF:0,2 - France 2 (HD)\nrtsp://" + host + "/fbxtv_pub/stream?service=201&flavour=hd\n" +
		"#EXTINF:0,2 - France 2 (SD)\nrtsp://" + host + "/fbxtv_pub/stream?service=201&flavour=sd\n" +
		"#EXTINF:0,140 - Chaîne étrangère\nrtsp://" + host + "/fbxtv_pub/stream?service=900&flavour=sd\n"
	return f
}

func (f *fakeBox) host() string { return strings.TrimPrefix(f.srv.URL, "http://") }

func (f *fakeBox) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

func (f *fakeBox) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	ok := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": v}) }
	switch r.URL.Path {
	case "/api_version":
		_ = json.NewEncoder(w).Encode(freebox.Info{UID: "u1", APIVersion: "8.2", APIBaseURL: "/api/", DeviceType: "FreeboxServer7,1"})
	case "/api/v8/login/authorize/":
		ok(map[string]any{"app_token": "fake-token", "track_id": 1})
	case "/api/v8/login/authorize/1":
		ok(map[string]any{"status": f.status})
	case "/api/v8/login/":
		ok(map[string]any{"challenge": "c"})
	case "/api/v8/login/session/":
		if f.revoked {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error_code": "invalid_token"})
			return
		}
		ok(map[string]any{"session_token": "s", "permissions": map[string]bool{"pvr": true}})
	case "/api/v8/pvr/finished/":
		ok([]map[string]any{{"id": 3, "name": "Journal", "channel_name": "France 2", "start": 1700000000, "end": 1700001800, "path": "AAA="}})
	case "/freeboxtv/playlist.m3u":
		_, _ = io.WriteString(w, f.playlist)
	default:
		http.NotFound(w, r)
	}
}

var (
	admin  = identity.Principal{Role: identity.RoleAdmin, Network: identity.NetworkLocal, Policy: identity.Policy{LiveTVAllowed: true, RemoteAccess: true, RemoteMaxQuality: identity.QualityOriginal}}
	viewer = identity.Principal{Role: identity.RoleAdult, Network: identity.NetworkLocal, Policy: identity.Policy{LiveTVAllowed: true, RemoteAccess: true, RemoteMaxQuality: identity.QualityOriginal}}
)

type env struct {
	svc   *Service
	store *MemStore
	box   *fakeBox
	sb    *secretbox.Box
	hub   *Hub
}

func newEnv(t *testing.T) *env {
	box := newFakeBox(t)
	sb, _ := secretbox.New(bytes.Repeat([]byte{1}, 32))
	store := NewMemStore()
	hub := newHub(t, &fakeRunner{}, 2)
	svc := New(Config{
		Store: store, Box: sb, Hub: hub, BoxHost: box.host(),
		PollInterval: 10 * time.Millisecond, PairingTimeout: 5 * time.Second,
	})
	svc.setFreebox(true)
	svc.setIPTV(true)
	return &env{svc: svc, store: store, box: box, sb: sb, hub: hub}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (e *env) pair(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	st, err := e.svc.StartPairing(ctx, admin)
	if err != nil || st.State != StatePending {
		t.Fatalf("start pairing = %+v %v", st, err)
	}
	e.box.mu.Lock()
	e.box.status = freebox.StatusGranted
	e.box.mu.Unlock()
	waitFor(t, func() bool {
		st, _ := e.svc.FreeboxStatus(ctx, admin)
		return st.State == StateLinked && st.Channels > 0
	})
}

func TestPairingImportsChannels(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	st, err := e.svc.FreeboxStatus(ctx, admin)
	if err != nil || st.State != StateDetected || st.Model != "Freebox Server 7" {
		t.Fatalf("before pairing = %+v %v", st, err)
	}
	if _, err := e.svc.FreeboxStatus(ctx, viewer); !errors.Is(err, ErrForbidden) {
		t.Fatalf("viewer status: %v", err)
	}

	e.pair(t)
	st, _ = e.svc.FreeboxStatus(ctx, admin)
	if st.ChannelsAll != 2 || st.ChannelsTNT != 1 {
		t.Fatalf("status = %+v", st)
	}

	// The token is stored sealed, bound to the source row.
	src, _, _ := e.store.Freebox(ctx)
	if bytes.Contains(src.AppTokenSealed, []byte("fake-token")) {
		t.Fatal("app token stored in clear")
	}
	if tok, err := e.sb.Open(src.AppTokenSealed, tokenAD(src.ID)); err != nil || string(tok) != "fake-token" {
		t.Fatalf("sealed token = %q %v", tok, err)
	}

	chs, err := e.svc.Channels(ctx, viewer)
	if err != nil || len(chs) != 2 || chs[0].Name != "France 2" || chs[0].Quality != "hd" {
		t.Fatalf("channels = %+v %v", chs, err)
	}

	// TNT scope hides channel 140.
	tnt := ScopeTNT
	if _, err := e.svc.UpdateFreebox(ctx, admin, FreeboxUpdate{Scope: &tnt}); err != nil {
		t.Fatal(err)
	}
	chs, _ = e.svc.Channels(ctx, viewer)
	if len(chs) != 1 {
		t.Fatalf("tnt channels = %+v", chs)
	}

	// Channel IDs survive a re-import.
	before := chs[0].ID
	if _, err := e.svc.RefreshChannels(ctx, admin); err != nil {
		t.Fatal(err)
	}
	chs, _ = e.svc.Channels(ctx, viewer)
	if chs[0].ID != before {
		t.Fatal("channel id changed on refresh")
	}
}

func TestPairingDenied(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.svc.StartPairing(ctx, admin); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.StartPairing(ctx, admin); !errors.Is(err, ErrFreeboxPairingPending) {
		t.Fatalf("second pairing: %v", err)
	}
	e.box.mu.Lock()
	e.box.status = freebox.StatusDenied
	e.box.mu.Unlock()
	waitFor(t, func() bool {
		st, _ := e.svc.FreeboxStatus(ctx, admin)
		return st.State == StateDenied
	})
}

func TestWatchAndRemotePolicy(t *testing.T) {
	e := newEnv(t)
	e.pair(t)
	ctx := context.Background()
	chs, _ := e.svc.Channels(ctx, viewer)

	w, err := e.svc.Watch(ctx, viewer, chs[0].ID)
	if err != nil || w.Quality != "hd" || !strings.HasSuffix(w.Playlist, "-hd/index.m3u8") {
		t.Fatalf("watch = %+v %v", w, err)
	}
	key := chs[0].ID + "-hd"
	f, err := e.svc.StreamFile(ctx, viewer, key, PlaylistName)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()

	remote := viewer
	remote.Network = identity.NetworkRemote
	remote.Policy.RemoteMaxQuality = identity.Quality720p
	w, err = e.svc.Watch(ctx, remote, chs[0].ID)
	if err != nil || w.Quality != "sd" {
		t.Fatalf("remote watch = %+v %v", w, err)
	}
	if _, err := e.svc.StreamFile(ctx, remote, key, PlaylistName); !errors.Is(err, ErrNotFound) {
		t.Fatalf("remote got hd stream: %v", err)
	}

	remote.Policy.RemoteAccess = false
	if _, err := e.svc.Channels(ctx, remote); !errors.Is(err, ErrRemoteDenied) {
		t.Fatalf("remote denied: %v", err)
	}

	// Two streams in use (hd + sd): a third channel is refused.
	if _, err := e.svc.Watch(ctx, viewer, chs[1].ID); !errors.Is(err, ErrTunerBusy) {
		t.Fatalf("third stream: %v", err)
	}
	if _, err := e.svc.Watch(ctx, viewer, "chn_bad"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bad id: %v", err)
	}
}

func TestGuideImport(t *testing.T) {
	e := newEnv(t)
	e.pair(t)
	ctx := context.Background()
	now := time.Now().UTC()
	stamp := func(t time.Time) string { return t.Format("20060102150405 -0700") }
	guide := `<?xml version="1.0" encoding="UTF-8"?><tv>
<channel id="France2.fr"><display-name>France 2</display-name></channel>
<channel id="X.fr"><display-name>Inconnue</display-name></channel>
<programme start="` + stamp(now.Add(-time.Hour)) + `" stop="` + stamp(now.Add(time.Hour)) + `" channel="France2.fr"><title>Journal</title><desc>Infos</desc></programme>
<programme start="` + stamp(now.Add(time.Hour)) + `" stop="` + stamp(now.Add(2*time.Hour)) + `" channel="France2.fr"><title>Film</title></programme>
<programme start="` + stamp(now) + `" stop="` + stamp(now.Add(time.Hour)) + `" channel="X.fr"><title>Ailleurs</title></programme>
</tv>`
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(guide))
	zw.Close()
	guideSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(gz.Bytes()) }))
	defer guideSrv.Close()

	u := guideSrv.URL + "/guide.xml.gz"
	off := false
	// Set the URL with EPG off (no background refresh), then refresh by hand.
	if _, err := e.svc.UpdateFreebox(ctx, admin, FreeboxUpdate{XMLTVURL: &u, EPG: &off}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RefreshGuide(ctx, admin); err != nil {
		t.Fatal(err)
	}
	chs, _ := e.svc.Channels(ctx, viewer)
	if chs[0].Now == nil || chs[0].Now.Title != "Journal" || chs[0].Next == nil || chs[0].Next.Title != "Film" {
		t.Fatalf("now/next = %+v", chs[0])
	}
	progs, err := e.svc.Guide(ctx, viewer, now.Add(-2*time.Hour), now.Add(3*time.Hour))
	if err != nil || len(progs) != 2 {
		t.Fatalf("guide = %d %v", len(progs), err)
	}
	bad := "ftp://x"
	if _, err := e.svc.UpdateFreebox(ctx, admin, FreeboxUpdate{XMLTVURL: &bad}); !errors.Is(err, ErrValidation) {
		t.Fatalf("ftp url: %v", err)
	}
}

func TestRecordingsAndReload(t *testing.T) {
	e := newEnv(t)
	e.pair(t)
	ctx := context.Background()
	recs, _ := e.svc.Recordings(ctx, viewer)
	if len(recs) != 0 {
		t.Fatal("recordings shown while PVR is off")
	}
	on := true
	if _, err := e.svc.UpdateFreebox(ctx, admin, FreeboxUpdate{PVR: &on}); err != nil {
		t.Fatal(err)
	}
	recs, err := e.svc.Recordings(ctx, viewer)
	if err != nil || len(recs) != 1 || recs[0].Title != "Journal" {
		t.Fatalf("recordings = %+v %v", recs, err)
	}
	if _, err := id.Decode(id.Recording, recs[0].ID); err != nil {
		t.Fatalf("recording id: %v", err)
	}

	// A restarted server reloads the pairing from the sealed token.
	svc2 := New(Config{Store: e.store, Box: e.sb, Hub: e.hub, BoxHost: e.box.host()})
	svc2.setFreebox(true)
	if err := svc2.load(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc2.Recordings(ctx, viewer); err != nil {
		t.Fatalf("after reload: %v", err)
	}

	// With another key, the token is unreadable: clear error, re-pair.
	other, _ := secretbox.New(bytes.Repeat([]byte{2}, 32))
	svc3 := New(Config{Store: e.store, Box: other, Hub: e.hub, BoxHost: e.box.host()})
	svc3.setFreebox(true)
	if err := svc3.load(ctx); !errors.Is(err, ErrFreeboxTokenLost) {
		t.Fatalf("lost key: %v", err)
	}
	st, _ := svc3.FreeboxStatus(ctx, admin)
	if st.State != StateDenied || st.LastError == "" {
		t.Fatalf("status after lost key = %+v", st)
	}
}

func TestRevokedTokenIsReported(t *testing.T) {
	e := newEnv(t)
	e.pair(t)
	ctx := context.Background()
	on := true
	_, _ = e.svc.UpdateFreebox(ctx, admin, FreeboxUpdate{PVR: &on})
	e.box.mu.Lock()
	e.box.revoked = true
	e.box.mu.Unlock()
	// Fresh client: the session must be reopened, and the box refuses.
	svc2 := New(Config{Store: e.store, Box: e.sb, Hub: e.hub, BoxHost: e.box.host()})
	svc2.setFreebox(true)
	_ = svc2.load(ctx)
	if _, err := svc2.Recordings(ctx, viewer); !errors.Is(err, ErrFreeboxPairingDenied) {
		t.Fatalf("revoked: %v", err)
	}
}

func TestUnpair(t *testing.T) {
	e := newEnv(t)
	e.pair(t)
	ctx := context.Background()
	if err := e.svc.Unpair(ctx, viewer); !errors.Is(err, ErrForbidden) {
		t.Fatalf("viewer unpair: %v", err)
	}
	if err := e.svc.Unpair(ctx, admin); err != nil {
		t.Fatal(err)
	}
	chs, _ := e.svc.Channels(ctx, viewer)
	if len(chs) != 0 {
		t.Fatal("channels kept after unpair")
	}
	st, _ := e.svc.FreeboxStatus(ctx, admin)
	if st.State != StateDetected {
		t.Fatalf("state after unpair = %s", st.State)
	}
}

type recorder struct {
	mu     sync.Mutex
	states []string
}

func (r *recorder) Publish(topic, typ string, data any, aud events.Audience) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if topic == "tv" && typ == "freebox.status" && aud.Admins {
		r.states = append(r.states, data.(FreeboxStatus).State)
	}
}

func (r *recorder) has(state string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.states {
		if s == state {
			return true
		}
	}
	return false
}

func TestEventsAndJobs(t *testing.T) {
	e := newEnv(t)
	rec := &recorder{}
	e.svc.cfg.Events = rec
	ctx := context.Background()

	specs := e.svc.JobHandlers()
	out, err := specs[0].Handler(ctx, jobs.Lease{}, func(float64) {})
	if err != nil {
		t.Fatalf("job before pairing = %s %v", out, err) // nothing to refresh is not an error
	}

	e.pair(t)
	waitFor(t, func() bool { return rec.has(StatePending) && rec.has(StateLinked) })

	out, err = specs[0].Handler(ctx, jobs.Lease{}, func(float64) {})
	if err != nil || !strings.Contains(string(out), "done") {
		t.Fatalf("channels job = %s %v", out, err)
	}
	if _, err := specs[1].Handler(ctx, jobs.Lease{}, func(float64) {}); err != nil {
		t.Fatalf("guide job without url: %v", err)
	}
}

// ---------- IPTV playlists ----------

func TestPlaylistLifecycle(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var served string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list.m3u":
			_, _ = io.WriteString(w, served)
		case "/logo.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n fake"))
		case "/logo.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = io.WriteString(w, "<svg/>")
		}
	}))
	defer srv.Close()
	served = "#EXTM3U\n" +
		"#EXTINF:-1 tvg-id=\"F24\" tvg-logo=\"" + srv.URL + "/logo.png\" group-title=\"Info\",France 24\n" + srv.URL + "/f24.m3u8\n" +
		"#EXTINF:-1 tvg-logo=\"" + srv.URL + "/logo.svg\",Autre\n" + srv.URL + "/autre.m3u8\n"

	name, url := "Gratuites", srv.URL+"/list.m3u"
	// The test server is on 127.0.0.1: refused unless the local network is allowed.
	if _, err := e.svc.AddPlaylist(ctx, admin, PlaylistInput{Name: &name, URL: &url}); !errors.Is(err, ErrPlaylistFetch) {
		t.Fatalf("local list without permission: %v", err)
	}
	yes := true
	pl, err := e.svc.AddPlaylist(ctx, admin, PlaylistInput{Name: &name, URL: &url, AllowLocal: &yes})
	if err != nil || pl.Channels != 2 {
		t.Fatalf("add = %+v %v", pl, err)
	}
	if _, err := e.svc.AddPlaylist(ctx, viewer, PlaylistInput{Name: &name, URL: &url}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("viewer add: %v", err)
	}

	chs, _ := e.svc.Channels(ctx, viewer)
	if len(chs) != 2 || chs[0].Category != "iptv" || chs[0].Group != "Info" || chs[0].SourceName != "Gratuites" || chs[0].Logo == "" {
		t.Fatalf("channels = %+v", chs)
	}
	b, ct, err := e.svc.ChannelLogo(ctx, viewer, chs[0].ID)
	if err != nil || ct != "image/png" || len(b) == 0 {
		t.Fatalf("logo = %q %v", ct, err)
	}
	if _, _, err := e.svc.ChannelLogo(ctx, viewer, chs[1].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("svg logo served: %v", err)
	}

	// IDs survive a refresh; a disabled list disappears for viewers.
	before := chs[0].ID
	if _, err := e.svc.RefreshPlaylist(ctx, admin, pl.ID); err != nil {
		t.Fatal(err)
	}
	chs, _ = e.svc.Channels(ctx, viewer)
	if chs[0].ID != before {
		t.Fatal("channel id changed on refresh")
	}
	no := false
	if _, err := e.svc.UpdatePlaylist(ctx, admin, pl.ID, PlaylistInput{Enabled: &no}); err != nil {
		t.Fatal(err)
	}
	if chs, _ = e.svc.Channels(ctx, viewer); len(chs) != 0 {
		t.Fatalf("disabled list still shown: %d", len(chs))
	}
	// Nor its logos, to whoever kept the identifier (audit V1, 4.3).
	if _, _, err := e.svc.ChannelLogo(ctx, viewer, before); !errors.Is(err, ErrNotFound) {
		t.Fatalf("logo of a disabled list: %v", err)
	}
	if err := e.svc.DeletePlaylist(ctx, admin, pl.ID); err != nil {
		t.Fatal(err)
	}
	if lists, _ := e.svc.Playlists(ctx, admin); len(lists) != 0 {
		t.Fatalf("lists after delete = %+v", lists)
	}
}

func TestPlaylistStreamsGetTheirOwnLimit(t *testing.T) {
	r := &fakeRunner{}
	h := newHub(t, r, 1) // Freebox: one stream
	ctx := context.Background()
	if err := h.Open(ctx, "fbx-hd", "rtsp://mafreebox.freebox.fr/x"); err != nil {
		t.Fatal(err)
	}
	// IPTV streams do not count against the box.
	if err := h.OpenIn(ctx, "a-auto", "https://example.org/a.m3u8", "src:1", 0); err != nil {
		t.Fatalf("iptv stream blocked by the box limit: %v", err)
	}
	if err := h.OpenIn(ctx, "b-auto", "https://example.org/b.m3u8", "src:2", 1); err != nil {
		t.Fatal(err)
	}
	if err := h.OpenIn(ctx, "c-auto", "https://example.org/c.m3u8", "src:2", 1); !errors.Is(err, ErrTunerBusy) {
		t.Fatalf("list limit not applied: %v", err)
	}
}

func TestFFmpegArgsHTTP(t *testing.T) {
	args, err := FFmpegArgs(StreamSpec{InputURL: "https://example.org/live.m3u8"})
	// The server fetches the stream: FFmpeg reads its pipe, nothing else, and
	// never sees the address (audit V1, zone 12.4).
	if joined := strings.Join(args, " "); err != nil || !strings.Contains(joined, "-protocol_whitelist pipe -format_whitelist ") ||
		!strings.Contains(joined, "-i pipe:0") || strings.Contains(joined, "example.org") || strings.Contains(joined, "http") ||
		strings.Contains(joined, ",hls,") {
		t.Fatalf("args = %v %v", args, err)
	}
	// IPTV streams are made for the web: copied, not re-encoded.
	if joined := strings.Join(args, " "); !strings.Contains(joined, "-c:v copy") || strings.Contains(joined, "bwdif") {
		t.Fatalf("http stream re-encoded: %v", args)
	}
	// One second of analysis before the pipe, the first segment cut after 1 s.
	if joined := strings.Join(args, " "); !strings.Contains(joined, "-analyzeduration 1000000 -fflags +genpts+discardcorrupt") ||
		!strings.Contains(joined, "-hls_time 2 -hls_init_time 1 ") {
		t.Fatalf("first segment: %v", args)
	}
	nv, _ := FFmpegArgs(StreamSpec{InputURL: "rtsp://mafreebox.freebox.fr/x", Encoder: "h264_nvenc"})
	if !strings.Contains(strings.Join(nv, " "), "-c:v h264_nvenc") {
		t.Fatalf("hardware encoder ignored: %v", nv)
	}
}

// VAAPI and the Pixel's MFC decode on the hardware too: before the input.
// The MFC's stream parameters go into every keyframe of the TS segments.
func TestFFmpegArgsHardwareDecoding(t *testing.T) {
	for _, c := range []struct{ encoder, before, after string }{
		{"h264_vaapi:/dev/dri/renderD129", "-init_hw_device vaapi=va:/dev/dri/renderD129 -hwaccel vaapi -hwaccel_device va -hwaccel_output_format vaapi",
			"-vf deinterlace_vaapi=rate=frame:auto=1 -c:v h264_vaapi"},
		{"h264_v4l2m2m", "-c:v h264_v4l2m2m -num_capture_buffers 16",
			"-vf bwdif=mode=send_frame:deint=interlaced,scale_g2d=w=trunc(iw*sar/2)*2:h=ih:format=nv12,setsar=1 -c:v h264_v4l2m2m"},
	} {
		args, err := FFmpegArgs(StreamSpec{InputURL: "rtsp://mafreebox.freebox.fr/x", Encoder: c.encoder})
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(args, " ")
		in := strings.Index(joined, " -i ")
		if b := strings.Index(joined, c.before); b < 0 || b > in {
			t.Errorf("%s: %q not before the input in %s", c.encoder, c.before, joined)
		}
		if a := strings.Index(joined, c.after); a < in {
			t.Errorf("%s: %q not after the input in %s", c.encoder, c.after, joined)
		}
		if c.encoder == "h264_v4l2m2m" && !strings.Contains(joined, "-bsf:v dump_extra=freq=keyframe") {
			t.Errorf("MFC without its parameters at each keyframe: %s", joined)
		}
	}
}

func TestZapFreesTheStaleStream(t *testing.T) {
	r := &fakeRunner{}
	h := newHub(t, r, 1)
	now := time.Now()
	h.now = func() time.Time { return now }
	ctx := context.Background()
	if err := h.Open(ctx, "a-hd", "rtsp://mafreebox.freebox.fr/a"); err != nil {
		t.Fatal(err)
	}
	// Still being watched: the box's only stream stays.
	if err := h.Open(ctx, "b-hd", "rtsp://mafreebox.freebox.fr/b"); !errors.Is(err, ErrTunerBusy) {
		t.Fatalf("busy expected: %v", err)
	}
	now = now.Add(10 * time.Second) // the viewer zapped away from a
	if err := h.Open(ctx, "b-hd", "rtsp://mafreebox.freebox.fr/b"); err != nil {
		t.Fatalf("zap: %v", err)
	}
	if h.Active() != 1 {
		t.Fatalf("active = %d", h.Active())
	}
}

// Audit V1, 4.3: a stream of a channel no source shows any more stops at the next file asked, instead of
// living on for whoever keeps polling it.
func TestAStreamStopsWhenItsChannelGoes(t *testing.T) {
	e := newEnv(t)
	e.pair(t)
	ctx := context.Background()
	chs, _ := e.svc.Channels(ctx, viewer)
	if _, err := e.svc.Watch(ctx, viewer, chs[0].ID); err != nil {
		t.Fatal(err)
	}
	key := chs[0].ID + "-hd"
	if f, err := e.svc.StreamFile(ctx, viewer, key, PlaylistName); err != nil {
		t.Fatal(err)
	} else {
		f.Close()
	}
	srcs, err := e.svc.cfg.Store.Sources(ctx)
	if err != nil || len(srcs) == 0 {
		t.Fatalf("sources: %v %v", srcs, err)
	}
	for _, src := range srcs {
		if err := e.svc.cfg.Store.DeleteSource(ctx, src.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.StreamFile(ctx, viewer, key, PlaylistName); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a stream of a channel gone: %v", err)
	}
	if n := e.svc.cfg.Hub.Active(); n != 0 {
		t.Fatalf("%d streams still running", n)
	}
}
