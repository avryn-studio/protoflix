package sqlstore_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	libstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/scanner"
	"protoflix/server/internal/scanner/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

type env struct {
	t     *testing.T
	ctx   context.Context
	root  string
	src   scanner.SourceInfo
	sc    *scanner.Scanner
	store *sqlstore.Store
	clk   *clock
}

// old is a modification time well past the settling window.
var old = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	data := t.TempDir()
	m, err := sqlitedb.NewMigrator(filepath.Join(data, "s.db"), migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, filepath.Join(data, "s.db"), sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	root := filepath.Join(t.TempDir(), "films")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	libs := library.NewService(libstore.New(db), library.Options{DataDir: data})
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	lib, err := libs.Create(ctx, admin, "Films", library.Movies, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	clk := &clock{t: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)}
	store := sqlstore.New(db)
	return &env{t: t, ctx: ctx, root: root, src: scanner.SourceInfo{ID: lib.Sources[0].ID, Root: lib.Sources[0].Root},
		sc: scanner.New(store, scanner.Options{Now: clk.now}), store: store, clk: clk}
}

func (e *env) write(rel, content string, mtime time.Time) {
	e.t.Helper()
	p := filepath.Join(e.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
	if err := os.Chtimes(p, mtime, mtime); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) scan(full, force bool) scanner.Run {
	e.t.Helper()
	r, err := e.sc.Scan(e.ctx, e.src, full, force, nil)
	if err != nil {
		e.t.Fatalf("scan: %v", err)
	}
	return r
}

func (e *env) files() map[string]scanner.Known {
	e.t.Helper()
	known, err := e.store.LiveFiles(e.ctx, e.src.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[string]scanner.Known{}
	for _, k := range known {
		out[k.RelPath] = k
	}
	return out
}

func TestScanIndexesOnlyMedia(t *testing.T) {
	e := newEnv(t)
	e.write("Dune (2021)/Dune.mkv", "dune", old)
	e.write("Arrival (2016)/Arrival.mp4", "arrival", old)
	e.write("Music/track.flac", "flac", old)
	e.write("Dune (2021)/Dune.nfo", "<movie/>", old)       // not media (lot 2c)
	e.write("incoming/Matrix.mkv.part", "partial", old)    // download in progress
	e.write("@eaDir/Dune.mkv/SYNOPHOTO.mkv", "thumb", old) // NAS housekeeping
	e.write(".hidden/x.mkv", "x", old)
	e.write("._Dune.mkv", "apple double", old)
	r := e.scan(true, false)
	if r.State != "completed" || r.Counters.New != 3 {
		t.Fatalf("run = %+v", r)
	}
	f := e.files()
	if len(f) != 3 || f["Dune (2021)/Dune.mkv"].Presence != scanner.Present || f["Dune (2021)/Dune.mkv"].Fingerprint == nil {
		t.Fatalf("files = %+v", f)
	}
	if again := e.scan(false, false); again.Counters.New+again.Counters.Changed+again.Counters.Moved != 0 {
		t.Fatalf("a rescan changed something: %+v", again.Counters)
	}
}

func TestRenameKeepsIdentity(t *testing.T) {
	e := newEnv(t)
	e.write("Dune.mkv", "the dune movie bytes", old)
	e.scan(true, false)
	before := e.files()["Dune.mkv"]
	if err := os.MkdirAll(filepath.Join(e.root, "Dune (2021)"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(e.root, "Dune.mkv"), filepath.Join(e.root, "Dune (2021)", "Dune.2021.mkv")); err != nil {
		t.Fatal(err)
	}
	r := e.scan(false, false)
	after := e.files()
	if r.Counters.Moved != 1 || r.Counters.New != 0 || len(after) != 1 {
		t.Fatalf("run = %+v files = %+v", r.Counters, after)
	}
	if got := after["Dune (2021)/Dune.2021.mkv"]; got.ID != before.ID || got.Presence != scanner.Present {
		t.Fatalf("identity lost on rename: before %v after %+v", before.ID, got)
	}
}

func TestIdenticalCopiesAreNeverGuessed(t *testing.T) {
	e := newEnv(t)
	e.write("a/movie.mkv", "same bytes", old)
	e.write("b/movie.mkv", "same bytes", old)
	e.scan(true, false)
	_ = os.Remove(filepath.Join(e.root, "a", "movie.mkv"))
	_ = os.Remove(filepath.Join(e.root, "b", "movie.mkv"))
	e.write("c/movie.mkv", "same bytes", old)
	r := e.scan(false, true)
	if r.Counters.Moved != 0 || r.Counters.New != 1 {
		t.Fatalf("ambiguous move must not be guessed: %+v", r.Counters)
	}
}

func TestCopyInProgressSettlesFirst(t *testing.T) {
	e := newEnv(t)
	e.write("New.mkv", "half", e.clk.now().Add(-10*time.Second)) // still being copied
	r := e.scan(false, false)
	if r.Counters.Settling != 1 || r.Counters.New != 0 || e.files()["New.mkv"].Presence != scanner.Settling {
		t.Fatalf("copy in progress: %+v %+v", r.Counters, e.files())
	}
	e.write("New.mkv", "whole file", e.clk.now().Add(-5*time.Second)) // copy goes on
	e.clk.add(10 * time.Minute)                                       // then stays still
	r = e.scan(false, false)
	got := e.files()["New.mkv"]
	if got.Presence != scanner.Present || got.Fingerprint == nil || got.Size != int64(len("whole file")) {
		t.Fatalf("settled file: %+v (%+v)", got, r.Counters)
	}
}

func TestMissingFilesAreDeletedOnlyAfterConfirmation(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 5; i++ {
		e.write(fmt.Sprintf("film%d.mkv", i), fmt.Sprint("content", i), old)
	}
	e.scan(true, false)
	_ = os.Remove(filepath.Join(e.root, "film0.mkv"))

	e.scan(false, false) // incremental: missing, never deleted
	if p := e.files()["film0.mkv"].Presence; p != scanner.Missing {
		t.Fatalf("after first scan: %s", p)
	}
	e.scan(true, false) // second full scan, but too soon
	if p := e.files()["film0.mkv"].Presence; p != scanner.Missing {
		t.Fatalf("deleted too soon: %s", p)
	}
	e.clk.add(73 * time.Hour)
	r := e.scan(true, false)
	if _, still := e.files()["film0.mkv"]; still || r.Counters.Deleted != 1 {
		t.Fatalf("not deleted after 72h and two full scans: %+v", r.Counters)
	}
	// It comes back: a new row (history of the old one is kept as deleted).
	e.write("film0.mkv", "content0", old)
	if r := e.scan(false, false); r.Counters.New != 1 {
		t.Fatalf("returning file: %+v", r.Counters)
	}
}

func TestMissingThenBackKeepsIdentity(t *testing.T) {
	e := newEnv(t)
	e.write("Dune.mkv", "dune", old)
	e.scan(true, false)
	id0 := e.files()["Dune.mkv"].ID
	_ = os.Rename(filepath.Join(e.root, "Dune.mkv"), filepath.Join(t.TempDir(), "elsewhere.mkv"))
	e.write("other.mkv", "keep the root non-empty", old)
	e.scan(false, false)
	e.write("Dune.mkv", "dune", old)
	e.scan(false, false)
	if got := e.files()["Dune.mkv"]; got.ID != id0 || got.Presence != scanner.Present {
		t.Fatalf("a file back at its path must keep its identity: %+v", got)
	}
}

func TestUnpluggedShareChangesNothing(t *testing.T) {
	e := newEnv(t)
	e.write("Dune.mkv", "dune", old)
	e.scan(true, false)
	if err := os.Rename(e.root, e.root+".unmounted"); err != nil {
		t.Fatal(err)
	}
	_, err := e.sc.Scan(e.ctx, e.src, true, false, nil)
	if !errors.Is(err, scanner.ErrSourceOffline) {
		t.Fatalf("scan of an absent root: %v", err)
	}
	if p := e.files()["Dune.mkv"].Presence; p != scanner.Present {
		t.Fatalf("an unplugged share changed the library: %s", p)
	}
}

func TestEmptyRootAndMassDisappearanceAreAborted(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 20; i++ {
		e.write(fmt.Sprintf("s/film%02d.mkv", i), fmt.Sprint("c", i), old)
	}
	e.scan(true, false)

	// The mount point is there but empty (share not mounted on top of it).
	if err := os.Rename(filepath.Join(e.root, "s"), filepath.Join(t.TempDir(), "s")); err != nil {
		t.Fatal(err)
	}
	r := e.scan(true, false)
	if r.State != "aborted" || r.AbortReason != scanner.AbortEmptyRoot {
		t.Fatalf("empty root: %+v", r)
	}
	for _, f := range e.files() {
		if f.Presence != scanner.Present {
			t.Fatal("an aborted scan changed files")
		}
	}

	// Most files vanish at once (a sub-share missing): aborted too.
	for i := 0; i < 8; i++ {
		e.write(fmt.Sprintf("s/film%02d.mkv", i), fmt.Sprint("c", i), old)
	}
	r = e.scan(false, false)
	if r.State != "aborted" || r.AbortReason != scanner.AbortMassVanish {
		t.Fatalf("mass disappearance: %+v", r)
	}
	// An admin who knows the files are really gone forces the scan.
	r = e.scan(false, true)
	if r.State != "completed" || r.Counters.Missing != 12 {
		t.Fatalf("forced scan: %+v", r)
	}
}

func TestForcedScanOfEmptyRootKeepsIdentities(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 5; i++ {
		e.write(fmt.Sprintf("s/film%d.mkv", i), fmt.Sprint("c", i), old)
	}
	e.scan(true, false)
	before := e.files()
	away := filepath.Join(t.TempDir(), "s")
	if err := os.Rename(filepath.Join(e.root, "s"), away); err != nil {
		t.Fatal(err)
	}
	// The admin confirms the folder was really emptied: files go missing,
	// nothing is deleted at once.
	if r := e.scan(true, true); r.State != "completed" || r.Counters.Missing != 5 || r.Counters.Deleted != 0 {
		t.Fatalf("forced empty root: %+v", r)
	}
	// It was a share after all: back with the same identities.
	if err := os.Rename(away, filepath.Join(e.root, "s")); err != nil {
		t.Fatal(err)
	}
	e.scan(true, false)
	for rel, f := range e.files() {
		if f.Presence != scanner.Present || f.ID != before[rel].ID {
			t.Fatalf("%s after return: %+v (was %+v)", rel, f, before[rel])
		}
	}
}

func TestChangedContentNeedsNewAnalysis(t *testing.T) {
	e := newEnv(t)
	e.write("Dune.mkv", "v1", old)
	e.scan(true, false)
	before := e.files()["Dune.mkv"]
	e.write("Dune.mkv", "version two, longer", old.Add(time.Hour))
	r := e.scan(false, false)
	after := e.files()["Dune.mkv"]
	if r.Counters.Changed != 1 || after.ID != before.ID || string(after.Fingerprint) == string(before.Fingerprint) {
		t.Fatalf("changed file: %+v → %+v (%+v)", before, after, r.Counters)
	}
}

// closeDir takes the right to list a folder away, as a failing disk would.
func closeDir(t *testing.T, dir string) (open func()) {
	t.Helper()
	if runtime.GOOS == "windows" {
		user := os.Getenv("USERNAME")
		if out, err := exec.Command("icacls", dir, "/deny", user+":(RD)").CombinedOutput(); err != nil {
			t.Skipf("icacls: %v %s", err, out)
		}
		open = func() { _ = exec.Command("icacls", dir, "/remove:d", user).Run() }
	} else {
		_ = os.Chmod(dir, 0)
		open = func() { _ = os.Chmod(dir, 0o755) }
	}
	t.Cleanup(open)
	if _, err := os.ReadDir(dir); err == nil {
		t.Skip("this account reads every folder")
	}
	return open
}

// A folder that cannot be listed is not an empty folder: what is known below
// stays as it is, whatever the time and the scans.
func TestAnUnreadableFolderChangesNothingBelow(t *testing.T) {
	e := newEnv(t)
	e.write("A/B/deep.mkv", "deep", old)
	e.write("A/film.mkv", "film", old)
	e.write("C/gone.mkv", "gone", old)
	e.write("C/stays.mkv", "stays", old)
	e.scan(true, false)
	before := e.files()
	open := closeDir(t, filepath.Join(e.root, "A"))
	if err := os.Remove(filepath.Join(e.root, "C", "gone.mkv")); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if r := e.scan(true, false); r.State != "completed" || r.Errors != 1 {
			t.Fatalf("run = %+v", r)
		}
		e.clk.add(73 * time.Hour)
	}
	after := e.files()
	for _, p := range []string{"A/B/deep.mkv", "A/film.mkv"} {
		if got := after[p]; got.ID != before[p].ID || got.Presence != scanner.Present {
			t.Errorf("%s: %+v", p, got)
		}
	}
	if _, still := after["C/gone.mkv"]; still {
		t.Error("a file really gone elsewhere is kept")
	}
	open()
	if r := e.scan(true, false); r.Counters.New+r.Counters.Changed+r.Counters.Missing != 0 {
		t.Fatalf("readable again: %+v", r.Counters)
	}
}

// A date in the future says nothing of a copy: the same size and date from one
// scan to a later one do, and the file then stays in the library.
func TestAFileDatedInTheFutureSettles(t *testing.T) {
	e := newEnv(t)
	future := e.clk.now().AddDate(1, 0, 0)
	e.write("a.mkv", "half", future)
	if r := e.scan(false, false); r.Counters.Settling != 1 {
		t.Fatalf("first seen: %+v", r.Counters)
	}
	e.clk.add(3 * time.Minute)
	e.write("a.mkv", "the whole file", future) // the copy went on
	if r := e.scan(false, false); r.Counters.Settling != 1 {
		t.Fatalf("still written: %+v", r.Counters)
	}
	e.clk.add(time.Minute)
	if r := e.scan(false, false); r.Counters.Settling != 1 {
		t.Fatalf("still for a minute only: %+v", r.Counters)
	}
	e.clk.add(2 * time.Minute)
	for range 3 {
		if r := e.scan(false, false); r.Counters.Settling != 0 {
			t.Fatalf("whole: %+v", r.Counters)
		}
	}
	got := e.files()["a.mkv"]
	if got.Presence != scanner.Present || got.Fingerprint == nil {
		t.Fatalf("file = %+v", got)
	}
	// Moved, it is the same file.
	if err := os.Rename(filepath.Join(e.root, "a.mkv"), filepath.Join(e.root, "b.mkv")); err != nil {
		t.Fatal(err)
	}
	if r := e.scan(false, false); r.Counters.Moved != 1 || e.files()["b.mkv"].ID != got.ID {
		t.Fatalf("moved: %+v %+v", r.Counters, e.files())
	}
}
