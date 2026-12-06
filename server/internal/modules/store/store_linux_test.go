//go:build linux && (amd64 || arm64)

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/debrid"
	"protoflix/server/internal/debrid/remote"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/external"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/modules/repo"
	"protoflix/server/internal/modules/sandbox"
	"protoflix/server/internal/platform/outbound"
	"protoflix/server/internal/transfer"
)

// The test binary stands for "protoflix module-exec".
func TestMain(m *testing.M) {
	if os.Getenv("STORE_TEST_LAUNCHER") == "1" {
		os.Exit(sandbox.Main(os.Args[1:], os.Stderr))
	}
	os.Exit(m.Run())
}

// program builds a module's program. STORE_TEST_PROGRAMS names a folder of programs
// already built, on a machine without Go.
func program(t *testing.T, name, pkg string) string {
	t.Helper()
	if dir := os.Getenv("STORE_TEST_PROGRAMS"); dir != "" {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	out := filepath.Join(t.TempDir(), name)
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func testmodBytes(t *testing.T) string { return program(t, "testmod", "../external/testdata/testmod") }

// realStore replaces the fake program of a world by the real launcher: from here
// on, modules run confined.
func realStore(t *testing.T, w *world) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrap := filepath.Join(t.TempDir(), "launcher.sh")
	body := fmt.Sprintf("#!/bin/sh\nSTORE_TEST_LAUNCHER=1 exec %q \"$@\"\n", self)
	if err := os.WriteFile(wrap, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	st, err := New(Options{DataDir: w.dataDir, OfficialURL: w.srv.URL, OfficialKey: pubOf(w.root), Platform: testPlatform,
		Launcher: wrap, Now: func() time.Time { return w.now },
		Client: outbound.New(outbound.Options{AnyHost: true, AllowPrivate: true, AllowHTTP: true, Stream: true, MaxBody: repo.MaxArchive}),
		Build: func(d external.Definition, execDir string, o external.Options) Runner {
			o.MinBackoff, o.MaxBackoff = 10*time.Millisecond, 40*time.Millisecond
			return external.New(d, execDir, o)
		}})
	if err != nil {
		t.Fatal(err)
	}
	w.store = st
	w.cat = modules.NewService(w.settings, noSeal{}, nil, st.Load(nil)...)
	st.SetCatalog(w.cat)
	t.Cleanup(st.Close)
}

// A hostile module makes things nobody can read in its data: it must not stop its
// own update, nor its purge.
func TestUnreadableDataCannotVeto(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	w := newWorld(t)
	v1, v2 := definition(modID, "1.0"), definition(modID, "2.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	w.writeData("readable")
	dir := filepath.Dir(w.dataFile())
	if err := os.WriteFile(filepath.Join(dir, "locked-file"), []byte("x"), 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "locked-dir"), 0); err != nil {
		t.Fatal(err)
	}
	w.publish(v2, 2, "ok")
	w.mustInstall(v2)
	if w.data() != "readable" {
		t.Errorf("data %q", w.data())
	}
	if err := w.cat.Purge(context.Background(), modID, modID, nil, nil); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.dataDir, "modules", modID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("left: %v", err)
	}
}

// A signed module from a repository to a confined process, its update, the
// update that fails and comes back, and a file changed on disk.
func TestRealModuleInstalledUpdatedAndGoneBack(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a program")
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("no module on this machine")
	}
	ctx := context.Background()
	w := newWorld(t)
	realStore(t, w)
	const id = "test.good" // what testmod says it is
	prog := testmodBytes(t)

	v1 := definition(id, "1.0", "api.example.org")
	v1.Program = "testmod"
	w.publish(v1, 1, prog)
	if err := w.install(v1); err != nil {
		t.Fatal(err)
	}
	on := true
	view, err := w.cat.Update(ctx, id, &on, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.State != "needs_setup" || deref(view.StateDetail) != "no key" { // testmod answered: it wants its key
		t.Fatalf("after enabling: %s %v", view.State, deref(view.StateDetail))
	}

	dataDir := filepath.Join(w.dataDir, "modules", id, "data")
	if err := os.WriteFile(filepath.Join(dataDir, "state"), []byte("from 1.0"), 0o600); err != nil {
		t.Fatal(err)
	}

	v2 := definition(id, "2.0", "api.example.org")
	v2.Program = "testmod"
	w.publish(v2, 2, prog+"\x00")
	if err := w.install(v2); err != nil {
		t.Fatalf("update: %v", err)
	}
	if got := versionOf(t, w, id); got != "2.0" {
		t.Fatalf("version %s", got)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "state"), []byte("from 2.0"), 0o600); err != nil {
		t.Fatal(err)
	}

	// A program that crashes when started: the check fails, and 2.0 comes back.
	v3 := definition(id, "3.0", "api.example.org")
	v3.Program = "crash"
	w.publish(v3, 3, prog)
	err = w.install(v3)
	var rb *RolledBack
	if !errors.As(err, &rb) {
		t.Fatalf("broken update: %v", err)
	}
	if got := versionOf(t, w, id); got != "2.0" {
		t.Fatalf("after the failed update: %s", got)
	}
	b, err := os.ReadFile(filepath.Join(dataDir, "state"))
	if err != nil || string(b) != "from 2.0" {
		t.Fatalf("data %q %v", b, err)
	}
	waitState(t, w, id, "needs_setup")

	// A file changed on disk stops the next start, and says why.
	w.store.mu.Lock()
	cur := w.store.st.Install[id].Current
	w.store.mu.Unlock()
	path := filepath.Join(w.dataDir, "modules", id, cur.Dir, "bin", "testmod")
	// Replaced rather than written: it is running, and the system refuses that.
	if err := os.WriteFile(path+".new", []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
	off := false
	if _, err := w.cat.Update(ctx, id, &off, nil, nil); err != nil {
		t.Fatal(err)
	}
	view, err = w.cat.Update(ctx, id, &on, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.State != "error" || !strings.Contains(deref(view.StateDetail), "changé") {
		t.Fatalf("changed file: %s %q", view.State, deref(view.StateDetail))
	}

	// Going back to the previous version works from that state too.
	if err := w.store.Rollback(ctx, id); err != nil {
		t.Fatal(err)
	}
	if got := versionOf(t, w, id); got != "1.0" {
		t.Fatalf("after rollback: %s", got)
	}
	waitState(t, w, id, "needs_setup")
	b, err = os.ReadFile(filepath.Join(dataDir, "state"))
	if err != nil || string(b) != "from 1.0" {
		t.Fatalf("data after rollback %q %v", b, err)
	}
	if _, err := json.Marshal(view); err != nil {
		t.Fatal(err)
	}
}

// fakeService answers as Mega-Debrid does, behind the checks on hosts.
type fakeService struct{ seen []string }

func (f *fakeService) RoundTrip(r *http.Request) (*http.Response, error) {
	f.seen = append(f.seen, r.URL.Host)
	body := `{"response_code":"UNKNOWN","response_text":"no"}`
	switch r.URL.Query().Get("action") {
	case "connectUser":
		body = `{"response_code":"ok","token":"tok","vip_end":"4102444800"}`
		if r.URL.Query().Get("password") != "pw" {
			body = `{"response_code":"UNKNOWN_USER","response_text":"Bad login or password"}`
		}
	case "getLink":
		_ = r.ParseForm()
		if r.URL.Query().Get("token") == "tok" && r.PostForm.Get("link") == "https://host.example/f" {
			body = `{"response_code":"ok","debridLink":"\"https://dl.example/f.mkv\""}`
		}
	case "uploadTorrent":
		body = `{"response_code":"ok","newTorrent":{"name":"Film","size":"1000","hash":"abc"}}`
	case "getTorrent":
		body = `{"response_code":"ok","status":{"name":"Film","size":"1000","progress":"50","ub_link":""}}`
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

// The Mega-Debrid module as it ships: its manifest and its program, signed,
// installed, confined, asked by the debrid port, its calls checked by the server.
func TestMegaDebridModule(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a program")
	}
	prog := program(t, "megadebrid", "../../../modules/megadebrid")
	f, err := os.Open("../../../modules/megadebrid/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	def, err := external.ParseDefinition(f)
	if err != nil {
		t.Fatal(err)
	}
	def.Requires = nil // the downloads module is not in this catalogue

	ctx := context.Background()
	w := newWorld(t)
	realStore(t, w)
	service := &fakeService{}
	var program *external.Module
	web := outbound.New(outbound.Options{Hosts: []string{"www.mega-debrid.eu"}, MaxBody: protocol.MaxFetchBody, RoundTripper: service})
	build := w.store.o.Build
	w.store.o.Build = func(d external.Definition, dir string, o external.Options) Runner {
		o.FetchClient = web
		r := build(d, dir, o)
		program = r.(*external.Module)
		return r
	}
	w.publish(def, 1, prog)
	if err := w.install(def); err != nil {
		t.Fatal(err)
	}
	on := true
	view, err := w.cat.Update(ctx, def.ID, &on, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.State != "ok" && view.State != "healthy" && view.State != "enabled" {
		t.Logf("state after enabling: %s %s", view.State, deref(view.StateDetail))
	}

	d := remote.Provider{Call: program.Call}
	token, _, err := d.Connect(ctx, "me", "pw")
	if err != nil || token != "tok" {
		t.Fatalf("connect: %q %v", token, err)
	}
	if _, _, err := d.Connect(ctx, "me", "wrong"); debrid.CodeOf(err) != debrid.CodeBadCredentials {
		t.Fatalf("bad password: %v", err)
	}
	link, err := d.Unlock(ctx, token, "https://host.example/f")
	if err != nil || link != "https://dl.example/f.mkv" {
		t.Fatalf("unlock: %q %v", link, err)
	}
	ref, tor, err := d.SubmitMagnet(ctx, token, "magnet:?xt=urn:btih:abc")
	if err != nil || ref != "abc" || tor.Name != "Film" {
		t.Fatalf("submit: %q %+v %v", ref, tor, err)
	}
	if tor, err = d.Torrent(ctx, token, ref); err != nil || tor.Ratio != 0.5 {
		t.Fatalf("torrent: %+v %v", tor, err)
	}
	for _, h := range service.seen {
		if h != "www.mega-debrid.eu" {
			t.Errorf("called %s", h)
		}
	}
}

// The qBittorrent module as it ships: signed, installed, confined, reaching the
// address set by the administrator, on the local network. That it reaches no other is
// the broker's test (TestConfiguredAddressOnly).
func TestClientModuleReachesItsAddress(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a program")
	}
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			w.Header().Set("Set-Cookie", "QBT_SID_8080=abc; HttpOnly; path=/")
			w.WriteHeader(http.StatusNoContent)
		case "/api/v2/torrents/info":
			if !strings.Contains(r.Header.Get("Cookie"), "QBT_SID_8080=abc") {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			io.WriteString(w, `[{"name":"Film","total_size":5,"progress":1,"state":"uploading"}]`)
		case "/api/v2/torrents/files":
			io.WriteString(w, `[{"name":"Film/a.mkv","size":5,"priority":1,"progress":1}]`)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	f, err := os.Open("../../../modules/qbittorrent/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	def, err := external.ParseDefinition(f)
	if err != nil {
		t.Fatal(err)
	}
	def.Requires = nil

	w := newWorld(t)
	realStore(t, w)
	var running *external.Module
	build := w.store.o.Build
	w.store.o.Build = func(d external.Definition, dir string, o external.Options) Runner {
		r := build(d, dir, o)
		running = r.(*external.Module)
		return r
	}
	w.publish(def, 1, program(t, "qbittorrent", "../../../modules/qbittorrent"))
	if err := w.install(def); err != nil {
		t.Fatal(err)
	}
	settings := map[string]json.RawMessage{"url": json.RawMessage(strconv.Quote(srv.URL)), "local_folder": json.RawMessage(`"/x"`),
		external.LocalNetworkKey: json.RawMessage(`true`)}
	on := true
	view, err := w.cat.Update(ctx, def.ID, &on, settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.State != "enabled" {
		t.Fatalf("state %s: %s", view.State, deref(view.StateDetail))
	}
	c := transfer.Remote{Call: running.Call}
	st, err := c.Status(ctx, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if !st.Done || len(st.Files) != 1 || st.Files[0].Path != "Film/a.mkv" {
		t.Fatalf("%+v", st)
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func versionOf(t *testing.T, w *world, id string) string {
	t.Helper()
	v, err := w.cat.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if v.Installation == nil {
		t.Fatal("no installation")
	}
	return v.Installation.Version
}

func waitState(t *testing.T, w *world, id, want string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		v, err := w.cat.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if v.State == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("state %s (%s), want %s", v.State, deref(v.StateDetail), want)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
