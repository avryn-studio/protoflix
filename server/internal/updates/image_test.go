package updates

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// fakeDocker answers the calls the updater makes, over a few containers and images.
type fakeDocker struct {
	mu         sync.Mutex
	containers map[string]*fakeContainer // by id
	images     map[string]fakeImage      // by id
	pulled     []string
	tags       []string
	calls      []string
	n          int
}

type fakeContainer struct {
	ID, Name, Image string
	Config          map[string]any
	Host            map[string]any
	Networks        map[string]any
	Running         bool
}

type fakeImage struct {
	ID      string
	Digests []string
	Config  map[string]any
}

func (d *fakeDocker) byName(ref string) (*fakeContainer, bool) {
	for _, c := range d.containers {
		if c.ID == ref || strings.HasPrefix(c.ID, ref) || c.Name == "/"+ref {
			return c, true
		}
	}
	return nil, false
}

func (d *fakeDocker) image(ref string) (fakeImage, bool) {
	for _, im := range d.images {
		if im.ID == ref {
			return im, true
		}
		for _, dg := range im.Digests {
			if dg == ref {
				return im, true
			}
		}
	}
	return fakeImage{}, false
}

func (d *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	// As Docker 29 on Linux: API 1.44 and later only.
	if r.URL.Path == "/version" {
		fmt.Fprint(w, `{"Version":"29.1.3","ApiVersion":"1.52","MinAPIVersion":"1.44"}`)
		return
	}
	p, ok := strings.CutPrefix(r.URL.Path, "/v1.44")
	if !ok {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"message":"client version is too old. Minimum supported API version is 1.44"}`)
		return
	}
	d.calls = append(d.calls, r.Method+" "+p)
	parts := strings.Split(strings.Trim(p, "/"), "/")
	notFound := func() { w.WriteHeader(404); fmt.Fprint(w, `{"message":"no such thing"}`) }
	out := func(v any) { json.NewEncoder(w).Encode(v) }
	switch {
	case p == "/_ping":
		fmt.Fprint(w, "OK")
	case p == "/containers/json":
		var f map[string][]string
		json.Unmarshal([]byte(r.URL.Query().Get("filters")), &f)
		var list []map[string]string
		for _, c := range d.containers {
			labels, _ := c.Config["Labels"].(map[string]any)
			ok := true
			for _, l := range f["label"] {
				k, v, _ := strings.Cut(l, "=")
				if labels[k] != v {
					ok = false
				}
			}
			if ok {
				list = append(list, map[string]string{"Id": c.ID})
			}
		}
		out(list)
	case p == "/containers/create":
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		d.n++
		// Distinct in their first 12 characters, as Docker's are: a container is
		// found by that short id.
		id := fmt.Sprintf("%03d%061d", 900+d.n, 0)
		host, _ := body["HostConfig"].(map[string]any)
		delete(body, "HostConfig")
		nets := map[string]any{}
		if nc, ok := body["NetworkingConfig"].(map[string]any); ok {
			for k, v := range nc["EndpointsConfig"].(map[string]any) {
				nets[k] = v
			}
		}
		delete(body, "NetworkingConfig")
		im, ok := d.image(body["Image"].(string))
		if !ok {
			notFound()
			return
		}
		d.containers[id] = &fakeContainer{ID: id, Name: "/" + r.URL.Query().Get("name"), Image: im.ID, Config: body, Host: host, Networks: nets}
		w.WriteHeader(201)
		out(map[string]string{"Id": id})
	case p == "/images/create":
		ref := r.URL.Query().Get("fromImage") + "@" + r.URL.Query().Get("tag")
		d.pulled = append(d.pulled, ref)
		if _, ok := d.image(ref); !ok {
			fmt.Fprintln(w, `{"status":"Pulling"}`)
			fmt.Fprintln(w, `{"error":"manifest unknown"}`)
			return
		}
		fmt.Fprintln(w, `{"status":"Downloaded newer image"}`)
	case parts[0] == "images" && len(parts) >= 3 && parts[len(parts)-1] == "json":
		name := strings.Join(parts[1:len(parts)-1], "/")
		im, ok := d.image(name)
		if !ok {
			notFound()
			return
		}
		out(map[string]any{"Id": im.ID, "RepoDigests": im.Digests, "Config": im.Config})
	case parts[0] == "images" && parts[len(parts)-1] == "tag":
		d.tags = append(d.tags, r.URL.Query().Get("repo")+":"+r.URL.Query().Get("tag"))
		w.WriteHeader(201)
	case parts[0] == "networks" && len(parts) == 3 && parts[2] == "connect":
		var body struct {
			Container      string
			EndpointConfig map[string]any
		}
		json.NewDecoder(r.Body).Decode(&body)
		c, ok := d.containers[body.Container]
		if !ok {
			notFound()
			return
		}
		c.Networks[parts[1]] = body.EndpointConfig
	case parts[0] == "containers" && len(parts) >= 2:
		c, ok := d.byName(parts[1])
		if !ok {
			notFound()
			return
		}
		switch {
		case r.Method == http.MethodDelete:
			delete(d.containers, c.ID)
			w.WriteHeader(204)
		case len(parts) == 3 && parts[2] == "json":
			out(map[string]any{"Id": c.ID, "Name": c.Name, "Image": c.Image, "Config": c.Config, "HostConfig": c.Host,
				"NetworkSettings": map[string]any{"Networks": c.Networks}, "State": map[string]any{"Running": c.Running}})
		case parts[2] == "start":
			c.Running = true
			w.WriteHeader(204)
		case parts[2] == "stop":
			c.Running = false
			w.WriteHeader(204)
		case parts[2] == "rename":
			c.Name = "/" + r.URL.Query().Get("name")
			w.WriteHeader(204)
		default:
			notFound()
		}
	default:
		notFound()
	}
}

const (
	oldDigest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	newDigest = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	imageRepo = "updates.protoflix.club/protoflix"
)

func newFakeDocker() *fakeDocker {
	imgCfg := func(v string) map[string]any {
		return map[string]any{"Env": []any{"PATH=/usr/bin", "PROTOFLIX_IMAGE=" + v}, "Cmd": []any{"launch"},
			"Entrypoint": []any{"/usr/local/bin/protoflix"}, "Labels": map[string]any{"org.opencontainers.image.version": v}}
	}
	d := &fakeDocker{containers: map[string]*fakeContainer{}, images: map[string]fakeImage{
		"sha256:old": {ID: "sha256:old", Digests: []string{imageRepo + "@" + oldDigest}, Config: imgCfg("1.0.0")},
		"sha256:new": {ID: "sha256:new", Digests: []string{imageRepo + "@" + newDigest}, Config: imgCfg("1.1.0")},
	}}
	mk := func(id, service string, cmd []any, env ...any) {
		cfg := imgCfg("1.0.0")
		cfg["Image"] = imageRepo + ":latest"
		cfg["Hostname"] = id[:12]
		cfg["Env"] = append(cfg["Env"].([]any), env...)
		if cmd != nil {
			cfg["Cmd"] = cmd
		}
		cfg["Labels"].(map[string]any)[labelProject] = "protoflix"
		cfg["Labels"].(map[string]any)[labelService] = service
		d.containers[id] = &fakeContainer{ID: id, Name: "/protoflix-" + service + "-1", Image: "sha256:old", Config: cfg, Running: true,
			Host:     map[string]any{"NetworkMode": "protoflix_default", "Binds": []any{"protoflix-data:/var/lib/protoflix"}},
			Networks: map[string]any{"protoflix_default": map[string]any{"Aliases": []any{"server", id[:12]}, "IPAddress": "172.18.0.2"}, "protoflix_updates": map[string]any{"Aliases": []any{"server"}}}}
	}
	mk(strings.Repeat("a", 64), "server", nil, "PROTOFLIX_SELF_UPDATE=true")
	mk(strings.Repeat("b", 64), "updater", []any{"update-agent"})
	return d
}

func imageFixture(t *testing.T, digest string) (*fixture, *fakeDocker) {
	t.Helper()
	pub, priv := keys(t)
	raw, _ := json.Marshal(Manifest{Version: "1.1.0", Expires: testExpiry, Artifacts: map[string]Artifact{},
		Images: map[string]Image{runtime.GOARCH: {Ref: imageRepo, Digest: digest}}})
	f := newFixture(t, LayoutDocker, raw, Sign(raw, priv), nil)
	app := filepath.Join(t.TempDir(), "app")
	os.MkdirAll(app, 0o755)
	a := newContainerApplier(app, f.data, "1.0.0", []ed25519.PublicKey{pub})
	a.Work, a.Owner = f.a.Work, nil
	f.with(a, t)
	d := newFakeDocker()
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)
	a.docker, a.self = &dockerAPI{hc: srv.Client(), root: srv.URL}, "bbbbbbbbbbbb"
	f.onInst = nil
	return f, d
}

func TestImageReplacesTheServerContainer(t *testing.T) {
	f, d := imageFixture(t, newDigest)
	if err := f.a.Main(context.Background()); err != nil {
		t.Fatal(err)
	}
	res, _ := ReadResult(filepath.Join(f.data, FolderName))
	if !res.OK || res.To != "1.1.0" || res.RolledBack {
		t.Fatalf("%+v", res)
	}
	if len(d.pulled) != 1 || d.pulled[0] != imageRepo+"@"+newDigest {
		t.Errorf("pulled %v", d.pulled)
	}
	server, ok := d.byName("protoflix-server-1")
	if !ok || server.Image != "sha256:new" || !server.Running {
		t.Fatalf("server %+v", server)
	}
	// What it had of its own stays; what came from the old image goes.
	env := fmt.Sprint(server.Config["Env"])
	if !strings.Contains(env, "PROTOFLIX_SELF_UPDATE=true") || strings.Contains(env, "PROTOFLIX_IMAGE=1.0.0") {
		t.Errorf("env %s", env)
	}
	if _, ok := server.Config["Cmd"]; ok {
		t.Errorf("the old image's command was kept")
	}
	if server.Config["Labels"].(map[string]any)[labelService] != "server" {
		t.Error("compose labels lost")
	}
	if len(server.Networks) != 2 {
		t.Errorf("networks %v", server.Networks)
	}
	if ep := server.Networks["protoflix_default"].(map[string]any); fmt.Sprint(ep["Aliases"]) != "[server]" || ep["IPAddress"] != nil {
		t.Errorf("endpoint %v", ep)
	}
	if _, ok := d.byName("protoflix-server-1-previous"); ok {
		t.Error("the old server stayed")
	}
	if len(d.tags) != 1 || d.tags[0] != imageRepo+":latest" {
		t.Errorf("tags %v", d.tags)
	}
	// A new updater was started, on the new image, to take this one's place.
	next, ok := d.byName("protoflix-updater-1-next")
	if !ok || next.Image != "sha256:new" || !next.Running || !strings.Contains(fmt.Sprint(next.Config["Env"]), replacesEnv+"="+strings.Repeat("b", 64)) {
		t.Fatalf("next updater %+v", next)
	}
	if fmt.Sprint(next.Config["Cmd"]) != "[update-agent]" {
		t.Errorf("updater command %v", next.Config["Cmd"])
	}
	// It takes over: the old one goes, it takes the name.
	a2 := *f.a
	a2.self = next.ID[:12]
	t.Setenv(replacesEnv, strings.Repeat("b", 64))
	a2.takeOver(context.Background(), t.Logf)
	if _, ok := d.byName("protoflix-updater-1"); !ok {
		t.Error("no updater under its name")
	}
	if c, ok := d.byName("protoflix-updater-1"); !ok || c.ID != next.ID || len(d.containers) != 2 {
		names := []string{}
		for _, c := range d.containers {
			names = append(names, c.Name+" "+c.ID[:6])
		}
		t.Errorf("after take-over: %d containers: %v; calls %v", len(d.containers), names, d.calls)
	}
}

func TestImageGoesBackWhenTheServerDoesNotAnswer(t *testing.T) {
	f, d := imageFixture(t, newDigest)
	f.healthy["1.1.0"] = false
	db := filepath.Join(f.data, "protoflix.db")
	// The new server migrates the base before failing.
	migrated := false
	orig := f.a.Healthy
	f.a.Healthy = func(ctx context.Context, v string) error {
		if v == "1.1.0" {
			if err := os.WriteFile(db, []byte("base migrée"), 0o600); err != nil {
				t.Error(err)
			}
			migrated = true
		}
		return orig(ctx, v)
	}
	if err := f.a.Main(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if !migrated {
		t.Fatal("the new server never ran: the base was not migrated")
	}
	res, _ := ReadResult(filepath.Join(f.data, FolderName))
	if res.OK || !res.RolledBack {
		t.Fatalf("%+v", res)
	}
	server, ok := d.byName("protoflix-server-1")
	if !ok || server.Image != "sha256:old" || !server.Running || server.ID != strings.Repeat("a", 64) {
		t.Fatalf("server %+v", server)
	}
	if got := read(t, db); got != "ancienne base" {
		t.Errorf("base %q", got)
	}
	if len(d.containers) != 2 || len(d.tags) != 0 {
		t.Errorf("%d containers, tags %v", len(d.containers), d.tags)
	}
}

func TestImageRefusesAnotherImage(t *testing.T) {
	// The registry has nothing under the signed digest: nothing stops.
	f, d := imageFixture(t, "sha256:3333333333333333333333333333333333333333333333333333333333333333")
	if err := f.a.Main(context.Background()); err == nil {
		t.Fatal("no error")
	}
	for _, c := range d.calls {
		if strings.HasSuffix(c, "/stop") {
			t.Fatalf("stopped something: %v", d.calls)
		}
	}
}

func TestManifestImagesAreChecked(t *testing.T) {
	pub, priv := keys(t)
	for _, im := range []Image{{Ref: imageRepo, Digest: "sha256:abc"}, {Ref: "Bad Ref", Digest: newDigest}, {Ref: imageRepo + "@x", Digest: newDigest}} {
		raw, _ := json.Marshal(Manifest{Version: "1.1.0", Expires: testExpiry, Images: map[string]Image{"amd64": im}})
		if _, err := Verify(raw, Sign(raw, priv), []ed25519.PublicKey{pub}); err == nil {
			t.Errorf("%+v accepted", im)
		}
	}
}

func TestTagOf(t *testing.T) {
	for in, want := range map[string]string{"protoflix:local": "protoflix local", "a.b:5000/x/y": "a.b:5000/x/y latest",
		"a.b:5000/x/y:v1": "a.b:5000/x/y v1", "x@sha256:1": "", "sha256:abc": ""} {
		r, tg, ok := tagOf(in)
		got := ""
		if ok {
			got = r + " " + tg
		}
		if got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}

func TestChooseAPIVersion(t *testing.T) {
	for _, c := range []struct{ min, max, want string }{
		{"1.40", "1.56", "1.41"}, // Docker Desktop: the version tried
		{"1.44", "1.52", "1.44"}, // Docker 29 on Linux: the oldest it takes
		{"", "", "1.41"},         // a daemon that does not say
		{"1.12", "1.41", "1.41"},
		{"x", "1.52", "1.41"},
		{"1.44", "1.43", "1.41"}, // nonsense: keep ours
	} {
		if got := chooseVersion(c.min, c.max); got != c.want {
			t.Errorf("chooseVersion(%q, %q) = %q, want %q", c.min, c.max, got, c.want)
		}
	}
}
