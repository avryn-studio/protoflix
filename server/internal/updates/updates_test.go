package updates

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func keys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.2.0", "0.1.0", true}, {"0.1.0", "0.2.0", false}, {"0.1.0", "0.1.0", false}, {"1.0.0", "0.9.9", true},
		{"0.10.0", "0.9.0", true}, {"0.1.0", "0.1.0-rc3", true}, {"0.1.0-rc3", "0.1.0", false},
		{"0.1.0-rc10", "0.1.0-rc9", true}, {"0.1.0-rc9", "0.1.0-rc10", false}, {"0.1.0-rc.2", "0.1.0-rc.1", true},
		{"0.1.0-beta", "0.1.0-alpha", true}, {"v0.2.0", "0.1.0", true},
		// A development build is never updated, and never asked to go back.
		{"0.2.0", "dev", false}, {"dev", "0.2.0", false}, {"0.2", "0.1.0", false}, {"0.2.0-", "0.1.0", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

func TestVerifyTrustsOnlyTheKey(t *testing.T) {
	pub, priv := keys(t)
	other, otherPriv := keys(t)
	raw := []byte(`{"version":"1.2.3","artifacts":{}}`)
	sig := Sign(raw, priv)
	if m, err := Verify(raw, sig, []ed25519.PublicKey{other, pub}); err != nil || m.Version != "1.2.3" {
		t.Fatalf("%v %v", m, err)
	}
	for name, c := range map[string]struct {
		raw, sig []byte
		keys     []ed25519.PublicKey
	}{
		"no key":         {raw, sig, nil},
		"another key":    {raw, Sign(raw, otherPriv), []ed25519.PublicKey{pub}},
		"changed":        {[]byte(`{"version":"9.9.9","artifacts":{}}`), sig, []ed25519.PublicKey{pub}},
		"no signature":   {raw, nil, []ed25519.PublicKey{pub}},
		"not for update": {raw, ed25519.Sign(priv, raw), []ed25519.PublicKey{pub}},
	} {
		if _, err := Verify(c.raw, c.sig, c.keys); !errors.Is(err, ErrBadSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := []byte(`{"version":"1.2.3","artifacts":{"deb-amd64":{"url":"file:///etc/passwd","sha256":"x","size":1}}}`)
	if _, err := Verify(bad, Sign(bad, priv), []ed25519.PublicKey{pub}); !errors.Is(err, ErrBadManifest) {
		t.Errorf("signed but unusable: %v", err)
	}
}

func TestParseKeys(t *testing.T) {
	if k, err := ParseKeys(""); err != nil || len(k) != 0 {
		t.Errorf("%v %v", k, err)
	}
	if _, err := ParseKeys("pas une clé"); err == nil {
		t.Error("bad key accepted")
	}
}

func TestInWindow(t *testing.T) {
	for _, c := range []struct {
		h, s, e int
		want    bool
	}{{3, 3, 6, true}, {6, 3, 6, false}, {2, 3, 6, false}, {23, 22, 4, true}, {1, 22, 4, true}, {12, 22, 4, false}} {
		if got := inWindow(c.h, c.s, c.e); got != c.want {
			t.Errorf("%+v", c)
		}
	}
}

// source is a release server.
type source struct {
	t       *testing.T
	srv     *httptest.Server
	pub     ed25519.PublicKey
	priv    ed25519.PrivateKey
	body    []byte
	version string
	image   bool // an image-only release, as a Docker one can be
	// tarArtifact offers the archive instead of the .deb.
	tarArtifact bool
	// as offers the file of a layout, before the two above.
	as       string
	manifest atomic.Int32
	files    atomic.Int32
}

func newSource(t *testing.T, version string, body []byte) *source {
	t.Helper()
	s := &source{t: t, version: version, body: body}
	s.pub, s.priv = keys(t)
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := s.raw()
		switch r.URL.Path {
		case "/latest.json":
			s.manifest.Add(1)
			w.Write(raw)
		case "/latest.json.sig":
			w.Write(Sign(raw, s.priv))
		case "/file":
			s.files.Add(1)
			w.Write(s.body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (s *source) raw() []byte {
	if s.image {
		b, _ := json.Marshal(Manifest{Version: s.version, Expires: testExpiry, ReleasedAt: time.Unix(1, 0).UTC(), Images: map[string]Image{
			runtime.GOARCH: {Ref: "updates.protoflix.club/protoflix", Digest: "sha256:" + strings.Repeat("1", 64)}}})
		return b
	}
	b, err := json.Marshal(Manifest{Version: s.version, Expires: testExpiry, ReleasedAt: time.Unix(1, 0).UTC(), Notes: "Du neuf", Artifacts: map[string]Artifact{
		s.kind() + "-" + runtime.GOARCH: {URL: s.srv.URL + "/file", SHA256: sum(s.body), Size: int64(len(s.body))}}})
	if err != nil {
		s.t.Fatal(err)
	}
	return b
}

func (s *source) kind() string {
	if s.as != "" {
		return ArtifactKind(s.as)
	}
	if s.tarArtifact {
		return LayoutTar
	}
	return LayoutDeb
}

func (s *source) service(t *testing.T) *Service {
	t.Helper()
	svc := New(Options{Dir: t.TempDir(), Version: "1.0.0", Keys: []ed25519.PublicKey{s.pub}, Layout: LayoutDeb, AllowLocal: true})
	svc.Configure(Settings{Enabled: true, URL: s.srv.URL + "/latest.json", Policy: PolicyNotify})
	return svc
}

func TestUnavailableWithoutKeysOrPackage(t *testing.T) {
	if s := New(Options{Layout: LayoutDeb}); s.Unavailable() == "" {
		t.Error("no key: should say so")
	}
	pub, _ := keys(t)
	if s := New(Options{Keys: []ed25519.PublicKey{pub}}); s.Unavailable() == "" {
		t.Error("no package: should say so")
	}
	if s := New(Options{Keys: []ed25519.PublicKey{pub}, Layout: LayoutTar}); s.Unavailable() != "" {
		t.Error(s.Unavailable())
	}
}

func TestNothingLeavesWhenDisabled(t *testing.T) {
	src := newSource(t, "1.1.0", []byte("paquet"))
	svc := src.service(t)
	svc.Configure(Settings{Enabled: false, URL: src.srv.URL + "/latest.json"})
	svc.tick(context.Background())
	if _, err := svc.Check(context.Background()); !errors.Is(err, ErrDisabled) {
		t.Errorf("%v", err)
	}
	if n := src.manifest.Load(); n != 0 {
		t.Errorf("%d requests while disabled", n)
	}
}

func TestClickDownloadsThenAsks(t *testing.T) {
	src := newSource(t, "1.1.0", []byte("le paquet signé"))
	svc := src.service(t)
	ctx := context.Background()
	if _, err := svc.Apply(false); !errors.Is(err, ErrNothing) {
		t.Fatalf("nothing known yet: %v", err)
	}
	st, err := svc.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != StateAvailable || st.Latest == nil || st.Latest.Version != "1.1.0" || st.Latest.SizeBytes != int64(len(src.body)) || st.LastCheck == nil {
		t.Fatalf("%+v", st)
	}
	svc.tick(ctx)
	if _, err := os.Stat(filepath.Join(svc.o.Dir, requestFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("asked without a click")
	}
	if src.files.Load() != 0 {
		t.Fatal("downloaded without a click")
	}

	watching := true
	svc.SetBusy(func(context.Context) (bool, error) { return watching, nil })
	if _, err := svc.Apply(false); err != nil {
		t.Fatal(err)
	}
	svc.tick(ctx)
	if st := svc.Status(); st.State != StateWaiting {
		t.Fatalf("someone is watching: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(svc.o.Dir, requestFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("asked during playback")
	}
	watching = false
	svc.tick(ctx)
	if st := svc.Status(); st.State != StateApplying {
		t.Fatalf("%+v", st)
	}
	b, err := os.ReadFile(filepath.Join(svc.o.Dir, requestFile))
	if err != nil {
		t.Fatal(err)
	}
	var req Request
	if err := json.Unmarshal(b, &req); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(req.Manifest, req.Signature, []ed25519.PublicKey{src.pub}); err != nil {
		t.Errorf("request: %v", err)
	}
	if n := src.files.Load(); n != 1 {
		t.Errorf("downloaded %d times", n)
	}
}

func TestARequestNobodyTakesIsNotForever(t *testing.T) {
	src := newSource(t, "1.1.0", []byte("paquet"))
	svc := src.service(t)
	now := time.Now()
	svc.o.Now = func() time.Time { return now }
	if _, err := svc.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apply(false); err != nil {
		t.Fatal(err)
	}
	svc.tick(context.Background())
	svc.tick(context.Background())
	if st := svc.Status(); st.State != StateApplying || st.LastError != "" {
		t.Fatalf("%+v", st)
	}
	now = now.Add(askedWait)
	svc.tick(context.Background())
	if st := svc.Status(); st.State != StateAvailable || !strings.Contains(st.LastError, "installer") {
		t.Fatalf("%+v", st)
	}
	if _, err := os.Stat(filepath.Join(svc.o.Dir, requestFile)); err == nil {
		t.Error("the request stays, and would fire whenever the service returns")
	}
}

func TestForceDoesNotWait(t *testing.T) {
	src := newSource(t, "1.1.0", []byte("paquet"))
	svc := src.service(t)
	svc.SetBusy(func(context.Context) (bool, error) { return true, nil })
	if _, err := svc.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apply(true); err != nil {
		t.Fatal(err)
	}
	svc.tick(context.Background())
	if st := svc.Status(); st.State != StateApplying {
		t.Fatalf("%+v", st)
	}
}

func TestRefusals(t *testing.T) {
	ctx := context.Background()
	t.Run("same version", func(t *testing.T) {
		svc := newSource(t, "1.0.0", []byte("x")).service(t)
		if st, err := svc.Check(ctx); err != nil || st.Latest != nil || st.State != StateIdle {
			t.Errorf("%+v %v", st, err)
		}
	})
	t.Run("older version", func(t *testing.T) {
		svc := newSource(t, "0.9.0", []byte("x")).service(t)
		if st, err := svc.Check(ctx); err != nil || st.Latest != nil {
			t.Errorf("%+v %v", st, err)
		}
	})
	t.Run("another key", func(t *testing.T) {
		src := newSource(t, "2.0.0", []byte("x"))
		svc := src.service(t)
		svc.o.Keys = []ed25519.PublicKey{func() ed25519.PublicKey { p, _ := keys(t); return p }()}
		st, err := svc.Check(ctx)
		if !errors.Is(err, ErrSourceFailed) || st.Latest != nil || !strings.Contains(st.LastError, "signature") {
			t.Errorf("%+v %v", st, err)
		}
	})
	t.Run("nothing for this machine", func(t *testing.T) {
		src := newSource(t, "2.0.0", []byte("x"))
		svc := src.service(t)
		svc.o.Layout = LayoutTar
		if _, err := svc.Check(ctx); !errors.Is(err, ErrNoArtifact) {
			t.Errorf("%v", err)
		}
	})
	t.Run("an image only, without the socket", func(t *testing.T) {
		src := newSource(t, "2.0.0", nil)
		src.image = true
		svc := src.service(t)
		svc.o.Layout = LayoutDocker
		if _, err := svc.Check(ctx); !errors.Is(err, ErrNeedsSocket) {
			t.Errorf("without the agent: %v", err)
		}
		// Once the updater says it has the socket, the release is there.
		os.MkdirAll(svc.o.Dir, 0o750)
		os.WriteFile(filepath.Join(svc.o.Dir, agentFile), []byte(`{"images":true}`), 0o644)
		if st, err := svc.Check(ctx); err != nil || st.Latest == nil {
			t.Errorf("with the agent: %+v %v", st, err)
		}
		svc.o.Layout = LayoutTar
		if _, err := svc.Check(ctx); !errors.Is(err, ErrNoArtifact) {
			t.Errorf("not under Docker: %v", err)
		}
	})
	t.Run("download not as announced", func(t *testing.T) {
		src := newSource(t, "2.0.0", []byte("le vrai"))
		svc := src.service(t)
		if _, err := svc.Check(ctx); err != nil {
			t.Fatal(err)
		}
		src.body = []byte("un faux")
		if _, err := svc.Apply(false); err != nil {
			t.Fatal(err)
		}
		svc.tick(ctx)
		st := svc.Status()
		if st.State != StateAvailable || st.LastError == "" {
			t.Errorf("%+v", st)
		}
		if _, err := os.Stat(filepath.Join(svc.o.Dir, requestFile)); !errors.Is(err, os.ErrNotExist) {
			t.Error("asked for a false file")
		}
	})
}

func TestAutomatic(t *testing.T) {
	ctx := context.Background()
	at := func(hour int) func() time.Time {
		return func() time.Time { return time.Date(2026, 11, 7, hour, 30, 0, 0, time.Local) }
	}
	setup := func(t *testing.T, version string, hour int) *Service {
		src := newSource(t, version, []byte("paquet"))
		svc := src.service(t)
		svc.o.Now = at(hour)
		svc.Configure(Settings{Enabled: true, URL: src.srv.URL + "/latest.json", Policy: PolicyAuto, WindowStart: 3, WindowEnd: 6})
		return svc
	}
	asked := func(s *Service) bool {
		_, err := os.Stat(filepath.Join(s.o.Dir, requestFile))
		return err == nil
	}
	if s := setup(t, "1.1.0", 12); func() bool { s.tick(ctx); return asked(s) }() {
		t.Error("outside its hours")
	}
	if s := setup(t, "1.1.0", 4); func() bool { s.tick(ctx); return !asked(s) }() {
		t.Error("within its hours: not installed")
	}
	if s := setup(t, "2.0.0", 4); func() bool { s.tick(ctx); return asked(s) }() {
		t.Error("another major version needs a person")
	}
	s := setup(t, "1.1.0", 4)
	os.MkdirAll(s.o.Dir, 0o750)
	b, _ := json.Marshal(Result{From: "1.0.0", To: "1.1.0", OK: false, RolledBack: true})
	os.WriteFile(filepath.Join(s.o.Dir, resultFile), b, 0o640)
	s.tick(ctx)
	if asked(s) {
		t.Error("a release that failed once needs a person")
	}
	// Though a person may insist.
	if _, err := s.Apply(false); err != nil {
		t.Fatal(err)
	}
	s.tick(ctx)
	if !asked(s) {
		t.Error("the click did nothing")
	}
}

// fixture is an installation on disk, with a recording of what is run.
type fixture struct {
	a       *Applier
	data    string
	ran     []string
	healthy map[string]bool
	onInst  func()
}

func newFixture(t *testing.T, layout string, m []byte, sig []byte, body []byte) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{data: filepath.Join(dir, "data"), healthy: map[string]bool{"1.1.0": true, "1.0.0": true}}
	dirs := filepath.Join(f.data, FolderName)
	if err := os.MkdirAll(dirs, 0o750); err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin, web := filepath.Join(dir, "bin", "protoflix"), filepath.Join(dir, "web")
	write(bin, "ancien binaire")
	write(filepath.Join(web, "index.html"), "ancienne page")
	write(filepath.Join(f.data, "protoflix.db"), "ancienne base")
	r, _ := json.Marshal(Request{Manifest: m, Signature: sig})
	write(filepath.Join(dirs, requestFile), string(r))
	write(filepath.Join(dirs, downloadFile), string(body))
	return f.with(&Applier{Work: filepath.Join(dir, "work"), DataDir: f.data, Version: "1.0.0", Layout: layout, Arch: runtime.GOARCH,
		Binary: bin, Engine: engineBeside(bin), Web: web, Now: time.Now}, t)
}

func (f *fixture) with(a *Applier, t *testing.T) *fixture {
	f.a = a
	a.Run = func(_ context.Context, name string, args ...string) error {
		f.ran = append(f.ran, name+" "+strings.Join(args, " "))
		simulated := len(args) > 0 && args[0] == "-s"
		if name != "systemctl" && !simulated && f.onInst != nil {
			f.onInst()
		}
		return nil
	}
	a.Healthy = func(_ context.Context, v string) error {
		f.ran = append(f.ran, "healthy "+v)
		if !f.healthy[v] {
			return errors.New("does not answer")
		}
		return nil
	}
	return f
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func signedRelease(t *testing.T, version, layout string, body []byte) (ed25519.PublicKey, []byte, []byte) {
	t.Helper()
	pub, priv := keys(t)
	raw, err := json.Marshal(Manifest{Version: version, Expires: testExpiry, Artifacts: map[string]Artifact{
		layout + "-" + runtime.GOARCH: {URL: "https://x.test/f", SHA256: sum(body), Size: int64(len(body))}}})
	if err != nil {
		t.Fatal(err)
	}
	return pub, raw, Sign(raw, priv)
}

func TestApplyInstalls(t *testing.T) {
	body := []byte("un paquet")
	pub, raw, sig := signedRelease(t, "1.1.0", LayoutDeb, body)
	f := newFixture(t, LayoutDeb, raw, sig, body)
	f.a.Keys = []ed25519.PublicKey{pub}
	f.onInst = func() { os.WriteFile(f.a.Binary, []byte("nouveau binaire"), 0o755) }
	if err := f.a.Main(context.Background()); err != nil {
		t.Fatal(err)
	}
	res, err := ReadResult(filepath.Join(f.data, FolderName))
	if err != nil || !res.OK || res.To != "1.1.0" || res.From != "1.0.0" || res.RolledBack {
		t.Fatalf("%+v %v", res, err)
	}
	want := []string{"systemctl stop protoflix.service", "healthy 1.1.0"}
	if len(f.ran) == 0 || !strings.HasPrefix(f.ran[0], "apt-get -s install") {
		t.Fatalf("apt not asked before the server was stopped: %v", f.ran)
	}
	f.ran = f.ran[1:]
	if len(f.ran) != 3 || f.ran[0] != want[0] || !strings.HasPrefix(f.ran[1], "apt-get install") || !strings.Contains(f.ran[1], "--force-confold") || f.ran[2] != want[1] {
		t.Errorf("%v", f.ran)
	}
	for _, p := range []string{filepath.Join(f.data, FolderName, requestFile), filepath.Join(f.data, FolderName, downloadFile), f.a.Work} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s left behind", p)
		}
	}
	// Handled once: the trigger may fire again, with nothing to do.
	f.ran = nil
	if err := f.a.Main(context.Background()); err != nil || len(f.ran) != 0 {
		t.Errorf("%v %v", f.ran, err)
	}
}

// A replace that leaves the old server in place (apt seeing the version as
// installed after a rollback, 2026-12-01) fails at once and goes back,
// without waiting the whole health check with the server down.
func TestApplyFailsFastWhenTheOldServerStays(t *testing.T) {
	body := []byte("un paquet")
	pub, raw, sig := signedRelease(t, "1.1.0", LayoutDeb, body)
	f := newFixture(t, LayoutDeb, raw, sig, body)
	f.a.Keys = []ed25519.PublicKey{pub}
	f.a.Installed = func(context.Context) (string, error) { return "1.0.0", nil }
	if err := f.a.Main(context.Background()); err == nil {
		t.Fatal("no error")
	}
	res, err := ReadResult(filepath.Join(f.data, FolderName))
	if err != nil || res.OK || !res.RolledBack {
		t.Fatalf("%+v %v", res, err)
	}
	if slices.Contains(f.ran, "healthy 1.1.0") {
		t.Errorf("waited for the health check: %v", f.ran)
	}
	if !slices.ContainsFunc(f.ran, func(s string) bool { return strings.Contains(s, "--reinstall") }) {
		t.Errorf("apt without --reinstall: %v", f.ran)
	}
}

func TestApplyGoesBackWhenTheNewVersionDoesNotAnswer(t *testing.T) {
	body := []byte("un paquet")
	pub, raw, sig := signedRelease(t, "1.1.0", LayoutDeb, body)
	f := newFixture(t, LayoutDeb, raw, sig, body)
	f.a.Keys = []ed25519.PublicKey{pub}
	f.healthy["1.1.0"] = false
	f.onInst = func() {
		os.WriteFile(f.a.Binary, []byte("binaire cassé"), 0o755)
		os.WriteFile(filepath.Join(f.a.Web, "index.html"), []byte("page cassée"), 0o644)
		os.WriteFile(filepath.Join(f.a.Web, "de-trop.js"), []byte("reste"), 0o644)
		os.WriteFile(filepath.Join(f.data, "protoflix.db"), []byte("base migrée"), 0o600)
		os.WriteFile(filepath.Join(f.data, "protoflix.db-wal"), []byte("journal migré"), 0o600)
	}
	if err := f.a.Main(context.Background()); err == nil {
		t.Fatal("no error")
	}
	res, err := ReadResult(filepath.Join(f.data, FolderName))
	if err != nil || res.OK || !res.RolledBack || res.Error == "" {
		t.Fatalf("%+v %v", res, err)
	}
	if got := read(t, f.a.Binary); got != "ancien binaire" {
		t.Errorf("binary: %q", got)
	}
	if got := read(t, filepath.Join(f.a.Web, "index.html")); got != "ancienne page" {
		t.Errorf("page: %q", got)
	}
	if _, err := os.Stat(filepath.Join(f.a.Web, "de-trop.js")); err == nil {
		t.Error("new web files left")
	}
	if got := read(t, filepath.Join(f.data, "protoflix.db")); got != "ancienne base" {
		t.Errorf("database: %q", got)
	}
	if _, err := os.Stat(filepath.Join(f.data, "protoflix.db-wal")); err == nil {
		t.Error("the new version's journal would replay over the old database")
	}
	if !slices.Contains(f.ran, "systemctl start protoflix.service") || f.ran[len(f.ran)-1] != "healthy 1.0.0" {
		t.Errorf("%v", f.ran)
	}
	for _, p := range []string{filepath.Join(f.data, FolderName, downloadFile), f.a.Work} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s left behind", p)
		}
	}
}

func TestApplyRefusesWithoutStoppingAnything(t *testing.T) {
	body := []byte("un paquet")
	pub, raw, sig := signedRelease(t, "1.1.0", LayoutDeb, body)
	other, _ := keys(t)
	_, oldRaw, _ := signedRelease(t, "1.0.0", LayoutDeb, body)
	_, oldPriv := keys(t)
	oldPub := oldPriv.Public().(ed25519.PublicKey)
	for name, c := range map[string]struct {
		raw, sig []byte
		body     []byte
		key      ed25519.PublicKey
	}{
		"another key":            {raw, sig, body, other},
		"same version":           {oldRaw, Sign(oldRaw, oldPriv), body, oldPub},
		"another file":           {raw, sig, []byte("un autrePaquet"), pub},
		"same size, other bytes": {raw, sig, []byte("un paquEt"), pub},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, LayoutDeb, c.raw, c.sig, c.body)
			f.a.Keys = []ed25519.PublicKey{c.key}
			if err := f.a.Main(context.Background()); err == nil {
				t.Fatal("accepted")
			}
			if len(f.ran) != 0 {
				t.Errorf("ran %v", f.ran)
			}
			if got := read(t, f.a.Binary); got != "ancien binaire" {
				t.Errorf("binary: %q", got)
			}
			res, err := ReadResult(filepath.Join(f.data, FolderName))
			if err != nil || res.OK || res.Error == "" {
				t.Errorf("%+v %v", res, err)
			}
			if _, err := os.Stat(filepath.Join(f.data, FolderName, requestFile)); err == nil {
				t.Error("request left: it would fire again and again")
			}
		})
	}
}

func TestApplyIsNotFooledByLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights here")
	}
	secret := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(secret, []byte(`{}`), 0o600)
	body := []byte("un paquet")
	pub, raw, sig := signedRelease(t, "1.1.0", LayoutDeb, body)

	t.Run("download", func(t *testing.T) {
		f := newFixture(t, LayoutDeb, raw, sig, body)
		f.a.Keys = []ed25519.PublicKey{pub}
		dl := filepath.Join(f.data, FolderName, downloadFile)
		os.Remove(dl)
		os.Symlink(secret, dl)
		if err := f.a.Main(context.Background()); err == nil || len(f.ran) != 0 {
			t.Errorf("%v %v", err, f.ran)
		}
	})
	t.Run("the folder itself", func(t *testing.T) {
		f := newFixture(t, LayoutDeb, raw, sig, body)
		f.a.Keys = []ed25519.PublicKey{pub}
		dirs := filepath.Join(f.data, FolderName)
		out := t.TempDir()
		os.Rename(filepath.Join(dirs, requestFile), filepath.Join(out, requestFile))
		os.RemoveAll(dirs)
		os.Symlink(out, dirs)
		f.a.Main(context.Background())
		if _, err := os.Stat(filepath.Join(out, resultFile)); err == nil {
			t.Error("wrote through a link, as root")
		}
		if _, err := os.Stat(filepath.Join(out, requestFile)); err != nil {
			t.Error("handled a request found through a link")
		}
		if len(f.ran) != 0 {
			t.Errorf("%v", f.ran)
		}
	})
	t.Run("the database, when saving it", func(t *testing.T) {
		f := newFixture(t, LayoutDeb, raw, sig, body)
		f.a.Keys = []ed25519.PublicKey{pub}
		db := filepath.Join(f.data, "protoflix.db")
		os.Remove(db)
		os.Symlink(secret, db)
		if err := f.a.Main(context.Background()); err == nil {
			t.Fatal("copied through a link")
		}
		if slices.ContainsFunc(f.ran, func(s string) bool { return strings.HasPrefix(s, "apt-get install") }) { // not the simulation
			t.Errorf("went on: %v", f.ran)
		}
		if !slices.Contains(f.ran, "systemctl start protoflix.service") {
			t.Errorf("left stopped: %v", f.ran)
		}
	})
}

func tarball(t *testing.T, entries []tar.Header, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	for _, h := range entries {
		h := h
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len(content))
		}
		if h.Mode == 0 {
			h.Mode = 0o644
		}
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			w.Write([]byte(content))
		}
	}
	w.Close()
	gz.Close()
	return buf.Bytes()
}

func TestTarLayoutRunsTheInstallerInside(t *testing.T) {
	body := tarball(t, []tar.Header{{Name: "protoflix-1.1.0/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "protoflix-1.1.0/install.sh", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: "protoflix-1.1.0/web/index.html", Typeflag: tar.TypeReg}}, "contenu")
	pub, raw, sig := signedRelease(t, "1.1.0", LayoutTar, body)
	f := newFixture(t, LayoutTar, raw, sig, body)
	f.a.Keys = []ed25519.PublicKey{pub}
	var script string
	f.onInst = func() {
		script = read(t, filepath.Join(f.a.Work, "release", "install.sh"))
	}
	if err := f.a.Main(context.Background()); err != nil {
		t.Fatal(err)
	}
	if script != "contenu" {
		t.Errorf("%q", script)
	}
	if !strings.HasPrefix(f.ran[1], "sh ") || !strings.HasSuffix(f.ran[1], "install.sh") {
		t.Errorf("%v", f.ran)
	}
}

func TestExtractRefusesWhatIsNotAFile(t *testing.T) {
	dir := t.TempDir()
	for name, h := range map[string]tar.Header{
		"link": {Name: "p/lien", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
		"out":  {Name: "p/../../dehors", Typeflag: tar.TypeReg},
		"pipe": {Name: "p/tuyau", Typeflag: tar.TypeFifo},
	} {
		file := filepath.Join(dir, name+".tgz")
		os.WriteFile(file, tarball(t, []tar.Header{h}, "x"), 0o600)
		if err := extractTar(file, filepath.Join(dir, name)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "dehors")); err == nil {
		t.Error("wrote outside")
	}
}

func TestLayoutOf(t *testing.T) {
	if LayoutOf("/usr/bin/protoflix") != LayoutDeb && runtime.GOOS == "linux" {
		t.Log("resolved elsewhere on this machine")
	}
	if got := LayoutOf("/opt/protoflix-test/protoflix"); got != "" {
		t.Errorf("%q", got)
	}
}

// ProtoFlix's FFmpeg comes and goes with the server (ADR 0041): back to the
// old one, or to none when the old server came without it.
func TestApplyGoesBackWithFFmpeg(t *testing.T) {
	for _, had := range []bool{true, false} {
		body := []byte("un paquet")
		pub, raw, sig := signedRelease(t, "1.1.0", LayoutDeb, body)
		f := newFixture(t, LayoutDeb, raw, sig, body)
		f.a.Keys = []ed25519.PublicKey{pub}
		f.a.FFmpeg = filepath.Join(t.TempDir(), "ffmpeg")
		ff := filepath.Join(f.a.FFmpeg, "bin", "ffmpeg")
		if had {
			os.MkdirAll(filepath.Dir(ff), 0o755)
			os.WriteFile(ff, []byte("ancien ffmpeg"), 0o755)
		}
		f.healthy["1.1.0"] = false
		f.onInst = func() {
			os.MkdirAll(filepath.Join(f.a.FFmpeg, "lib"), 0o755)
			os.MkdirAll(filepath.Dir(ff), 0o755)
			os.WriteFile(ff, []byte("nouveau ffmpeg"), 0o755)
			os.WriteFile(filepath.Join(f.a.FFmpeg, "lib", "libx265.so.199"), []byte("x"), 0o644)
		}
		if err := f.a.Main(context.Background()); err == nil {
			t.Fatal("no error")
		}
		if !had {
			if _, err := os.Stat(f.a.FFmpeg); !errors.Is(err, os.ErrNotExist) {
				t.Error("the new FFmpeg stays beside a server that came without it")
			}
			continue
		}
		if got := read(t, ff); got != "ancien ffmpeg" {
			t.Errorf("ffmpeg: %q", got)
		}
		if _, err := os.Stat(filepath.Join(f.a.FFmpeg, "lib")); err == nil {
			t.Error("the new FFmpeg's libraries stay")
		}
		if st, _ := os.Stat(ff); runtime.GOOS != "windows" && st.Mode()&0o111 == 0 {
			t.Error("ffmpeg no longer runs")
		}
	}
}

// The engine launcher comes and goes with the server (mediaexec.EngineLauncher):
// back to the old one, or to none when the old server came without it. One of
// another build would be ignored, and every engine would start the whole server.
func TestApplyGoesBackWithTheEngine(t *testing.T) {
	for _, had := range []bool{true, false} {
		body := []byte("un paquet")
		pub, raw, sig := signedRelease(t, "1.1.0", LayoutDeb, body)
		f := newFixture(t, LayoutDeb, raw, sig, body)
		f.a.Keys = []ed25519.PublicKey{pub}
		if filepath.Base(f.a.Engine) != "protoflix-engine" || filepath.Dir(f.a.Engine) != filepath.Dir(f.a.Binary) {
			t.Fatalf("engine at %s", f.a.Engine)
		}
		if had {
			os.WriteFile(f.a.Engine, []byte("ancien moteur"), 0o755)
		}
		f.healthy["1.1.0"] = false
		f.onInst = func() { os.WriteFile(f.a.Engine, []byte("nouveau moteur"), 0o755) }
		if err := f.a.Main(context.Background()); err == nil {
			t.Fatal("no error")
		}
		if res, _ := ReadResult(filepath.Join(f.data, FolderName)); !res.RolledBack {
			t.Fatalf("%+v", res)
		}
		if !had {
			if _, err := os.Stat(f.a.Engine); !errors.Is(err, os.ErrNotExist) {
				t.Error("the new engine launcher stays beside a server that came without it")
			}
			continue
		}
		if got := read(t, f.a.Engine); got != "ancien moteur" {
			t.Errorf("engine: %q", got)
		}
		if st, _ := os.Stat(f.a.Engine); runtime.GOOS != "windows" && st.Mode().Perm() != 0o755 {
			t.Errorf("engine mode %v: the server would not use it", st.Mode())
		}
		if _, err := os.Stat(f.a.Engine + ".previous"); err == nil {
			t.Error("temporary copy left")
		}
	}
}

// install.sh puts the archive's engine launcher in place; an archive from
// before it leaves the old one, of another build, which goes.
func TestTarLayoutEngine(t *testing.T) {
	for _, inArchive := range []bool{true, false} {
		entries := []tar.Header{{Name: "protoflix-1.1.0/", Typeflag: tar.TypeDir, Mode: 0o755},
			{Name: "protoflix-1.1.0/protoflix", Typeflag: tar.TypeReg, Mode: 0o755},
			{Name: "protoflix-1.1.0/install.sh", Typeflag: tar.TypeReg, Mode: 0o755}}
		if inArchive {
			entries = append(entries, tar.Header{Name: "protoflix-1.1.0/protoflix-engine", Typeflag: tar.TypeReg, Mode: 0o755})
		}
		body := tarball(t, entries, "version 1.1.0")
		pub, raw, sig := signedRelease(t, "1.1.0", LayoutTar, body)
		f := newFixture(t, LayoutTar, raw, sig, body)
		f.a.Keys = []ed25519.PublicKey{pub}
		os.WriteFile(f.a.Engine, []byte("version 1.0.0"), 0o755)
		f.onInst = func() { // what install.sh does
			os.WriteFile(f.a.Binary, []byte("version 1.1.0"), 0o755)
			if inArchive {
				os.WriteFile(f.a.Engine, []byte("version 1.1.0"), 0o755)
			}
		}
		if err := f.a.Main(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !inArchive {
			if _, err := os.Stat(f.a.Engine); !errors.Is(err, os.ErrNotExist) {
				t.Error("the old engine launcher stays beside the new server")
			}
			continue
		}
		if got := read(t, f.a.Engine); got != "version 1.1.0" {
			t.Errorf("engine: %q", got)
		}
	}
}

// On a machine that only works for another server (ADR 0020), an update stops
// and starts its worker, never a server it does not run.
func TestApplyOnAWorkerMachineRestartsTheWorker(t *testing.T) {
	body := []byte("un paquet")
	pub, raw, sig := signedRelease(t, "1.1.0", LayoutDeb, body)
	f := newFixture(t, LayoutDeb, raw, sig, body)
	f.a.Keys = []ed25519.PublicKey{pub}
	f.a.Units = []string{workerName}
	if err := f.a.Main(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.ran[1] != "systemctl stop protoflix-worker.service" || slices.ContainsFunc(f.ran, func(c string) bool { return strings.Contains(c, "protoflix.service") }) {
		t.Fatalf("%v", f.ran)
	}
}

// A worker is healthy once it stays up: one that falls back is not.
func TestAWorkerMustStayUp(t *testing.T) {
	defer func(d time.Duration) { workerSteady = d }(workerSteady)
	workerSteady = 1500 * time.Millisecond
	calls := 0
	steady := func(context.Context, string, ...string) error {
		calls++
		if calls < 3 {
			return errors.New("activating")
		}
		return nil
	}
	if err := waitActive(context.Background(), steady, workerName); err != nil || calls < 4 {
		t.Fatalf("%v after %d calls", err, calls)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	flapping := 0
	flap := func(context.Context, string, ...string) error {
		flapping++
		if flapping%2 == 0 {
			return errors.New("auto-restart")
		}
		return nil
	}
	if err := waitActive(ctx, flap, workerName); err == nil {
		t.Fatal("a worker that keeps falling is taken as healthy")
	}
}
