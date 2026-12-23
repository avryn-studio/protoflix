package downloads

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/debrid"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	libstore "protoflix/server/internal/library/sqlstore"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/outbound"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/storage"
	"protoflix/server/migrations"
)

type fakeDebrid struct{}

func (fakeDebrid) Connect(context.Context, string, string) (string, debrid.Account, error) {
	return "tok", debrid.Account{Name: "a"}, nil
}
func (fakeDebrid) Unlock(context.Context, string, string) (string, error) { return "", nil }
func (fakeDebrid) SubmitMagnet(context.Context, string, string) (string, debrid.Torrent, error) {
	return "r", debrid.Torrent{}, nil
}
func (fakeDebrid) Torrent(context.Context, string, string) (debrid.Torrent, error) {
	return debrid.Torrent{Link: "https://example.test/x"}, nil
}

// memStore keeps rows in memory: the rules are what is tested here. Locked:
// the names are recognised in the background (guess.go), whose guesses go to
// their own map, so that tests may read rows as they are.
type memStore struct {
	mu      sync.Mutex
	rows    map[id.ID]Download
	guesses map[id.ID]Guess
	seal    map[id.ID][]byte
	acc     *Account
	tok     []byte
	facts   map[string]*HosterFact
}

func (m *memStore) Insert(_ context.Context, d Download, s []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[d.ID], m.seal[d.ID] = d, s
	return nil
}
func (m *memStore) Get(_ context.Context, i id.ID) (Download, []byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.rows[i]
	if !ok {
		return d, nil, ErrNotFound
	}
	if g, ok := m.guesses[i]; ok {
		d.Guess = g
	}
	return d, m.seal[i], nil
}
func (m *memStore) List(_ context.Context, owner *id.ID) ([]Download, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Download{}
	for _, d := range m.rows {
		if owner == nil || d.Owner == *owner {
			if g, ok := m.guesses[d.ID]; ok {
				d.Guess = g
			}
			out = append(out, d)
		}
	}
	return out, nil
}

// Update leaves the guess as it was, as the SQL store does.
func (m *memStore) Update(_ context.Context, d Download) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[d.ID] = d
	return nil
}
func (m *memStore) Delete(_ context.Context, i id.ID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, i)
	return nil
}
func (m *memStore) SetGuess(_ context.Context, i id.ID, g Guess) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.rows[i]; !ok {
		return ErrNotFound
	}
	if m.guesses == nil {
		m.guesses = map[id.ID]Guess{}
	}
	m.guesses[i] = g
	return nil
}
func (m *memStore) Account(context.Context, string) (Account, []byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.acc == nil {
		return Account{}, nil, ErrNotFound
	}
	return *m.acc, m.tok, nil
}
func (m *memStore) PutAccount(_ context.Context, a Account, s []byte, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a.Token = ""
	m.acc, m.tok = &a, s
	return nil
}
func (m *memStore) DeleteAccount(context.Context, string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.acc = nil
	return nil
}

type env struct {
	t        *testing.T
	ctx      context.Context
	s        *Service
	store    *memStore
	libs     *library.Service
	admin    identity.Principal
	adult    identity.Principal
	lib      library.Library
	root     string
	incoming string
}

// migratedBase is a base with every migration, made once for the package's
// tests: each one starts from a copy (about a hundred tests, each running the
// migrations, took more than the ten minutes of go test under the race
// detector).
var migratedBase = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "pf-downloads-base-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "d.db")
	mg, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		return nil, err
	}
	_, err = mg.Up(context.Background())
	if cerr := mg.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path + "-wal"); err == nil {
		return nil, errors.New("the migrated base kept a WAL file: a copy would miss part of it")
	}
	return os.ReadFile(path)
})

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	data := t.TempDir()
	path := filepath.Join(data, "d.db")
	base, err := migratedBase()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, base, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	q, err := jobs.NewQueue(db, jobs.QueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	libs := library.NewService(libstore.New(db), library.Options{DataDir: data})
	e := &env{t: t, ctx: ctx, store: &memStore{rows: map[id.ID]Download{}, seal: map[id.ID][]byte{}},
		admin:    identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.AgeNone}},
		adult:    identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.AgeNone, DownloadsAllowed: true}},
		incoming: filepath.Join(data, "downloads"), root: filepath.Join(t.TempDir(), "films")}
	if err := os.MkdirAll(e.root, 0o755); err != nil {
		t.Fatal(err)
	}
	if e.lib, err = libs.Create(ctx, e.admin, "Films", library.Movies, []string{e.root}); err != nil {
		t.Fatal(err)
	}
	if e.lib, err = libs.SetAcceptsDownloads(ctx, e.admin, e.lib.ID, true); err != nil {
		t.Fatal(err)
	}
	e.libs = libs
	for _, p := range []identity.Principal{e.admin, e.adult} {
		if _, err := db.Writer().ExecContext(ctx, `INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
			VALUES (?, ?, ?, 'x', ?, '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, p.AccountID.Bytes(), p.AccountID.String()+"@x.test", p.AccountID.String()+"@x.test", string(p.Role)); err != nil {
			t.Fatal(err)
		}
	}
	e.s = New(Options{Store: e.store, Box: box, Libraries: libs, Queue: q, Incoming: e.incoming,
		HTTP:    outbound.New(outbound.Options{AnyHost: true, AllowHTTP: true, AllowPrivate: true, Stream: true}),
		IsMedia: func(n string) bool { return strings.HasSuffix(n, ".mkv") }})
	e.s.setEnabled(true, 0)
	e.s.setProvider(fakeDebrid{})
	e.s.setDebrid(true)
	e.s.setLimits(1<<30, 0)
	e.s.free = func(string) (int64, bool) { return 1 << 50, true }
	return e
}

// fetch adds a link and runs its job once, at the given attempt.
func (e *env) fetch(link string, attempt int) (Download, error) {
	e.t.Helper()
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: link, Library: e.lib.ID})
	if err != nil {
		e.t.Fatal(err)
	}
	return e.again(d, attempt)
}

// again runs the job of a download already added.
func (e *env) again(d Download, attempt int) (Download, error) {
	e.t.Helper()
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
	_, herr := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: attempt, MaxAttempts: 8}, func(float64) {})
	return e.store.rows[d.ID], herr
}

// Purging the module forgets the list and partial files, and never what reached
// a library.
func TestPurgeKeepsTheLibraries(t *testing.T) {
	e := newEnv(t)
	imported := filepath.Join(e.root, "film.mkv")
	if err := os.WriteFile(imported, []byte("movie"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: "http://example.test/a.mkv", Library: e.lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(e.s.partPath(d.ID)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.s.partPath(d.ID), []byte("part"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.store.acc = &Account{}

	if err := (&Module{S: e.s}).Purge(e.ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.store.rows) != 0 {
		t.Errorf("%d rows left", len(e.store.rows))
	}
	if _, err := os.Stat(e.s.findPart(e.ctx, d)); !os.IsNotExist(err) {
		t.Errorf("partial file kept: %v", err)
	}
	if _, err := os.Stat(imported); err != nil {
		t.Errorf("a library's file was touched: %v", err)
	}
	if e.store.acc == nil {
		t.Error("the downloads module erased the debrid account")
	}
	if err := e.s.ForgetDebrid(e.ctx); err != nil || e.store.acc != nil {
		t.Errorf("debrid purge: %v, account %+v", err, e.store.acc)
	}
}

func (e *env) noFile(d Download) {
	e.t.Helper()
	if _, err := os.Stat(e.s.findPart(e.ctx, d)); err == nil {
		e.t.Fatalf("partial file of %s kept", d.ErrCode)
	}
	if left := e.visible(); len(left) != 0 {
		e.t.Fatalf("imported: %v", left)
	}
}

// visible lists the library's root as the scanner sees it: no hidden names.
func (e *env) visible() []string {
	var out []string
	entries, _ := os.ReadDir(e.root)
	for _, x := range entries {
		if !strings.HasPrefix(x.Name(), ".") {
			out = append(out, x.Name())
		}
	}
	return out
}

func serve(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestCompressedAnswersAreRefusedNotInflated(t *testing.T) {
	e := newEnv(t)
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	w.Write(bytes.Repeat([]byte{0}, 20<<20))
	w.Close()
	base := serve(t, func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Encoding", "gzip")
		rw.Header().Set("Content-Type", "video/x-matroska")
		rw.Write(gz.Bytes())
	})
	d, _ := e.fetch(base+"/bomb.mkv", 1)
	if d.State != Failed || d.ErrCode != "compressed_response" {
		t.Fatalf("%+v", d)
	}
	e.noFile(d)
}

func TestSizeLimit(t *testing.T) {
	e := newEnv(t)
	e.s.setLimits(1000, 0)
	payload := bytes.Repeat([]byte{1}, 5000)
	base := serve(t, func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "video/x-matroska")
		if r.URL.Path == "/hidden.mkv" { // no announced size
			rw.(http.Flusher).Flush()
		}
		rw.Write(payload)
	})
	for _, link := range []string{"/announced.mkv", "/hidden.mkv"} {
		d, err := e.fetch(base+link, 1)
		var je *jobs.JobError
		if d.State != Failed || d.ErrCode != "too_large" || !errors.As(err, &je) || je.Retryable {
			t.Fatalf("%s: %+v, %v", link, d, err)
		}
		e.noFile(d)
	}
	// Within the limit, it arrives.
	e.s.setLimits(10000, 0)
	if d, err := e.fetch(base+"/fine.mkv", 1); d.State != Completed || err != nil {
		t.Fatalf("fine: %+v, %v", d, err)
	}
}

func TestDiskReserve(t *testing.T) {
	e := newEnv(t)
	e.s.setLimits(1<<30, 1<<20)
	payload := bytes.Repeat([]byte{1}, 3<<20)
	base := serve(t, func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "video/x-matroska")
		rw.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		rw.Write(payload)
	})
	// Already under the reserve; then not enough room for the announced size.
	e.s.free = func(string) (int64, bool) { return 1 << 19, true }
	if d, _ := e.fetch(base+"/a.mkv", 1); d.ErrCode != "disk_full" {
		t.Fatalf("under the reserve: %+v", d)
	}
	e.s.free = func(string) (int64, bool) { return 2 << 20, true }
	if d, _ := e.fetch(base+"/b.mkv", 1); d.ErrCode != "disk_full" {
		t.Fatalf("announced size: %+v", d)
	}
	// Unknown free space does not block.
	e.s.free = func(string) (int64, bool) { return 0, false }
	if d, _ := e.fetch(base+"/c.mkv", 1); d.State != Completed {
		t.Fatalf("unknown: %+v", d)
	}
}

func TestDiskFillingDuringTheTransferStopsIt(t *testing.T) {
	e := newEnv(t)
	e.s.setLimits(1<<30, 1<<20)
	free := int64(1 << 40)
	e.s.free = func(string) (int64, bool) { return free, true }
	base := serve(t, func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "video/x-matroska")
		rw.Write(bytes.Repeat([]byte{1}, 1000))
		rw.(http.Flusher).Flush()
		free = 1 << 10 // something else filled the disk
		// Past the check of each second, whatever the speed.
		time.Sleep(1100 * time.Millisecond)
		rw.Write(bytes.Repeat([]byte{1}, 1000))
		rw.(http.Flusher).Flush()
		time.Sleep(1100 * time.Millisecond)
		rw.Write(bytes.Repeat([]byte{1}, 1000))
	})
	d, _ := e.fetch(base+"/slow.mkv", 1)
	if d.ErrCode != "disk_full" {
		t.Fatalf("%+v", d)
	}
}

func TestWithdrawnRightStopsResumeAndQueue(t *testing.T) {
	e := newEnv(t)
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: "http://example.test/a.mkv", Library: e.lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Pause(e.ctx, e.adult, d.ID); err != nil {
		t.Fatal(err)
	}
	revoked := e.adult
	revoked.Policy.DownloadsAllowed = false
	if _, err := e.s.Resume(e.ctx, revoked, d.ID); !errors.Is(err, errForbidden) {
		t.Fatalf("resume after the right was withdrawn: %v", err)
	}
	other := e.adult
	other.Policy.AllLibraries, other.Policy.LibraryIDs = false, []id.ID{id.New()}
	if _, err := e.s.Resume(e.ctx, other, d.ID); !errors.Is(err, errForbidden) {
		t.Fatalf("resume without the library: %v", err)
	}
	// They can still stop and remove.
	if _, err := e.s.Pause(e.ctx, revoked, d.ID); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if err := e.s.Delete(e.ctx, revoked, d.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}

	// Already queued when the right goes: the job refuses, nothing is fetched.
	fetched := false
	base := serve(t, func(http.ResponseWriter, *http.Request) { fetched = true })
	e.s.o.MayDownload = func(_ context.Context, acc, lib id.ID) (bool, error) {
		if acc != e.adult.AccountID || lib != e.lib.ID {
			t.Errorf("asked for %s %s", acc, lib)
		}
		return false, nil
	}
	q, err := e.fetch(base+"/queued.mkv", 1)
	if q.State != Failed || q.ErrCode != "download_forbidden" || err == nil || fetched {
		t.Fatalf("queued: %+v, %v, fetched %v", q, err, fetched)
	}
}

func TestDestinationIsChosenByTheAdministrator(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	closed, err := e.libs.Create(e.ctx, e.admin, "Enfants", library.Movies, []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if closed.AcceptsDownloads {
		t.Fatal("a new library is open to downloads")
	}
	req := Request{Kind: "url", Source: "http://example.test/a.mkv", Library: closed.ID}
	if _, err := e.s.Add(e.ctx, e.adult, req); !errors.Is(err, errDestination) {
		t.Fatalf("closed library: %v", err)
	}
	if _, err := e.s.Add(e.ctx, e.admin, req); err != nil {
		t.Fatalf("admin: %v", err)
	}
	if _, err := e.libs.SetAcceptsDownloads(e.ctx, e.adult, closed.ID, true); !errors.Is(err, library.ErrForbidden) {
		t.Fatalf("an account opened a library: %v", err)
	}
	// Open: accepted. Closed again: no resuming there.
	if _, err := e.libs.SetAcceptsDownloads(e.ctx, e.admin, closed.ID, true); err != nil {
		t.Fatal(err)
	}
	d, err := e.s.Add(e.ctx, e.adult, req)
	if err != nil {
		t.Fatalf("open library: %v", err)
	}
	if _, err := e.s.Pause(e.ctx, e.adult, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.libs.SetAcceptsDownloads(e.ctx, e.admin, closed.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Resume(e.ctx, e.adult, d.ID); !errors.Is(err, errDestination) {
		t.Fatalf("resume to a closed library: %v", err)
	}
}

func TestDebridRoutesAreTheAdministrators(t *testing.T) {
	e := newEnv(t)
	if _, err := e.s.Connect(e.ctx, e.admin, "a", "b"); err != nil {
		t.Fatal(err)
	}
	magnet := Request{Kind: "magnet", Source: "magnet:?xt=urn:btih:abc", Library: e.lib.ID, Route: "debrid"}
	hoster := Request{Kind: "url", Source: "https://1fichier.example/x", Library: e.lib.ID, Route: "debrid"}
	queued, err := e.s.Add(e.ctx, e.adult, magnet)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Add(e.ctx, e.adult, hoster); err != nil {
		t.Fatal(err)
	}
	off, on := false, true
	if _, err := e.s.SetRoutes(e.ctx, e.admin, &off, &on); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Add(e.ctx, e.adult, magnet); !errors.Is(err, errRouteOff) {
		t.Fatalf("magnet, route off: %v", err)
	}
	if _, err := e.s.Add(e.ctx, e.adult, hoster); err != nil {
		t.Fatalf("hoster, route on: %v", err)
	}
	if _, err := e.s.SetRoutes(e.ctx, e.admin, &on, &off); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Add(e.ctx, e.admin, hoster); !errors.Is(err, errRouteOff) {
		t.Fatalf("hoster, route off: %v", err)
	}
	// What was queued before the route was cut does not go through it.
	if _, err := e.s.SetRoutes(e.ctx, e.admin, &off, &off); err != nil {
		t.Fatal(err)
	}
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, queued.ID)})
	if _, err := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 8}, func(float64) {}); err == nil {
		t.Fatal("queued magnet ran")
	}
	if got := e.store.rows[queued.ID]; got.ErrCode != errRouteOff.Code {
		t.Fatalf("%+v", got)
	}
}

func TestErrorsNameNoPathOfTheServer(t *testing.T) {
	e := newEnv(t)
	base := serve(t, func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "video/x-matroska")
		rw.Write([]byte("film"))
	})
	check := func(what string, d Download, err error, secret string) {
		t.Helper()
		if d.ErrMsg == "" || strings.Contains(d.ErrMsg, secret) {
			t.Fatalf("%s: download says %q", what, d.ErrMsg)
		}
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Fatalf("%s: job says %v", what, err) // the owner reads the job too
		}
	}
	// The library's folder is gone, at the first attempt and at the last.
	if err := os.RemoveAll(e.root); err != nil {
		t.Fatal(err)
	}
	for _, attempt := range []int{1, 8} {
		d, err := e.fetch(base+"/a.mkv", attempt)
		check("library", d, err, e.root)
	}
	// The incoming folder cannot be made.
	bad := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(bad, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.s.o.Incoming = filepath.Join(bad, "downloads")
	for _, attempt := range []int{1, 8} {
		d, err := e.fetch(base+"/b.mkv", attempt)
		check("incoming", d, err, bad)
	}
}

func TestRedirectNamesTheFile(t *testing.T) {
	e := newEnv(t)
	base := serve(t, func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/go" {
			http.Redirect(rw, r, "/Film.mkv", http.StatusFound)
			return
		}
		rw.Header().Set("Content-Type", "video/x-matroska")
		rw.Write([]byte("film"))
	})
	if d, err := e.fetch(base+"/go", 1); d.State != Completed || d.ImportedAs != "Film/Film.mkv" || err != nil {
		t.Fatalf("%+v, %v", d, err)
	}
}

type fakeProbe struct {
	a   ma.Analysis
	err error
}

func (f fakeProbe) Probe(context.Context, *storage.Root, string) (ma.Analysis, error) {
	return f.a, f.err
}

func TestRealTypeIsCheckedBeforeImport(t *testing.T) {
	base := serve(t, func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "video/x-matroska")
		rw.Write([]byte("whatever the name says"))
	})
	for _, c := range []struct {
		name  string
		probe fakeProbe
		state State
		code  string
	}{
		{"a film", fakeProbe{a: ma.Analysis{Streams: []ma.Stream{{Kind: ma.Video}}}}, Completed, ""},
		{"a sound", fakeProbe{a: ma.Analysis{Streams: []ma.Stream{{Kind: ma.Audio}}}}, Completed, ""},
		{"garbage", fakeProbe{err: ma.ErrUnreadable}, Failed, "not_media"},
		{"subtitles only", fakeProbe{a: ma.Analysis{Streams: []ma.Stream{{Kind: ma.Subtitle}}}}, Failed, "not_media"},
		{"no ffprobe", fakeProbe{err: ma.ErrEngineMissing}, Completed, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.s.o.Probe = c.probe
			d, _ := e.fetch(base+"/a.mkv", 8)
			if d.State != c.state || d.ErrCode != c.code {
				t.Fatalf("%+v", d)
			}
			if c.state == Failed {
				e.noFile2(d)
			}
		})
	}
	// An engine failing for another reason is not a verdict on the file.
	e := newEnv(t)
	e.s.o.Probe = fakeProbe{err: errors.New("ffprobe: /srv/secret: timeout")}
	d, err := e.fetch(base+"/a.mkv", 1)
	if d.State == Completed || d.ErrCode != "retrying" || err == nil || strings.Contains(d.ErrMsg, "secret") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("%+v, %v", d, err)
	}
}

// noFile2: nothing reached the library, the file waits in the incoming folder.
func (e *env) noFile2(d Download) {
	e.t.Helper()
	if left := e.visible(); len(left) != 0 {
		e.t.Fatalf("imported: %v", left)
	}
	if _, err := os.Stat(e.s.findPart(e.ctx, d)); err != nil {
		e.t.Fatalf("partial file: %v", err)
	}
}

func TestLimitOfDownloadsPerAccount(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < maxOwnDownloads; i++ {
		d := Download{ID: id.New(), Owner: e.adult.AccountID, Library: e.lib.ID, State: Failed}
		e.store.rows[d.ID] = d
	}
	req := Request{Kind: "url", Source: "http://example.test/a.mkv", Library: e.lib.ID}
	if _, err := e.s.Add(e.ctx, e.adult, req); !errors.Is(err, errTooMany) {
		t.Fatalf("over the limit: %v", err)
	}
	if _, err := e.s.Add(e.ctx, e.admin, req); err != nil {
		t.Fatalf("admin: %v", err)
	}
	for i, d := range e.store.rows { // finished ones do not count
		if d.Owner == e.adult.AccountID {
			d.State = Completed
			e.store.rows[i] = d
		}
	}
	if _, err := e.s.Add(e.ctx, e.adult, req); err != nil {
		t.Fatalf("after finishing: %v", err)
	}
}

func TestOrphanPartialFilesAreRemoved(t *testing.T) {
	e := newEnv(t)
	if err := os.MkdirAll(e.incoming, 0o750); err != nil {
		t.Fatal(err)
	}
	kept := Download{ID: id.New(), Owner: e.adult.AccountID, Library: e.lib.ID, State: Paused}
	e.store.rows[kept.ID] = kept
	orphan := filepath.Join(e.incoming, id.New().String()+".part")
	other := filepath.Join(e.incoming, "note.txt")
	for _, p := range []string{e.s.partPath(kept.ID), orphan, other} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.s.Check(e.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(orphan); err == nil {
		t.Fatal("orphan kept")
	}
	for _, p := range []string{e.s.partPath(kept.ID), other} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("removed %s", p)
		}
	}
}

func TestLimitsComeFromTheModuleSettings(t *testing.T) {
	e := newEnv(t)
	m := &Module{S: e.s}
	m.Configure(e.ctx, true, map[string]any{"max_file_gib": float64(3), "min_free_gib": 2})
	if mf, ff := e.s.limits(); mf != 3<<30 || ff != 2<<30 {
		t.Fatalf("%d %d", mf, ff)
	}
	m.Configure(e.ctx, true, map[string]any{})
	if mf, ff := e.s.limits(); mf != defaultMaxFile || ff != defaultMinFree {
		t.Fatalf("defaults: %d %d", mf, ff)
	}
}

// stoppedProgram stands for a module's program, healthy and doing nothing.
type stoppedProgram struct{ DebridProgram }

func (stoppedProgram) Configure(context.Context, bool, map[string]any) {}
func (stoppedProgram) Check(context.Context) error                     { return nil }
func (stoppedProgram) Close()                                          {}
func (stoppedProgram) Purge(context.Context) error                     { return nil }
func (stoppedProgram) Call(context.Context, string, any, any) error    { return nil }

// The program's end takes it out of the route, unless a new version took over; an
// expired session is the account's state and does not fail an update's check.
func TestDebridFollowsItsProgram(t *testing.T) {
	e := newEnv(t)
	first := &DebridModule{DebridProgram: stoppedProgram{}, S: e.s}
	next := &DebridModule{DebridProgram: stoppedProgram{}, S: e.s}
	first.Configure(e.ctx, true, nil)
	if !e.s.isDebridOn() {
		t.Fatal("not routed")
	}
	next.Configure(e.ctx, true, nil)
	first.Close()
	if !e.s.isDebridOn() {
		t.Fatal("an old version's end stopped the new one")
	}
	next.Close()
	if e.s.isDebridOn() {
		t.Fatal("still routed to a closed program")
	}
	if _, _, err := e.s.debrid().Connect(e.ctx, "a", "b"); err == nil || !strings.Contains(err.Error(), "pas installé") {
		t.Fatalf("got %v", err)
	}
	err := next.Check(e.ctx)
	var setup modules.SetupNeeded
	if !errors.As(err, &setup) {
		t.Fatalf("no account: %v", err)
	}
}
