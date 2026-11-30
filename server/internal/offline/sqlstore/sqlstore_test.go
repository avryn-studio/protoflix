package sqlstore_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/offline"
	"protoflix/server/internal/offline/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/transcoding"
	"protoflix/server/migrations"
)

type env struct {
	t     *testing.T
	ctx   context.Context
	db    *sqlitedb.DB
	store *sqlstore.Store
	queue *jobs.Queue
	dir   string
	root  string
	item  id.ID
	media catalog.Playable
	mode  playback.Mode // what the playback decision says
	svc   *offline.Service
	now   time.Time
}

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Writer().ExecContext(e.ctx, q, args...); err != nil {
		e.t.Fatalf("%v\n%s", err, q)
	}
}

func (e *env) count(q string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.Reader().QueryRowContext(e.ctx, q, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// newEnv: one film on disk, its playable file, a service over a real queue.
func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "o.db")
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
	q, err := jobs.NewQueue(db, jobs.QueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { q.Close() })
	e := &env{t: t, ctx: ctx, db: db, store: sqlstore.New(db), queue: q, dir: filepath.Join(dir, "offline"),
		root: filepath.Join(dir, "films"), mode: playback.DirectPlay, now: time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)}
	if err := os.MkdirAll(e.root, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.root, "film.mkv"), []byte("matroska!"), 0o640); err != nil {
		t.Fatal(err)
	}
	lib, src, ed, ver, file := id.New(), id.New(), id.New(), id.New(), id.New()
	e.item = id.New()
	e.exec(`INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?, 'Films', 'movies', 0, 0)`, lib.Bytes())
	e.exec(`INSERT INTO library_sources (id, library_id, root_path, state, state_since, created_at) VALUES (?, ?, ?, 'online', 0, 0)`,
		src.Bytes(), lib.Bytes(), filepath.ToSlash(e.root))
	e.exec(`INSERT INTO media_items (id, library_id, kind, root_id, match_key, title, sort_title, match_state, added_at, created_at, updated_at)
		VALUES (?, ?, 'movie', ?, 'k', 'Film', 'Film', 'auto', 0, 0, 0)`, e.item.Bytes(), lib.Bytes(), e.item.Bytes())
	e.exec(`INSERT INTO editions (id, item_id, created_at) VALUES (?, ?, 0)`, ed.Bytes(), e.item.Bytes())
	e.exec(`INSERT INTO media_versions (id, edition_id, created_at) VALUES (?, ?, 0)`, ver.Bytes(), ed.Bytes())
	e.exec(`INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since, first_seen_at, last_seen_at, created_at, updated_at, version_id, identify_state)
		VALUES (?, ?, 'film.mkv', 9, 0, 'present', 0, 0, 0, 0, 0, ?, 'linked')`, file.Bytes(), src.Bytes(), ver.Bytes())
	e.media = catalog.Playable{ItemID: e.item, VersionID: ver, FileID: file, SourceRoot: e.root, RelPath: "film.mkv", Size: 9,
		Container: "matroska", Duration: time.Hour, Streams: []ma.Stream{
			{Index: 0, Kind: ma.Video, Codec: "hevc", Height: 2160, BitDepth: 10, HDR: "hdr10"},
			{Index: 1, Kind: ma.Audio, Codec: "eac3", Channels: 6, Default: true}}}
	e.svc = offline.New(offline.Options{Store: e.store, Jobs: q, Dir: e.dir, CanConvert: true, Now: func() time.Time { return e.now },
		Media: func(_ context.Context, _ identity.Principal, item id.ID, _ *id.ID) (catalog.Playable, error) {
			if item != e.item {
				return catalog.Playable{}, offline.ErrNotFound
			}
			return e.media, nil
		},
		Plan: func(context.Context, identity.Principal, playback.Request) (playback.Plan, error) {
			return playback.Plan{Mode: e.mode}, nil
		}})
	return e
}

func (e *env) account(allowed bool) identity.Principal {
	e.t.Helper()
	a := id.New()
	e.exec(`INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
		VALUES (?, ?, ?, 'x', 'adult', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, a.Bytes(), a.String()+"@x.test", a.String()+"@x.test")
	return identity.Principal{AccountID: a, Role: identity.RoleAdult, Policy: identity.Policy{OfflineAllowed: allowed}}
}

// A right of its own; a phone that plays the file keeps it as it is, asked once.
func TestTheOriginalWhenThePhonePlaysIt(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.Ask(e.ctx, e.account(false), offline.Request{Item: e.item}); err != offline.ErrForbidden {
		t.Fatalf("without the right: %v", err)
	}
	p := e.account(true)
	v, err := e.svc.Ask(e.ctx, p, offline.Request{Item: e.item})
	if err != nil {
		t.Fatal(err)
	}
	if v.Mode != offline.ModeOriginal || v.State != offline.Ready || v.SizeBytes != 9 || v.Container != "matroska" {
		t.Fatalf("copy: %+v", v)
	}
	again, err := e.svc.Ask(e.ctx, p, offline.Request{Item: e.item})
	if err != nil || again.ID != v.ID {
		t.Fatalf("asked twice: %v %s != %s", err, again.ID, v.ID)
	}
	cid, _ := id.Decode(id.OfflineCopy, v.ID)
	f, err := e.svc.Open(e.ctx, p, cid)
	if err != nil {
		t.Fatal(err)
	}
	f.Body.Close()
	if f.Size != 9 || f.Type != "video/x-matroska" {
		t.Fatalf("file: %+v", f)
	}
	if _, err := e.svc.Open(e.ctx, e.account(true), cid); err != offline.ErrNotFound {
		t.Fatalf("someone else's copy: %v", err)
	}
	if list, _ := e.svc.List(e.ctx, p); len(list) != 1 {
		t.Fatalf("list: %v", list)
	}
}

type fakeConverter struct{ spec transcoding.ConvertSpec }

func (f *fakeConverter) Convert(_ context.Context, s transcoding.ConvertSpec, dir, name string, progress func(float64)) error {
	f.spec = s
	progress(0.5)
	return os.WriteFile(filepath.Join(dir, name), []byte("mp4 copy"), 0o640)
}

// A file the phone cannot play becomes a conversion, made by a job.
func TestAConversionOtherwise(t *testing.T) {
	e := newEnv(t)
	e.mode = playback.Transcode
	p := e.account(true)
	v, err := e.svc.Ask(e.ctx, p, offline.Request{Item: e.item})
	if err != nil {
		t.Fatal(err)
	}
	if v.Mode != offline.ModeConverted || v.Quality != "high" || v.State != offline.Preparing || v.Container != "mp4" {
		t.Fatalf("copy: %+v", v)
	}
	cid, _ := id.Decode(id.OfflineCopy, v.ID)
	if _, err := e.svc.Open(e.ctx, p, cid); err != offline.ErrNotReady {
		t.Fatalf("before the conversion: %v", err)
	}
	c, err := e.store.Get(e.ctx, p.AccountID, cid)
	if err != nil || c.Job == nil {
		t.Fatalf("job: %v %+v", err, c)
	}
	j, err := e.queue.Get(e.ctx, *c.Job)
	if err != nil {
		t.Fatal(err)
	}
	conv := &fakeConverter{}
	h := offline.Handler(e.store, conv, e.dir, func() time.Time { return e.now })
	if _, err := h(e.ctx, jobs.Lease{JobID: j.ID, Payload: j.Payload, Attempt: 1, MaxAttempts: 2}, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	if conv.spec.CopyVideo || !conv.spec.ToneMap || conv.spec.Height != 1080 || conv.spec.CopyAudio || conv.spec.AudioIndex != 1 {
		t.Fatalf("spec: %+v", conv.spec)
	}
	got, _ := e.svc.Get(e.ctx, p, cid)
	if got.State != offline.Ready || got.SizeBytes != 8 {
		t.Fatalf("after: %+v", got)
	}
	f, err := e.svc.Open(e.ctx, p, cid)
	if err != nil {
		t.Fatal(err)
	}
	f.Body.Close()
	if f.Type != "video/mp4" {
		t.Fatalf("file: %+v", f)
	}
	if err := e.svc.Remove(e.ctx, p, cid); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(e.dir); len(left) != 0 {
		t.Fatalf("files left: %v", left)
	}
}

// What was watched offline counts, only for titles kept, and a first end enters the history once.
func TestProgressWatchedOffline(t *testing.T) {
	e := newEnv(t)
	p := e.account(true)
	stranger := id.New()
	if err := e.svc.SaveProgress(e.ctx, p, []offline.ProgressEntry{{Item: e.item, PositionMs: 1000, At: e.now}}); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM playback_progress`); n != 0 {
		t.Fatalf("progress without a copy: %d", n)
	}
	if _, err := e.svc.Ask(e.ctx, p, offline.Request{Item: e.item}); err != nil {
		t.Fatal(err)
	}
	end := []offline.ProgressEntry{{Item: e.item, PositionMs: 3_600_000, DurationMs: 3_600_000, Completed: true, At: e.now.Add(time.Hour)},
		{Item: stranger, PositionMs: 5, At: e.now}}
	for range 2 {
		if err := e.svc.SaveProgress(e.ctx, p, end); err != nil {
			t.Fatal(err)
		}
	}
	var at int64
	if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT client_event_at FROM playback_progress WHERE completed = 1`).Scan(&at); err != nil {
		t.Fatal(err)
	}
	if at != e.now.UnixMilli() {
		t.Fatalf("a clock ahead is brought back to now: %d", at)
	}
	if n := e.count(`SELECT count(*) FROM watch_history`); n != 1 {
		t.Fatalf("history: %d", n)
	}
}

// The folder keeps only the copies still wanted.
func TestStrayFilesGo(t *testing.T) {
	e := newEnv(t)
	if err := os.MkdirAll(e.dir, 0o750); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(e.dir, id.Encode(id.OfflineCopy, id.New())+".mp4")
	if err := os.WriteFile(stray, nil, 0o640); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(e.ctx, 300*time.Millisecond)
	defer cancel()
	e.svc.Run(ctx) // cleans at once, then waits for the next day
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Fatalf("stray file kept: %v", err)
	}
}

// A picture that already fits is copied; nothing is made larger.
func TestConvertSpec(t *testing.T) {
	m := catalog.Playable{Streams: []ma.Stream{{Index: 0, Kind: ma.Video, Codec: "h264", Height: 720, BitDepth: 8, HDR: ma.SDR, BitRate: 2_500_000},
		{Index: 1, Kind: ma.Audio, Codec: "aac", Channels: 2}}}
	s := offline.ConvertSpec(m, offline.Qualities["medium"])
	if !s.CopyVideo || !s.CopyAudio {
		t.Fatalf("medium: %+v", s)
	}
	s = offline.ConvertSpec(m, offline.Qualities["high"])
	if s.Height != 0 {
		t.Fatalf("made larger: %+v", s)
	}
	s = offline.ConvertSpec(m, offline.Qualities["low"])
	if s.CopyVideo || s.Height != 480 {
		t.Fatalf("low: %+v", s)
	}
}
