package sqlstore_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	"protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/storage"
	"protoflix/server/migrations"
)

var (
	admin = identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin, Policy: identity.DefaultPolicy(identity.RoleAdmin)}
	adult = identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.DefaultPolicy(identity.RoleAdult)}
)

type fakeProbe struct {
	mu     sync.Mutex
	states map[string]storage.State
}

func (f *fakeProbe) set(root string, s storage.State) { f.mu.Lock(); f.states[root] = s; f.mu.Unlock() }
func (f *fakeProbe) probe(root string) storage.Check {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.states[root]; ok && s != storage.Online {
		return storage.Check{State: s, Err: errors.New("simulated " + string(s))}
	}
	return storage.Probe(root)
}

type env struct {
	db    *sqlitedb.DB
	svc   *library.Service
	data  string
	probe *fakeProbe
	ctx   context.Context
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	data := t.TempDir()
	path := filepath.Join(data, "lib.db")
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	fp := &fakeProbe{states: map[string]storage.State{}}
	svc := library.NewService(sqlstore.New(db), library.Options{DataDir: data, Probe: fp.probe})
	return &env{db: db, svc: svc, data: data, probe: fp, ctx: ctx}
}

func mediaDir(t *testing.T, name string) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func code(err error) string {
	var le *library.Error
	if errors.As(err, &le) {
		return le.Code
	}
	return ""
}

func TestCreateValidatesEveryFolder(t *testing.T) {
	e := newEnv(t)
	films := mediaDir(t, "films")
	lib, err := e.svc.Create(e.ctx, admin, "  Films ", library.Movies, []string{films})
	if err != nil {
		t.Fatal(err)
	}
	if lib.Name != "Films" || len(lib.Sources) != 1 || lib.Sources[0].State != storage.Online || lib.Sources[0].LastSeenOnline == nil {
		t.Fatalf("library = %+v", lib)
	}

	cases := map[string][]string{
		"relative":          {"films"},
		"data directory":    {e.data},
		"inside data dir":   {filepath.Join(e.data, "x")},
		"same folder again": {films},
		"inside a source":   {filepath.Join(films, "sub")},
		"parent of source":  {filepath.Dir(films)},
		"missing folder":    {filepath.Join(t.TempDir(), "nope")},
		"overlap in request": func() []string {
			d := mediaDir(t, "series")
			return []string{d, filepath.Join(d, "a")}
		}(),
	}
	for name, paths := range cases {
		if _, err := e.svc.Create(e.ctx, admin, "Other "+name, library.Series, paths); code(err) != "validation_failed" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := e.svc.Create(e.ctx, admin, "films", library.Movies, []string{mediaDir(t, "more")}); !errors.Is(err, library.ErrNameTaken) {
		t.Errorf("duplicate name (case-insensitive): %v", err)
	}
	if _, err := e.svc.Create(e.ctx, admin, "Docs", "documentaries", []string{mediaDir(t, "docs")}); code(err) != "validation_failed" {
		t.Errorf("bad kind: %v", err)
	}
	if _, err := e.svc.Create(e.ctx, adult, "Mine", library.Movies, []string{mediaDir(t, "mine")}); !errors.Is(err, library.ErrForbidden) {
		t.Errorf("non-admin create: %v", err)
	}
}

func TestVisibilityFollowsPolicyAndHidesPaths(t *testing.T) {
	e := newEnv(t)
	films, _ := e.svc.Create(e.ctx, admin, "Films", library.Movies, []string{mediaDir(t, "films")})
	kids, _ := e.svc.Create(e.ctx, admin, "Enfants", library.Movies, []string{mediaDir(t, "kids")})

	restricted := adult
	restricted.Policy.AllLibraries = false
	restricted.Policy.LibraryIDs = []id.ID{kids.ID}
	list, err := e.svc.List(e.ctx, restricted)
	if err != nil || len(list) != 1 || list[0].ID != kids.ID || list[0].Sources != nil {
		t.Fatalf("restricted list = %+v, %v", list, err)
	}
	if _, err := e.svc.Get(e.ctx, restricted, films.ID); !errors.Is(err, library.ErrNotFound) {
		t.Fatalf("invisible library must be a 404: %v", err)
	}
	all, _ := e.svc.List(e.ctx, admin)
	if len(all) != 2 || len(all[0].Sources) != 1 {
		t.Fatalf("admin list = %+v", all)
	}
	ok, err := e.svc.Exist(e.ctx, []id.ID{films.ID, kids.ID})
	if err != nil || !ok {
		t.Fatal("Exist on real libraries")
	}
	if ok, _ := e.svc.Exist(e.ctx, []id.ID{films.ID, id.New()}); ok {
		t.Fatal("Exist accepted an unknown library")
	}
}

// A source that goes down changes state; nothing is lost; it comes back.
func TestSourceDownIsAStateNotALoss(t *testing.T) {
	e := newEnv(t)
	root := mediaDir(t, "nas")
	lib, _ := e.svc.Create(e.ctx, admin, "NAS", library.Movies, []string{root})
	if n, err := e.svc.ProbeSources(e.ctx); err != nil || n != 0 {
		t.Fatalf("stable probe: %d %v", n, err)
	}
	e.probe.set(root, storage.Unavailable)
	if n, _ := e.svc.ProbeSources(e.ctx); n != 1 {
		t.Fatal("state change not recorded")
	}
	got, _ := e.svc.Get(e.ctx, admin, lib.ID)
	if got.Sources[0].State != storage.Unavailable || !strings.Contains(got.Sources[0].StateDetail, "simulated") {
		t.Fatalf("source = %+v", got.Sources[0])
	}
	if list, _ := e.svc.List(e.ctx, admin); len(list) != 1 {
		t.Fatal("the library disappeared with its source")
	}
	e.probe.set(root, storage.Online)
	_, _ = e.svc.ProbeSources(e.ctx)
	got, _ = e.svc.Get(e.ctx, admin, lib.ID)
	if got.Sources[0].State != storage.Online || got.Sources[0].StateDetail != "" {
		t.Fatalf("source back online: %+v", got.Sources[0])
	}
}

// A disk unplugged leaves its mount point behind, empty: where films were,
// the source is unavailable, not an empty library online. A source that never
// had any stays online, empty.
func TestAnEmptyRootWhereFilmsWereIsUnavailable(t *testing.T) {
	e := newEnv(t)
	root := filepath.Join(t.TempDir(), "usb")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	lib, _ := e.svc.Create(e.ctx, admin, "USB", library.Movies, []string{root})
	if _, err := e.svc.ProbeSources(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.Get(e.ctx, admin, lib.ID); got.Sources[0].State != storage.Online {
		t.Fatalf("new empty source: %+v", got.Sources[0])
	}
	if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since,
    first_seen_at, last_seen_at, created_at, updated_at) VALUES (?, ?, 'Film.mkv', 1, 0, 'present', 0, 0, 0, 0, 0)`, id.New().Bytes(), lib.Sources[0].ID.Bytes()); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.svc.ProbeSources(e.ctx); n != 1 {
		t.Fatal("no state change")
	}
	got, _ := e.svc.Get(e.ctx, admin, lib.ID)
	if got.Sources[0].State != storage.Unavailable || !strings.Contains(got.Sources[0].StateDetail, "unplugged") {
		t.Fatalf("emptied source: %+v", got.Sources[0])
	}
	// The disk is back.
	if err := os.WriteFile(filepath.Join(root, "Film.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _ = e.svc.ProbeSources(e.ctx)
	if got, _ := e.svc.Get(e.ctx, admin, lib.ID); got.Sources[0].State != storage.Online {
		t.Fatalf("back: %+v", got.Sources[0])
	}
}

// An account's own folder is in the server's data folder, never a mount point:
// emptied, it stays online and is scanned, so its files leave « Ma
// bibliothèque » (revue V1 3.4: four videos removed by hand stayed listed, the
// folder taken for an unplugged disk). One left unavailable by an older
// server comes back and is scanned at once.
func TestAnEmptiedPrivateFolderStaysOnline(t *testing.T) {
	e := newEnv(t)
	var scanned []id.ID
	svc := library.NewService(sqlstore.New(e.db), library.Options{DataDir: e.data, Probe: e.probe.probe,
		Scan: func(_ context.Context, src library.Source, _, _ bool) (string, error) {
			scanned = append(scanned, src.ID)
			return "job", nil
		}})
	owner := id.New()
	if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
		VALUES (?, ?, ?, 'x', 'admin', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, owner.Bytes(), owner.String()+"@x.test", owner.String()+"@x.test"); err != nil {
		t.Fatal(err)
	}
	root := mediaDir(t, "own")
	_, src, err := svc.EnsurePrivate(e.ctx, owner, root)
	if err != nil {
		t.Fatal(err)
	}
	if !svc.IsPrivateSource(e.ctx, src) {
		t.Fatal("own folder not taken for private")
	}
	if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since,
    first_seen_at, last_seen_at, created_at, updated_at) VALUES (?, ?, 'essai.mkv', 1, 0, 'present', 0, 0, 0, 0, 0)`, id.New().Bytes(), src.ID.Bytes()); err != nil {
		t.Fatal(err)
	}
	state := func() storage.State {
		got, err := svc.Source(e.ctx, src.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.State
	}
	if _, err := svc.ProbeSources(e.ctx); err != nil {
		t.Fatal(err)
	}
	if s := state(); s != storage.Online {
		t.Fatalf("emptied own folder: %s", s)
	}
	// What an older server left: unavailable.
	e.probe.set(root, storage.Unavailable)
	_, _ = svc.ProbeSources(e.ctx)
	e.probe.set(root, storage.Online)
	scanned = nil
	if n, _ := svc.ProbeSources(e.ctx); n != 1 || state() != storage.Online {
		t.Fatalf("not back online: %d %s", n, state())
	}
	if len(scanned) != 1 || scanned[0] != src.ID {
		t.Fatalf("back online without a scan: %v", scanned)
	}
	if svc.IsPrivateSource(e.ctx, library.Source{LibraryID: id.New()}) {
		t.Fatal("an unknown library taken for private")
	}
}

func TestDeletionsNeedConfirmation(t *testing.T) {
	e := newEnv(t)
	a := mediaDir(t, "a")
	lib, _ := e.svc.Create(e.ctx, admin, "Lib", library.Movies, []string{a})
	src := lib.Sources[0]
	if err := e.svc.RemoveSource(e.ctx, admin, lib.ID, src.ID, id.Encode(id.Source, src.ID)); !errors.Is(err, library.ErrLastSource) {
		t.Fatalf("removing the last source: %v", err)
	}
	extra, err := e.svc.AddSource(e.ctx, admin, lib.ID, mediaDir(t, "b"))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RemoveSource(e.ctx, admin, lib.ID, extra.ID, "yes"); !errors.Is(err, library.ErrConfirm) {
		t.Fatalf("unconfirmed source removal: %v", err)
	}
	if err := e.svc.RemoveSource(e.ctx, admin, lib.ID, extra.ID, id.Encode(id.Source, extra.ID)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Delete(e.ctx, admin, lib.ID, ""); !errors.Is(err, library.ErrConfirm) {
		t.Fatalf("unconfirmed deletion: %v", err)
	}
	if err := e.svc.Delete(e.ctx, adult, lib.ID, id.Encode(id.Library, lib.ID)); !errors.Is(err, library.ErrForbidden) {
		t.Fatalf("non-admin deletion: %v", err)
	}
	if err := e.svc.Delete(e.ctx, admin, lib.ID, id.Encode(id.Library, lib.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a); err != nil {
		t.Fatal("deleting a library touched the files on disk")
	}
}

// Audit V1, 2.2: another account's private library opens to nobody but its owner, administrators
// included (ADR 0018). Its id alone (seen in a job, an event) must not read nor change it.
func TestAnotherAccountsPrivateLibraryIsClosed(t *testing.T) {
	e := newEnv(t)
	owner := id.New()
	if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
		VALUES (?, ?, ?, 'x', 'adult', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, owner.Bytes(), owner.String()+"@x.test", owner.String()+"@x.test"); err != nil {
		t.Fatal(err)
	}
	lib, src, err := e.svc.EnsurePrivate(e.ctx, owner, mediaDir(t, "own"))
	if err != nil {
		t.Fatal(err)
	}
	for who, p := range map[string]identity.Principal{"an administrator": admin, "an adult seeing every library": adult} {
		if _, err := e.svc.Get(e.ctx, p, lib.ID); !errors.Is(err, library.ErrNotFound) {
			t.Errorf("%s reads it: %v", who, err)
		}
	}
	if _, err := e.svc.Rename(e.ctx, admin, lib.ID, "x"); !errors.Is(err, library.ErrNotFound) {
		t.Errorf("rename: %v", err)
	}
	if _, err := e.svc.SetAcceptsDownloads(e.ctx, admin, lib.ID, true); !errors.Is(err, library.ErrNotFound) {
		t.Errorf("accepts downloads: %v", err)
	}
	if _, err := e.svc.SetPreviewsEnabled(e.ctx, admin, lib.ID, true); !errors.Is(err, library.ErrNotFound) {
		t.Errorf("previews: %v", err)
	}
	if _, err := e.svc.AddSource(e.ctx, admin, lib.ID, mediaDir(t, "other")); !errors.Is(err, library.ErrNotFound) {
		t.Errorf("add source: %v", err)
	}
	if _, err := e.svc.RequestScan(e.ctx, admin, lib.ID, false, false); !errors.Is(err, library.ErrNotFound) {
		t.Errorf("scan: %v", err)
	}
	if err := e.svc.RemoveSource(e.ctx, admin, lib.ID, src.ID, id.Encode(id.Source, src.ID)); !errors.Is(err, library.ErrNotFound) {
		t.Errorf("remove source: %v", err)
	}
	if err := e.svc.Delete(e.ctx, admin, lib.ID, id.Encode(id.Library, lib.ID)); !errors.Is(err, library.ErrNotFound) {
		t.Errorf("delete: %v", err)
	}
	// Its owner still has it (through their own routes, /me/library).
	if got, _, ok, err := e.svc.PrivateOf(e.ctx, owner); err != nil || !ok || got.ID != lib.ID {
		t.Errorf("the owner lost it: %v %v", ok, err)
	}
}
