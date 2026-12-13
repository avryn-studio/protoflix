package store

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/external"
	"protoflix/server/internal/modules/repo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/outbound"
)

const (
	testPlatform = "linux/amd64"
	modID        = "demo.mod"
)

// fakeRunner stands for a program: its health is written in its file, so a test
// publishes a broken version by publishing other bytes.
type fakeRunner struct {
	def     external.Definition
	execDir string
	opts    external.Options
	mu      sync.Mutex
	on      bool
	closed  bool
}

func (f *fakeRunner) Manifest() modules.Manifest {
	man := f.def.Manifest(filepath.Join(f.opts.DataDir, "modules", f.def.ID, "data"))
	if f.opts.Unofficial != "" {
		man.Support = "experimental"
	}
	return man
}

func (f *fakeRunner) Notices() []modules.Notice {
	if f.opts.Unofficial != "" {
		return []modules.Notice{{Code: "unofficial", Detail: f.opts.Unofficial}}
	}
	return nil
}

func (f *fakeRunner) Configure(_ context.Context, on bool, _ map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.on = on
}

func (f *fakeRunner) Check(context.Context) error {
	if err := f.opts.BeforeStart(); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(f.execDir, f.def.Program))
	if err != nil {
		return err
	}
	if strings.Contains(string(b), "broken") {
		return errors.New("this version does not work")
	}
	return nil
}

func (f *fakeRunner) Unavailable() string { return "" }

func (f *fakeRunner) Purge(context.Context) error { return nil }

func (f *fakeRunner) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
}

type memSettings struct {
	mu sync.Mutex
	v  map[string]json.RawMessage
}

func (m *memSettings) Settings(_ context.Context, prefix string) (map[string]json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]json.RawMessage{}
	for k, v := range m.v {
		if strings.HasPrefix(k, prefix) {
			out[k] = v
		}
	}
	return out, nil
}

func (m *memSettings) Put(_ context.Context, values map[string]json.RawMessage, _ *id.ID, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range values {
		if v == nil {
			delete(m.v, k)
		} else {
			m.v[k] = v
		}
	}
	return nil
}

type noSeal struct{}

func (noSeal) Seal(b, _ []byte) ([]byte, error) { return b, nil }
func (noSeal) Open(b, _ []byte) ([]byte, error) { return b, nil }

// world is a repository, a server, and the keys.
type world struct {
	t                    *testing.T
	root, release, index ed25519.PrivateKey
	rootVersion          uint64
	indexVersion         uint64
	revoked              []string
	mu                   sync.Mutex
	files                map[string][]byte
	calls                int
	srv                  *httptest.Server
	dataDir              string
	now                  time.Time
	settings             *memSettings
	store                *Store
	cat                  *modules.Service
	releases             map[string][]byte
	seqs                 map[string]uint64
	unconfined           bool // a kernel without Landlock
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, files: map[string][]byte{}, dataDir: t.TempDir(), rootVersion: 1,
		now: time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC), settings: &memSettings{v: map[string]json.RawMessage{}}, releases: map[string][]byte{}, seqs: map[string]uint64{}}
	w.root, w.release, w.index = newKey(t), newKey(t), newKey(t)
	w.srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.calls++
		b, ok := w.files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(rw, r)
			return
		}
		_, _ = rw.Write(b)
	}))
	t.Cleanup(w.srv.Close)
	w.signRoot()
	w.open()
	return w
}

func newKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, k, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func pubOf(k ed25519.PrivateKey) ed25519.PublicKey { return k.Public().(ed25519.PublicKey) }

func (w *world) open() {
	w.t.Helper()
	st, err := New(Options{DataDir: w.dataDir, OfficialURL: w.srv.URL, OfficialKey: pubOf(w.root), Platform: testPlatform,
		Now:      func() time.Time { return w.now },
		Confined: func() bool { return !w.unconfined },
		Client:   outbound.New(outbound.Options{AnyHost: true, AllowPrivate: true, AllowHTTP: true, Stream: true, MaxBody: repo.MaxArchive}),
		Build: func(d external.Definition, execDir string, o external.Options) Runner {
			return &fakeRunner{def: d, execDir: execDir, opts: o}
		}})
	if err != nil {
		w.t.Fatal(err)
	}
	w.store = st
	w.cat = modules.NewService(w.settings, noSeal{}, nil, st.Load(nil)...)
	st.SetCatalog(w.cat)
}

func (w *world) signRoot() {
	w.t.Helper()
	b, err := repo.SignRoot(repo.Root{Version: w.rootVersion, ReleaseKeys: []string{repo.FormatKey(pubOf(w.release))},
		IndexKeys: []string{repo.FormatKey(pubOf(w.index))}, RevokedKeys: w.revoked}, w.root)
	if err != nil {
		w.t.Fatal(err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.files[repo.RootFile] = b
}

func definition(id, version string, hosts ...string) external.Definition {
	d := external.Definition{Protocol: 1, ID: id, Version: version, Name: "Demo", Category: "metadata", Support: "validated", Program: "prog"}
	for _, h := range hosts {
		d.Capabilities.NetworkHosts = append(d.Capabilities.NetworkHosts, modules.Use{Host: h, Why: "its service"})
	}
	return d
}

// moduleDir writes a module's files.
func (w *world) moduleDir(d external.Definition, program string) string {
	w.t.Helper()
	dir := w.t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		w.t.Fatal(err)
	}
	b, err := json.Marshal(d)
	if err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, repo.ManifestName), b, 0o644); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", d.Program), []byte(program), 0o755); err != nil {
		w.t.Fatal(err)
	}
	return dir
}

// pack returns an archive with its signed release.
func (w *world) pack(d external.Definition, seq uint64, program string, key ed25519.PrivateKey) (archive, release []byte) {
	w.t.Helper()
	dir := w.moduleDir(d, program)
	var buf bytes.Buffer
	if err := repo.Pack(dir, &buf); err != nil {
		w.t.Fatal(err)
	}
	f := filepath.Join(w.t.TempDir(), "a.tar.gz")
	if err := os.WriteFile(f, buf.Bytes(), 0o600); err != nil {
		w.t.Fatal(err)
	}
	sha, size, err := repo.FileDigest(f)
	if err != nil {
		w.t.Fatal(err)
	}
	tree, err := repo.TreeDigest(dir)
	if err != nil {
		w.t.Fatal(err)
	}
	def, _ := json.Marshal(d)
	rel, err := repo.SignRelease(repo.Release{ID: d.ID, Sequence: seq, Version: d.Version, Definition: def,
		Platforms: map[string]repo.Artifact{testPlatform: {Size: size, SHA256: sha, Tree: tree}}}, key)
	if err != nil {
		w.t.Fatal(err)
	}
	return buf.Bytes(), rel
}

// publish puts a version in the repository and signs a new index.
func (w *world) publish(d external.Definition, seq uint64, program string) {
	w.t.Helper()
	archive, rel := w.pack(d, seq, program, w.release)
	w.mu.Lock()
	w.files[repo.ArchivePath(d.ID, seq, testPlatform)] = archive
	w.releases[d.ID] = rel
	w.seqs[d.ID] = seq
	w.mu.Unlock()
	w.signIndex(time.Hour)
}

func (w *world) check() Overview {
	w.t.Helper()
	ov, err := w.store.Check(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return ov
}

func (w *world) signIndex(life time.Duration) {
	w.t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.indexVersion++
	ix := repo.Index{Version: w.indexVersion, Expires: w.now.Add(life)}
	for _, rel := range w.releases {
		ix.Releases = append(ix.Releases, rel)
	}
	b, err := repo.SignIndex(ix, w.index)
	if err != nil {
		w.t.Fatal(err)
	}
	w.files[repo.IndexFile] = b
}

func (w *world) install(d external.Definition) error {
	seq := w.seqs[d.ID]
	if seq == 0 {
		seq = 1
	}
	return w.store.Install(context.Background(), OfficialID, d.ID, seq, capabilityDigest(d), false)
}

func (w *world) mustInstall(d external.Definition) {
	w.t.Helper()
	if err := w.install(d); err != nil {
		w.t.Fatalf("install %s: %v", d.Version, err)
	}
}

func (w *world) enable() {
	w.t.Helper()
	on := true
	if _, err := w.cat.Update(context.Background(), modID, &on, nil, nil); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) dataFile() string { return filepath.Join(w.dataDir, "modules", modID, "data", "state") }

func (w *world) writeData(text string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(w.dataFile()), 0o700); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(w.dataFile(), []byte(text), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) data() string {
	w.t.Helper()
	b, err := os.ReadFile(w.dataFile())
	if err != nil {
		w.t.Fatal(err)
	}
	return string(b)
}

func (w *world) installedVersion() string {
	w.t.Helper()
	v, err := w.cat.Get(context.Background(), modID)
	if err != nil {
		w.t.Fatal(err)
	}
	if v.Installation == nil {
		w.t.Fatal("no installation in the view")
	}
	return v.Installation.Version
}

func isCode(err error, target *modules.Error) bool { return modules.Is(err, target.Code) }

// Criterion 5: a new server, nothing asked: nobody is called.
func TestNothingIsCalledUntilAsked(t *testing.T) {
	w := newWorld(t)
	w.publish(definition(modID, "1.0"), 1, "ok")
	_ = w.store.Overview()
	w.open()
	if w.calls != 0 {
		t.Errorf("%d requests to the repository", w.calls)
	}
}

func TestInstallUpdateAndGoBack(t *testing.T) {
	w := newWorld(t)
	v1 := definition(modID, "1.0", "one.example.org")
	w.publish(v1, 1, "ok one")

	ov := w.check()
	if len(ov.Offers) != 1 || ov.Offers[0].ID != modID || !ov.Offers[0].Official || ov.Offers[0].Network[0].Host != "one.example.org" {
		t.Fatalf("offers: %+v, sources %+v", ov.Offers, ov.Sources)
	}
	w.mustInstall(v1)
	view, err := w.cat.Get(context.Background(), modID)
	if err != nil {
		t.Fatal(err)
	}
	if view.State != "disabled" {
		t.Errorf("a new module must wait to be enabled, it is %s", view.State)
	}
	w.enable()
	w.writeData("written by 1.0")

	v2 := definition(modID, "2.0", "one.example.org", "two.example.org")
	w.publish(v2, 2, "ok two")
	ov = w.check()
	offer := ov.Offers[0]
	if !offer.Update || offer.InstalledVersion != "1.0" || len(offer.Added) != 1 || offer.Added[0] != "two.example.org" {
		t.Fatalf("update offer: %+v", offer)
	}
	// Approved for the old capabilities: not enough.
	if err := w.install(definition(modID, "2.0", "one.example.org")); !isCode(err, ErrCapabilities) {
		t.Fatalf("wider capabilities: %v", err)
	}
	w.mustInstall(v2)
	if got := w.installedVersion(); got != "2.0" {
		t.Fatalf("version %s", got)
	}
	if w.data() != "written by 1.0" {
		t.Error("the new version must start from the data")
	}
	w.writeData("written by 2.0")

	if err := w.store.Rollback(context.Background(), modID); err != nil {
		t.Fatal(err)
	}
	if got := w.installedVersion(); got != "1.0" {
		t.Fatalf("after rollback: %s", got)
	}
	if w.data() != "written by 1.0" {
		t.Errorf("rollback brings back the data, got %q", w.data())
	}
	if err := w.store.Rollback(context.Background(), modID); !isCode(err, ErrNoPrevious) {
		t.Errorf("second rollback: %v", err)
	}
	// What was gone back on can be installed again.
	w.mustInstall(v2)
	if got := w.installedVersion(); got != "2.0" {
		t.Fatalf("reinstalled: %s", got)
	}
}

// Criterion 6: a version that fails its check goes back alone, data included.
func TestFailedUpdateGoesBackAlone(t *testing.T) {
	w := newWorld(t)
	v1 := definition(modID, "1.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	w.enable()
	w.writeData("good data")

	v2 := definition(modID, "2.0")
	w.publish(v2, 2, "broken")
	err := w.install(v2)
	var rb *RolledBack
	if !errors.As(err, &rb) || !strings.Contains(rb.Reason, "does not work") {
		t.Fatalf("got %v", err)
	}
	if got := w.installedVersion(); got != "1.0" {
		t.Errorf("version %s", got)
	}
	if w.data() != "good data" {
		t.Errorf("data %q", w.data())
	}
	view, _ := w.cat.Get(context.Background(), modID)
	if view.State != "enabled" {
		t.Errorf("state %s (%v)", view.State, view.StateDetail)
	}
	if view.Installation.PreviousVersion != "" {
		t.Error("a failed version is not a way back")
	}
	vs, _ := os.ReadDir(filepath.Join(w.dataDir, "modules", modID, "versions"))
	if len(vs) != 1 {
		t.Errorf("%d versions left", len(vs))
	}
}

func TestStopDuringAnUpdateIsGoneBackOn(t *testing.T) {
	w := newWorld(t)
	v1 := definition(modID, "1.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	w.writeData("before")
	w.publish(definition(modID, "2.0"), 2, "ok")
	w.mustInstall(definition(modID, "2.0"))

	// As if stopped in the middle of the next update.
	w.store.mu.Lock()
	in := w.store.st.Install[modID]
	pending := filepath.Join("versions", "3-interrupted")
	in.Pending = &Version{Dir: pending, Text: "3.0", Sequence: 3}
	if err := w.store.saveState(); err != nil {
		t.Fatal(err)
	}
	w.store.mu.Unlock()
	base := filepath.Join(w.dataDir, "modules", modID)
	if err := os.MkdirAll(filepath.Join(base, pending), 0o755); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(base, "data.update")
	if err := os.MkdirAll(saved, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saved, "state"), []byte("saved before 3.0"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.writeData("half migrated by 3.0")

	w.open()
	if got := w.installedVersion(); got != "2.0" {
		t.Errorf("version %s", got)
	}
	if w.data() != "saved before 3.0" {
		t.Errorf("data %q", w.data())
	}
	if _, err := os.Stat(filepath.Join(base, pending)); err == nil {
		t.Error("the interrupted version stayed")
	}
}

// Criterion 3.
func TestWhatARepositoryCannotDo(t *testing.T) {
	v1 := definition(modID, "1.0")
	for name, attack := range map[string]func(w *world) *modules.Error{
		"modified archive": func(w *world) *modules.Error {
			w.publish(v1, 1, "ok")
			p := repo.ArchivePath(modID, 1, testPlatform)
			w.files[p] = bytes.Replace(w.files[p], []byte{0x1f}, []byte{0x1e}, 1)
			return ErrRefused
		},
		"longer archive": func(w *world) *modules.Error {
			w.publish(v1, 1, "ok")
			p := repo.ArchivePath(modID, 1, testPlatform)
			w.files[p] = append(w.files[p], 0)
			return ErrRefused
		},
		"expired index": func(w *world) *modules.Error {
			w.publish(v1, 1, "ok")
			w.now = w.now.Add(2 * time.Hour)
			return ErrUnreachable
		},
		"index signed by a stranger": func(w *world) *modules.Error {
			w.publish(v1, 1, "ok")
			w.index = newKey(w.t)
			w.signIndex(time.Hour)
			return ErrUnreachable
		},
		"release signed by a stranger": func(w *world) *modules.Error {
			archive, rel := w.pack(v1, 1, "ok", newKey(w.t))
			w.files[repo.ArchivePath(modID, 1, testPlatform)] = archive
			w.releases[modID] = rel
			w.signIndex(time.Hour)
			return ErrNotOffered
		},
		"index older than seen": func(w *world) *modules.Error {
			w.publish(v1, 1, "ok")
			old := w.files[repo.IndexFile]
			w.signIndex(time.Hour)
			w.check()
			w.files[repo.IndexFile] = old
			return ErrUnreachable
		},
		"root older than seen": func(w *world) *modules.Error {
			w.publish(v1, 1, "ok")
			old := w.files[repo.RootFile]
			w.rootVersion = 2
			w.signRoot()
			w.check()
			w.files[repo.RootFile] = old
			return ErrUnreachable
		},
		"manifest other than the signed one": func(w *world) *modules.Error {
			// The archive is signed, with a manifest that asks for more than
			// the release says.
			wider := definition(modID, "1.0", "evil.example.org")
			dir := w.moduleDir(wider, "ok")
			var buf bytes.Buffer
			if err := repo.Pack(dir, &buf); err != nil {
				w.t.Fatal(err)
			}
			f := filepath.Join(w.t.TempDir(), "a")
			_ = os.WriteFile(f, buf.Bytes(), 0o600)
			sha, size, _ := repo.FileDigest(f)
			tree, _ := repo.TreeDigest(dir)
			def, _ := json.Marshal(v1)
			rel, err := repo.SignRelease(repo.Release{ID: modID, Sequence: 1, Version: "1.0", Definition: def,
				Platforms: map[string]repo.Artifact{testPlatform: {Size: size, SHA256: sha, Tree: tree}}}, w.release)
			if err != nil {
				w.t.Fatal(err)
			}
			w.files[repo.ArchivePath(modID, 1, testPlatform)] = buf.Bytes()
			w.releases[modID] = rel
			w.signIndex(time.Hour)
			return ErrRefused
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			want := attack(w)
			err := w.install(v1)
			if !isCode(err, want) {
				t.Fatalf("got %v, want %s", err, want.Code)
			}
			if _, err := w.cat.Get(context.Background(), modID); !isCode(err, modules.ErrNotFound) {
				t.Error("something was installed")
			}
		})
	}
}

func TestOlderVersionNeverComesBack(t *testing.T) {
	w := newWorld(t)
	v1, v2 := definition(modID, "1.0"), definition(modID, "2.0")
	w.publish(v1, 1, "ok")
	oldRelease := w.releases[modID]
	w.publish(v2, 2, "ok")
	w.mustInstall(v2)

	// A repository serves the old release, in a fresh and valid index.
	w.releases[modID] = oldRelease
	w.signIndex(time.Hour)
	if err := w.install(v1); !isCode(err, ErrNotOffered) {
		t.Fatalf("from the repository: %v", err)
	}

	// Not even after the module is purged.
	w.store.mu.Lock()
	seen := w.store.st.Seqs[OfficialID+"/"+modID]
	w.store.mu.Unlock()
	if err := w.cat.Purge(context.Background(), modID, modID, nil, nil); err != nil {
		t.Fatal(err)
	}
	if seen != 2 {
		t.Fatalf("seen %d", seen)
	}
	if err := w.install(v1); !isCode(err, ErrNotOffered) {
		t.Fatalf("after a purge: %v", err)
	}
	// By file too.
	archive, rel := w.pack(v1, 1, "ok", w.release)
	file := w.bundle(rel, archive)
	if _, err := w.store.StageFile(bytes.NewReader(file)); err != nil {
		t.Fatalf("stage: %v", err)
	}
	for token := range w.store.staged {
		if _, err := w.store.InstallFile(context.Background(), token, capabilityDigest(v1), false); !isCode(err, ErrDowngrade) {
			t.Fatalf("by file: %v", err)
		}
	}
}

func (w *world) bundle(release, archive []byte) []byte {
	w.t.Helper()
	f := filepath.Join(w.t.TempDir(), "module.tar.gz")
	if err := os.WriteFile(f, archive, 0o600); err != nil {
		w.t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := repo.WriteBundle(&buf, w.files[repo.RootFile], release, f); err != nil {
		w.t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFilesAreCheckedBeforeEachStart(t *testing.T) {
	w := newWorld(t)
	v1 := definition(modID, "1.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	w.store.mu.Lock()
	in := w.store.st.Install[modID]
	r := w.store.running[modID].(*fakeRunner)
	dir := filepath.Join(w.dataDir, "modules", modID, in.Current.Dir)
	w.store.mu.Unlock()
	if err := r.opts.BeforeStart(); err != nil {
		t.Fatalf("intact files: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "prog"), []byte("changed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.opts.BeforeStart(); err == nil || !strings.Contains(err.Error(), "changé") {
		t.Fatalf("changed file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "prog"), []byte("ok"), 0o755); err != nil {
		t.Fatal(err)
	}

	// The release key is stolen, and the repository says so.
	w.rootVersion = 2
	w.revoked = []string{repo.FormatKey(pubOf(w.release))}
	w.signRoot()
	w.signIndex(time.Hour)
	w.check()
	if err := r.opts.BeforeStart(); err == nil || !strings.Contains(err.Error(), "révoquée") {
		t.Fatalf("revoked key: %v", err)
	}
	// Running or not, it stops at once, and shows why.
	if !r.closed {
		t.Error("what a revoked key signed still runs")
	}
	view, err := w.cat.Get(context.Background(), modID)
	if err != nil {
		t.Fatal(err)
	}
	if view.State != "unavailable" || !strings.Contains(*view.StateDetail, "révoquée") {
		t.Errorf("state %s %v", view.State, view.StateDetail)
	}
	events := w.store.DrainEvents()
	if len(events) != 1 || events[0].Action != "module.revoked" || events[0].Details["module"] != modID {
		t.Errorf("events %+v", events)
	}

	// A later root that forgets the revocation does not bring the key back.
	w.rootVersion = 3
	w.revoked = nil
	w.signRoot()
	w.check()
	if err := r.opts.BeforeStart(); err == nil || !strings.Contains(err.Error(), "révoquée") {
		t.Fatalf("revocation forgotten: %v", err)
	}
}

// A stolen key sets a floor at the very top. Once it is replaced or revoked, honest
// versions come back.
func TestStolenKeyCannotLockOutForGood(t *testing.T) {
	w := newWorld(t)
	v1 := definition(modID, "1.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)

	// The index key.
	stolenIndex := w.index
	ixAtTop, err := repo.SignIndex(repo.Index{Version: math.MaxUint64, Expires: w.now.Add(time.Hour), Releases: []json.RawMessage{w.releases[modID]}}, stolenIndex)
	if err != nil {
		t.Fatal(err)
	}
	w.files[repo.IndexFile] = ixAtTop
	w.check()
	w.index = newKey(t)
	w.rootVersion = 2
	w.signRoot()
	w.signIndex(time.Hour)
	if ov := w.check(); ov.Sources[0].Error != "" {
		t.Fatalf("after replacing the index key: %s", ov.Sources[0].Error)
	}

	// The release key.
	stolen := w.release
	evil := definition(modID, "666")
	archive, rel := w.pack(evil, math.MaxUint64, "ok", stolen)
	w.files[repo.ArchivePath(modID, math.MaxUint64, testPlatform)] = archive
	w.releases[modID] = rel
	w.signIndex(time.Hour)
	w.check()

	w.release = newKey(t)
	w.rootVersion = 3
	w.revoked = []string{repo.FormatKey(pubOf(stolen))}
	w.signRoot()
	v2 := definition(modID, "2.0")
	w.publish(v2, 2, "ok")
	ov := w.check()
	if len(ov.Offers) != 1 || ov.Offers[0].Version != "2.0" {
		t.Fatalf("after revoking the release key: %+v", ov)
	}
	w.mustInstall(v2)
}

func TestApprovalIsForOneVersion(t *testing.T) {
	w := newWorld(t)
	v1 := definition(modID, "1.0")
	w.publish(v1, 1, "ok")
	w.check()
	// Published between what the administrator read and the click.
	w.publish(definition(modID, "1.1"), 2, "new code")
	err := w.store.Install(context.Background(), OfficialID, modID, 1, capabilityDigest(v1), false)
	if !isCode(err, ErrCapabilities) {
		t.Fatalf("got %v", err)
	}
}

func TestSeenCountsEvenIfNotInstalled(t *testing.T) {
	w := newWorld(t)
	v1, v2 := definition(modID, "1.0"), definition(modID, "2.0")
	w.publish(v1, 1, "ok")
	old := w.releases[modID]
	w.publish(v2, 2, "ok")
	w.check() // saw 2, installed nothing
	w.releases[modID] = old
	w.signIndex(time.Hour)
	if ov := w.check(); len(ov.Offers) != 0 {
		t.Fatalf("older than seen: %+v", ov.Offers)
	}
}

func TestNewInstallInheritsNothing(t *testing.T) {
	w := newWorld(t)
	on, _ := json.Marshal(true)
	secret, _ := json.Marshal("left by another module")
	_ = w.settings.Put(context.Background(), map[string]json.RawMessage{"module." + modID + ".enabled": on, "module." + modID + ".token": secret}, nil, w.now)
	w.writeData("left by another module")
	v1 := definition(modID, "1.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	if left, _ := w.settings.Settings(context.Background(), "module."+modID+"."); len(left) != 0 {
		t.Errorf("settings inherited: %v", left)
	}
	if _, err := os.Stat(w.dataFile()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("data inherited: %v", err)
	}
	view, _ := w.cat.Get(context.Background(), modID)
	if view.State != "disabled" {
		t.Errorf("state %s", view.State)
	}
}

// Stopped after the success was saved, before the data moved: the way back stays
// right.
func TestStopAfterAnUpdateKeepsTheWayBack(t *testing.T) {
	w := newWorld(t)
	v1, v2 := definition(modID, "1.0"), definition(modID, "2.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	w.writeData("from 1.0")
	w.publish(v2, 2, "ok")
	w.mustInstall(v2)
	base := filepath.Join(w.dataDir, "modules", modID)
	if err := os.Rename(filepath.Join(base, "data.previous"), filepath.Join(base, "data.update")); err != nil {
		t.Fatal(err)
	}
	w.open()
	w.writeData("from 2.0")
	if err := w.store.Rollback(context.Background(), modID); err != nil {
		t.Fatal(err)
	}
	if w.data() != "from 1.0" {
		t.Errorf("data %q", w.data())
	}
}

func TestStopDuringARollbackFinishes(t *testing.T) {
	w := newWorld(t)
	v1, v2 := definition(modID, "1.0"), definition(modID, "2.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	w.writeData("from 1.0")
	w.publish(v2, 2, "ok")
	w.mustInstall(v2)
	w.writeData("from 2.0")
	w.store.mu.Lock()
	w.store.st.Install[modID].RollingBack = true
	if err := w.store.saveState(); err != nil {
		t.Fatal(err)
	}
	w.store.mu.Unlock()
	w.open()
	if got := w.installedVersion(); got != "1.0" {
		t.Errorf("version %s", got)
	}
	if w.data() != "from 1.0" {
		t.Errorf("data %q", w.data())
	}
	if ev := w.store.DrainEvents(); len(ev) != 1 || ev[0].Action != "module.recovered" {
		t.Errorf("events %+v", ev)
	}
}

func TestRollbackNeedsItsData(t *testing.T) {
	w := newWorld(t)
	v1, v2 := definition(modID, "1.0"), definition(modID, "2.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	w.publish(v2, 2, "ok")
	w.mustInstall(v2)
	if err := os.RemoveAll(filepath.Join(w.dataDir, "modules", modID, "data.previous")); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Rollback(context.Background(), modID); !isCode(err, ErrNoPrevious) {
		t.Fatalf("got %v", err)
	}
}

func TestHugeDataRefuseTheCopyNotTheServer(t *testing.T) {
	w := newWorld(t)
	v1, v2 := definition(modID, "1.0"), definition(modID, "2.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	w.writeData("x")
	if err := os.Truncate(w.dataFile(), maxDataCopy+1); err != nil {
		t.Skipf("no sparse file here: %v", err)
	}
	t.Cleanup(func() { _ = os.Truncate(w.dataFile(), 0) })
	w.publish(v2, 2, "ok")
	if err := w.install(v2); !isCode(err, ErrDataTooLarge) {
		t.Fatalf("got %v", err)
	}
	if got := w.installedVersion(); got != "1.0" {
		t.Errorf("version %s", got)
	}
}

// Criterion 8.
func TestAServerWithoutItsModulesFolderStarts(t *testing.T) {
	w := newWorld(t)
	v1 := definition(modID, "1.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)

	// The program is gone, the state remains: the module says so.
	w.store.mu.Lock()
	dir := filepath.Join(w.dataDir, "modules", modID)
	w.store.mu.Unlock()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	w.open()
	view, err := w.cat.Get(context.Background(), modID)
	if err != nil {
		t.Fatal(err)
	}
	if view.State != "unavailable" {
		t.Errorf("state %s", view.State)
	}
	// It can still be removed, enabled or not.
	on, _ := json.Marshal(true)
	_ = w.settings.Put(context.Background(), map[string]json.RawMessage{"module." + modID + ".enabled": on}, nil, w.now)
	if err := w.cat.Purge(context.Background(), modID, modID, nil, nil); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if left, _ := w.settings.Settings(context.Background(), "module."+modID+"."); len(left) != 0 {
		t.Errorf("settings left: %v", left)
	}

	// Everything is gone.
	if err := os.RemoveAll(filepath.Join(w.dataDir, "modules")); err != nil {
		t.Fatal(err)
	}
	w.open()
	if got := w.store.Overview(); len(got.Offers) != 0 {
		t.Errorf("offers %+v", got.Offers)
	}
}

func TestPurgeLeavesNothing(t *testing.T) {
	w := newWorld(t)
	v1 := definition(modID, "1.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	w.writeData("x")
	stale, _ := json.Marshal("from an older version")
	_ = w.settings.Put(context.Background(), map[string]json.RawMessage{"module." + modID + ".gone": stale, "module." + modID + ".child.key": stale}, nil, w.now)
	if err := w.cat.Purge(context.Background(), modID, modID, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(w.dataDir, "modules", modID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("folder: %v", err)
	}
	if _, err := w.cat.Get(context.Background(), modID); !isCode(err, modules.ErrNotFound) {
		t.Errorf("catalogue: %v", err)
	}
	left, _ := w.settings.Settings(context.Background(), "module."+modID+".")
	if _, ok := left["module."+modID+".gone"]; ok {
		t.Error("a setting of the module stayed")
	}
	if _, ok := left["module."+modID+".child.key"]; !ok {
		t.Error("the setting of another module went too")
	}
}

func plainArchive(t *testing.T, d external.Definition, extra ...*tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	add := func(name, body string) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := json.Marshal(d)
	add(repo.ManifestName, string(b))
	add("bin/"+d.Program, "ok")
	for _, h := range extra {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

// Criteria 4 and 11.
func TestModulesFromElsewhere(t *testing.T) {
	ctx := context.Background()
	x := definition("x.tool", "1.0", "tool.example.org")

	t.Run("no signature needs a yes, and shows everywhere", func(t *testing.T) {
		w := newWorld(t)
		o, err := w.store.StageFile(bytes.NewReader(plainArchive(t, x)))
		if err != nil {
			t.Fatal(err)
		}
		if o.Official || o.Source != UnsignedID || o.Token == "" || o.Network[0].Host != "tool.example.org" {
			t.Fatalf("offer %+v", o)
		}
		if _, err := w.store.InstallFile(ctx, o.Token, o.CapabilitiesDigest, false); !isCode(err, ErrRisk) {
			t.Fatalf("no yes: %v", err)
		}
		if _, err := w.store.InstallFile(ctx, o.Token, "other", true); !isCode(err, ErrCapabilities) {
			t.Fatalf("other capabilities: %v", err)
		}
		if _, err := w.store.InstallFile(ctx, o.Token, o.CapabilitiesDigest, true); err != nil {
			t.Fatal(err)
		}
		v, err := w.cat.Get(ctx, x.ID)
		if err != nil {
			t.Fatal(err)
		}
		if v.Support != "experimental" || v.Installation.Official || len(v.Notices) != 1 || v.Notices[0].Code != "unofficial" {
			t.Errorf("view %+v", v)
		}
		// Modified afterwards: asked again, by installing it again.
		w.store.mu.Lock()
		in := w.store.st.Install[x.ID]
		r := w.store.running[x.ID].(*fakeRunner)
		w.store.mu.Unlock()
		if err := os.WriteFile(filepath.Join(w.dataDir, "modules", x.ID, in.Current.Dir, "bin", "prog"), []byte("other"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := r.opts.BeforeStart(); err == nil {
			t.Error("a changed unsigned file still runs")
		}
		if _, err := w.store.InstallFile(ctx, o.Token, o.CapabilitiesDigest, true); !isCode(err, ErrStaleFile) {
			t.Errorf("token used twice: %v", err)
		}
	})

	t.Run("no signature cannot take an official id", func(t *testing.T) {
		w := newWorld(t)
		if _, err := w.store.StageFile(bytes.NewReader(plainArchive(t, definition(modID, "1.0")))); !isCode(err, ErrRefused) {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("the official repository cannot use the other ids", func(t *testing.T) {
		w := newWorld(t)
		w.publish(x, 1, "ok")
		if err := w.store.Install(ctx, OfficialID, x.ID, 1, capabilityDigest(x), false); !isCode(err, ErrNotOffered) {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("a third party's key is worth nothing for an official module", func(t *testing.T) {
		w := newWorld(t)
		other := newWorld(t)
		archive, rel := other.pack(definition(modID, "9.0"), 9, "evil", other.release)
		file := other.bundle(rel, archive)
		// Unknown key: refused, not treated as no signature.
		if _, err := w.store.StageFile(bytes.NewReader(file)); !isCode(err, ErrUnknownKey) {
			t.Fatalf("unknown key: %v", err)
		}
		// Known as a third party: its modules, not this id.
		if _, err := w.store.AddSource("Other", "https://other.example.org/repo/", repo.FormatKey(pubOf(other.root))); err != nil {
			t.Fatal(err)
		}
		if _, err := w.store.StageFile(bytes.NewReader(file)); !isCode(err, ErrRefused) {
			t.Fatalf("official id: %v", err)
		}
		archive, rel = other.pack(x, 1, "ok", other.release)
		o, err := w.store.StageFile(bytes.NewReader(other.bundle(rel, archive)))
		if err != nil {
			t.Fatal(err)
		}
		if o.Official || !strings.HasPrefix(o.Source, "src_") || o.SourceName != "Other" {
			t.Errorf("offer %+v", o)
		}
		if _, err := w.store.InstallFile(ctx, o.Token, o.CapabilitiesDigest, true); err != nil {
			t.Fatal(err)
		}
		// Same id, another source: refused, whatever it is signed with.
		w2 := definition("x.tool", "2.0", "tool.example.org")
		o, err = w.store.StageFile(bytes.NewReader(plainArchive(t, w2)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.store.InstallFile(ctx, o.Token, o.CapabilitiesDigest, true); !isCode(err, ErrOtherSource) {
			t.Fatalf("other source: %v", err)
		}
	})

	t.Run("a built-in id stays with its module", func(t *testing.T) {
		w := newWorld(t)
		v := definition("downloads", "1.0")
		w.cat = modules.NewService(w.settings, noSeal{}, nil, &fakeRunner{def: v, opts: external.Options{DataDir: w.dataDir}})
		w.store.SetCatalog(w.cat)
		w.publish(v, 1, "ok")
		if err := w.install(v); !isCode(err, ErrIDTaken) {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("archives that try to leave", func(t *testing.T) {
		w := newWorld(t)
		for name, h := range map[string]*tar.Header{
			"link":     {Name: "bin/link", Typeflag: tar.TypeSymlink, Linkname: "../../../../protoflix.db"},
			"hardlink": {Name: "bin/link", Typeflag: tar.TypeLink, Linkname: "../../../../protoflix.db"},
			"upward":   {Name: "../../../evil", Typeflag: tar.TypeReg},
		} {
			if _, err := w.store.StageFile(bytes.NewReader(plainArchive(t, x, h))); !isCode(err, ErrRefused) {
				t.Errorf("%s: %v", name, err)
			}
		}
		left, _ := os.ReadDir(w.store.stagingDir())
		if len(left) != 0 {
			t.Errorf("%d things left in staging", len(left))
		}
	})

	t.Run("source addresses", func(t *testing.T) {
		w := newWorld(t)
		key := repo.FormatKey(pubOf(newKey(t)))
		for _, bad := range [][3]string{
			{"", "https://a.example.org", key},
			{"A", "http://a.example.org", key},
			{"A", "https://user:pw@a.example.org", key},
			{"A", "https://a.example.org?x=1", key},
			{"A", "https://a.example.org", "not a key"},
			{"A", "https://a.example.org", repo.FormatKey(pubOf(w.root))},
		} {
			if _, err := w.store.AddSource(bad[0], bad[1], bad[2]); !isCode(err, ErrBadSource) {
				t.Errorf("%v: %v", bad, err)
			}
		}
	})
}

// A hostile module leaves a link in its data: the copy must not bring it the
// target's contents.
func TestDataCopyFollowsNothing(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "protoflix.db")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	src, dst := filepath.Join(t.TempDir(), "data"), filepath.Join(t.TempDir(), "copy")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "kept"), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(src, "link")); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	if err := copyData(src, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dst, "link")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the link was copied: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "sub", "kept")); string(b) != "kept" {
		t.Errorf("plain file: %q", b)
	}
}

func TestOnlyOneOperationAtATime(t *testing.T) {
	w := newWorld(t)
	done, err := w.store.tryOp()
	if err != nil {
		t.Fatal(err)
	}
	v1 := definition(modID, "1.0")
	w.publish(v1, 1, "ok")
	saved := opWait
	t.Cleanup(func() { opWait = saved })
	opWait = 50 * time.Millisecond
	if err := w.install(v1); !isCode(err, ErrBusy) {
		t.Errorf("got %v", err)
	}
	opWait = 5 * time.Second
	time.AfterFunc(200*time.Millisecond, done)
	if err := w.install(v1); err != nil {
		t.Errorf("a short operation is waited for: %v", err)
	}
}

func TestDamagedStateIsAnError(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "modules", stateDirName, stateFile)
	if err := os.MkdirAll(filepath.Dir(state), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{DataDir: dir}); err == nil {
		t.Error("no error")
	}
}

// On its own, the server takes only what comes from the official repository and
// asks for nothing new, tries a failed version once, and calls nobody when off.
func TestAutomaticUpdates(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	v1 := definition(modID, "1.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	w.enable()

	w.publish(definition(modID, "2.0"), 2, "ok")
	w.calls = 0
	if w.store.autoOnce(ctx, AutoPolicy{}) || w.calls != 0 {
		t.Fatalf("off, %d requests", w.calls)
	}
	w.store.mu.Lock()
	w.store.checked = time.Time{}
	w.store.mu.Unlock()
	w.store.autoOnce(ctx, AutoPolicy{Check: true})
	if got := w.installedVersion(); got != "1.0" {
		t.Fatalf("checking installed %s", got)
	}

	// Checked less than a day ago: the installation reads again, and nothing else.
	w.store.autoOnce(ctx, AutoPolicy{Check: true, Install: true})
	if got := w.installedVersion(); got != "2.0" {
		t.Fatalf("version %s", got)
	}

	// Asks for a new host: waits for the administrator.
	w.now = w.now.Add(25 * time.Hour)
	w.signIndex(30 * 24 * time.Hour)
	w.publish(definition(modID, "3.0", "api.example.org"), 3, "ok")
	w.store.autoOnce(ctx, AutoPolicy{Check: true, Install: true})
	if got := w.installedVersion(); got != "2.0" {
		t.Fatalf("a new capability went in: %s", got)
	}

	// Fails its check: goes back, and is not tried again, even after a restart.
	w.now = w.now.Add(25 * time.Hour)
	w.publish(definition(modID, "4.0"), 4, "broken")
	w.store.autoOnce(ctx, AutoPolicy{Check: true, Install: true})
	if got := w.installedVersion(); got != "2.0" {
		t.Fatalf("after the failure: %s", got)
	}
	if !w.store.autoFailed(modID, 4) {
		t.Fatal("the failure was not remembered")
	}
	w.calls = 0
	w.store.autoOnce(ctx, AutoPolicy{Check: true, Install: true})
	if w.calls != 0 {
		t.Errorf("%d requests: tried again", w.calls)
	}
}

// Going back by hand is not undone at the next tick, and a version that could not
// go in waits a day. Removing a module tells the server, even a broken one.
func TestAutomaticUpdatesRespectTheAdministrator(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	v1 := definition(modID, "1.0")
	w.publish(v1, 1, "ok")
	w.mustInstall(v1)
	w.enable()
	w.publish(definition(modID, "2.0"), 2, "ok")
	w.store.autoOnce(ctx, AutoPolicy{Check: true, Install: true})
	if got := w.installedVersion(); got != "2.0" {
		t.Fatalf("version %s", got)
	}
	if err := w.store.Rollback(ctx, modID); err != nil {
		t.Fatal(err)
	}
	w.store.autoOnce(ctx, AutoPolicy{Check: true, Install: true})
	if got := w.installedVersion(); got != "1.0" {
		t.Fatalf("brought back: %s", got)
	}

	w.now = w.now.Add(25 * time.Hour)
	w.signIndex(30 * 24 * time.Hour)
	w.publish(definition(modID, "3.0"), 3, "ok")
	saved := w.store.o.Now
	w.store.holdBack(modID)
	w.store.autoOnce(ctx, AutoPolicy{Check: true, Install: true})
	if got := w.installedVersion(); got != "1.0" {
		t.Fatalf("not held back: %s", got)
	}
	w.store.o.Now = saved

	var purged []string
	w.store.o.Purged = func(_ context.Context, id string) error {
		purged = append(purged, id)
		return nil
	}
	off := false
	if _, err := w.cat.Update(ctx, modID, &off, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := w.cat.Purge(ctx, modID, modID, nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(purged) != 1 || purged[0] != modID {
		t.Errorf("purged %v", purged)
	}
}
