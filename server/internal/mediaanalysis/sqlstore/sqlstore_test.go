package sqlstore_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	libstore "protoflix/server/internal/library/sqlstore"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/mediaanalysis/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/scanner"
	scanstore "protoflix/server/internal/scanner/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/storage"
	"protoflix/server/migrations"
)

// fakeProber returns a fixed analysis, fails on "bad.mkv", and can run a
// hook during a probe (to change a file while it is analysed).
type fakeProber struct {
	mu     sync.Mutex
	calls  map[string]int
	during func(rel string)
}

func (p *fakeProber) Probe(_ context.Context, root *storage.Root, rel string) (ma.Analysis, error) {
	p.mu.Lock()
	p.calls[rel]++
	p.mu.Unlock()
	if _, err := root.Stat(rel); err != nil {
		return ma.Analysis{}, err
	}
	if p.during != nil {
		p.during(rel)
	}
	if rel == "bad.mkv" {
		return ma.Analysis{}, errors.New("mediaanalysis: the file could not be read as media: Invalid data found")
	}
	return ma.Analysis{Container: "matroska", Duration: 90 * time.Minute, BitRate: 8_000_000, ParserVersion: ma.ParserVersion,
		Engine: "fake 1", Streams: []ma.Stream{
			{Index: 0, Kind: ma.Video, Codec: "hevc", Width: 3840, Height: 2160, BitDepth: 10, HDR: ma.HDR10, FrameRate: "24000/1001", WPP: true},
			{Index: 1, Kind: ma.Audio, Codec: "eac3", Channels: 6, Language: "fre", Default: true},
			{Index: 2, Kind: ma.Subtitle, Codec: "subrip", Language: "fre", Forced: true, SubtitleFormat: "text"},
		}, Chapters: []ma.Chapter{{Start: 0, End: time.Minute, Title: "Ouverture"}}}, nil
}

type env struct {
	t      *testing.T
	ctx    context.Context
	root   string
	src    scanner.SourceInfo
	sc     *scanner.Scanner
	scans  *scanstore.Store
	store  *sqlstore.Store
	prober *fakeProber
	an     *ma.Analyzer
}

var old = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	data := t.TempDir()
	dbPath := filepath.Join(data, "a.db")
	m, err := sqlitedb.NewMigrator(dbPath, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, dbPath, sqlitedb.Options{})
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
	e := &env{t: t, ctx: ctx, root: root, src: scanner.SourceInfo{ID: lib.Sources[0].ID, Root: lib.Sources[0].Root},
		scans: scanstore.New(db), store: sqlstore.New(db), prober: &fakeProber{calls: map[string]int{}}}
	e.sc = scanner.New(e.scans, scanner.Options{})
	e.an = ma.NewAnalyzer(e.store, e.prober, ma.Options{})
	return e
}

func (e *env) write(rel, content string) {
	e.t.Helper()
	p := filepath.Join(e.root, rel)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
	if err := os.Chtimes(p, old, old); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) scan() {
	e.t.Helper()
	if _, err := e.sc.Scan(e.ctx, e.src, true, false, nil); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) analyse() ma.Counters {
	e.t.Helper()
	c, err := e.an.AnalyseSource(e.ctx, e.src.ID, e.src.Root, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (e *env) fileID(rel string) id.ID {
	e.t.Helper()
	known, err := e.scans.LiveFiles(e.ctx, e.src.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, k := range known {
		if k.RelPath == rel {
			return k.ID
		}
	}
	e.t.Fatalf("%s not indexed", rel)
	return id.ID{}
}

func TestAnalyseStoresStreamsAndChapters(t *testing.T) {
	e := newEnv(t)
	e.write("film.mkv", "video")
	e.write("bad.mkv", "garbage")
	e.scan()

	if n, _ := e.store.Pending(e.ctx, e.src.ID); n != 2 {
		t.Fatalf("pending = %d, want 2", n)
	}
	if c := e.analyse(); c != (ma.Counters{Analysed: 1, Unreadable: 1}) {
		t.Fatalf("counters = %+v", c)
	}
	got, err := e.store.Get(e.ctx, e.fileID("film.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	a := got.Analysis
	if got.Status != "ok" || a.Container != "matroska" || a.Duration != 90*time.Minute || len(a.Streams) != 3 ||
		a.Streams[0].HDR != ma.HDR10 || !a.Streams[0].WPP || a.Streams[1].WPP || a.Streams[0].FrameRate != "24000/1001" || !a.Streams[1].Default ||
		!a.Streams[2].Forced || a.Streams[2].SubtitleFormat != "text" || len(a.Chapters) != 1 || a.Chapters[0].Title != "Ouverture" {
		t.Fatalf("stored analysis: %+v", got)
	}
	bad, err := e.store.Get(e.ctx, e.fileID("bad.mkv"))
	if err != nil || bad.Status != "unreadable" || bad.Error == "" || len(bad.Analysis.Streams) != 0 {
		t.Fatalf("unreadable file: %+v, %v", bad, err)
	}

	// Nothing left: a second run probes nothing, the bad file included.
	if c := e.analyse(); c != (ma.Counters{}) {
		t.Fatalf("second run = %+v", c)
	}
	if e.prober.calls["bad.mkv"] != 1 || e.prober.calls["film.mkv"] != 1 {
		t.Fatalf("calls = %v", e.prober.calls)
	}

	// New content: the scanner resets the analysis, the file is probed again.
	e.write("bad.mkv", "now a real video")
	e.scan()
	if c := e.analyse(); c != (ma.Counters{Unreadable: 1}) || e.prober.calls["bad.mkv"] != 2 {
		t.Fatalf("after change: %+v, calls %v", c, e.prober.calls)
	}
}

func TestAnalysisDiscardedWhenFileChangesMeanwhile(t *testing.T) {
	e := newEnv(t)
	e.write("film.mkv", "v1")
	e.scan()
	e.prober.during = func(rel string) {
		e.prober.during = nil
		e.write(rel, "v2, a different and longer content")
		e.scan() // the scanner records the new size while ffprobe runs
	}
	if c := e.analyse(); c != (ma.Counters{Changed: 1}) {
		t.Fatalf("counters = %+v", c)
	}
	if _, err := e.store.Get(e.ctx, e.fileID("film.mkv")); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("stale analysis stored: %v", err)
	}
	// The next run analyses the new content.
	if c := e.analyse(); c != (ma.Counters{Analysed: 1}) {
		t.Fatalf("next run = %+v", c)
	}
}

func TestAnalyseWithoutEngine(t *testing.T) {
	e := newEnv(t)
	an := ma.NewAnalyzer(e.store, nil, ma.Options{})
	if _, err := an.AnalyseSource(e.ctx, e.src.ID, e.src.Root, nil); !errors.Is(err, ma.ErrEngineMissing) {
		t.Fatalf("err = %v", err)
	}
}
