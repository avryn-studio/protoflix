package privatespace_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	catstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/identity"
	idstore "protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/library"
	libstore "protoflix/server/internal/library/sqlstore"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/mediaanalysis/ffprobe"
	masqlstore "protoflix/server/internal/mediaanalysis/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
	playstore "protoflix/server/internal/playback/sqlstore"
	"protoflix/server/internal/privatespace"
	"protoflix/server/internal/privatespace/sqlstore"
	"protoflix/server/internal/scanner"
	scanstore "protoflix/server/internal/scanner/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/storage"
	"protoflix/server/migrations"
)

const quota = int64(50 << 20)

type env struct {
	t                *testing.T
	ctx              context.Context
	db               *sqlitedb.DB
	svc              *privatespace.Service
	libs             *library.Service
	cat              *catalog.Service
	ident            *catalog.Identifier
	an               *ma.Analyzer
	sc               *scanner.Scanner
	alice, bob, boss identity.Principal
	dir, ff          string
	free             int64
	store            *catstore.Store
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ff, err1 := exec.LookPath("ffmpeg")
	probe, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		if os.Getenv("PROTOFLIX_REQUIRE_MEDIA_TESTS") != "" {
			t.Fatal("ffmpeg and ffprobe are required")
		}
		t.Skip("ffmpeg or ffprobe not found")
	}
	ctx := context.Background()
	data := t.TempDir()
	path := filepath.Join(data, "p.db")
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
	e := &env{t: t, ctx: ctx, db: db, dir: filepath.Join(data, "private"), ff: ff, free: 1 << 50}
	prober := ffprobe.New(ctx, probe)
	e.libs = library.NewService(libstore.New(db), library.Options{DataDir: data})
	e.sc = scanner.New(scanstore.New(db), scanner.Options{})
	e.an = ma.NewAnalyzer(masqlstore.New(db), prober, ma.Options{})
	e.store = catstore.New(db)
	e.ident = catalog.NewIdentifier(e.store, catalog.IdentifierOptions{Analyses: true})
	e.cat = catalog.NewService(e.store, e.libs.VisibleIDs)
	e.cat.SetPrivate(func(ctx context.Context, p identity.Principal) (id.ID, bool) {
		l, _, ok, err := e.libs.PrivateOf(ctx, p.AccountID)
		return l.ID, err == nil && ok
	})
	e.cat.EnableMusic(catalog.MusicOptions{Store: e.store, CoverDir: filepath.Join(data, "covers")})
	e.svc, err = privatespace.New(sqlstore.New(db), e.libs, privatespace.Options{Dir: e.dir, Prober: prober, IsMedia: scanner.Indexable,
		Free: func(string) (int64, bool) { return e.free, true }, MinFree: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	ids, err := identity.NewService(idstore.New(db), identity.Options{Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2)})
	if err != nil {
		t.Fatal(err)
	}
	meta := identity.RequestMeta{ClientIP: netip.MustParseAddr("192.168.1.2"), Network: identity.NetworkLocal}
	dev := identity.DeviceInfo{Name: "t", Client: "t"}
	g, err := ids.Setup(ctx, identity.NewAccount{Email: "boss@example.test", Password: "correct horse battery", DisplayName: "Boss"}, dev, "", meta)
	if err != nil {
		t.Fatal(err)
	}
	e.boss, _ = ids.Authenticate(ctx, g.Token, meta)
	e.boss.Policy.PrivateQuotaBytes = quota
	mk := func(email string) identity.Principal {
		pol := identity.DefaultPolicy(identity.RoleAdult)
		pol.PrivateQuotaBytes = quota
		inv, err := ids.CreateInvitation(ctx, e.boss, identity.InvitationRequest{Role: identity.RoleAdult, Policy: &pol})
		if err != nil {
			t.Fatal(err)
		}
		a, err := ids.AcceptInvitation(ctx, inv.Code, identity.NewAccount{Email: email, Password: "another long password", DisplayName: email[:1]}, dev, "", meta)
		if err != nil {
			t.Fatal(err)
		}
		p, err := ids.Authenticate(ctx, a.Token, meta)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	e.alice, e.bob = mk("alice@example.test"), mk("bob@example.test")
	return e
}

// media makes a small real file.
func (e *env) media(name string, args ...string) []byte {
	e.t.Helper()
	p := filepath.Join(e.t.TempDir(), name)
	a := append([]string{"-v", "error", "-y"}, args...)
	if out, err := exec.Command(e.ff, append(a, p)...).CombinedOutput(); err != nil {
		e.t.Fatalf("%v %s", err, out)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		e.t.Fatal(err)
	}
	return b
}

func (e *env) video() []byte {
	return e.media("v.mkv", "-f", "lavfi", "-i", "testsrc2=s=160x90:d=2", "-f", "lavfi", "-i", "sine=d=2", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac")
}

func (e *env) song() []byte {
	return e.media("s.mp3", "-f", "lavfi", "-i", "sine=d=2", "-metadata", "title=Secret Song", "-metadata", "artist=Private Artist", "-metadata", "album=Private Album")
}

func (e *env) send(p identity.Principal, name string, body []byte) string {
	e.t.Helper()
	st, err := e.svc.Create(e.ctx, p, name, int64(len(body)))
	if err != nil {
		e.t.Fatal(err)
	}
	upload, _ := id.Decode(id.Upload, st.ID)
	_, done, err := e.svc.Append(e.ctx, p, upload, 0, bytes.NewReader(body))
	if err != nil || !done {
		e.t.Fatalf("append: %v, done=%v", err, done)
	}
	return st.ID
}

// sync does what the jobs do after an upload.
func (e *env) sync(p identity.Principal) library.Library {
	e.t.Helper()
	l, src, ok, err := e.libs.PrivateOf(e.ctx, p.AccountID)
	if err != nil || !ok {
		e.t.Fatalf("no private library: %v", err)
	}
	if _, err := e.sc.Scan(e.ctx, scanner.SourceInfo{ID: src.ID, Root: src.Root}, true, false, nil); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.an.AnalyseSource(e.ctx, src.ID, src.Root, nil); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.ident.IdentifySource(e.ctx, catalog.SourceInfo{ID: src.ID, LibraryID: l.ID, LibraryKind: "private", Root: src.Root}, nil); err != nil {
		e.t.Fatal(err)
	}
	return l
}

func TestAnUploadResumesAfterACut(t *testing.T) {
	e := newEnv(t)
	body := e.video()
	st, err := e.svc.Create(e.ctx, e.alice, "Vacances 2024.mkv", int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	upload, _ := id.Decode(id.Upload, st.ID)
	// The connection falls in the middle of a piece: what arrived stays.
	half := len(body) / 2
	cut := io.MultiReader(bytes.NewReader(body[:half]), errReader{})
	if _, done, err := e.svc.Append(e.ctx, e.alice, upload, 0, cut); err == nil || done {
		t.Fatalf("cut unnoticed: %v, %v", err, done)
	}
	cur, err := e.svc.Offset(e.ctx, e.alice, upload)
	if err != nil || cur.Offset != int64(half) {
		t.Fatalf("offset %d, want %d (%v)", cur.Offset, half, err)
	}
	// At a wrong place: refused, nothing written.
	if _, _, err := e.svc.Append(e.ctx, e.alice, upload, 3, bytes.NewReader(body)); !errors.Is(err, privatespace.ErrOffset) {
		t.Fatalf("wrong offset: %v", err)
	}
	if _, done, err := e.svc.Append(e.ctx, e.alice, upload, int64(half), bytes.NewReader(body[half:])); err != nil || !done {
		t.Fatalf("resume: %v, %v", err, done)
	}
	l := e.sync(e.alice)
	page, err := e.cat.List(e.ctx, e.alice, catalog.Query{Libraries: []id.ID{l.ID}})
	if err != nil || len(page.Items) != 1 || !strings.Contains(page.Items[0].Title, "Vacances") {
		t.Fatalf("items: %+v, %v", page.Items, err)
	}
	if e.svc.Usage(e.ctx, e.alice.AccountID) != int64(len(body)) {
		t.Fatalf("usage %d", e.svc.Usage(e.ctx, e.alice.AccountID))
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

func TestLimitsAreCheckedBeforeTheFirstByte(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.Create(e.ctx, e.alice, "x.mkv", quota+1); !errors.Is(err, privatespace.ErrQuota) {
		t.Fatalf("over quota: %v", err)
	}
	// What is reserved counts.
	if _, err := e.svc.Create(e.ctx, e.alice, "a.mkv", quota-10); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Create(e.ctx, e.alice, "b.mkv", 11); !errors.Is(err, privatespace.ErrQuota) {
		t.Fatalf("two together over quota: %v", err)
	}
	if _, err := e.svc.Create(e.ctx, e.bob, "x.exe", 10); !errors.Is(err, privatespace.ErrBadType) {
		t.Fatalf("exe: %v", err)
	}
	if _, err := e.svc.Create(e.ctx, e.bob, "notes.pdf", 10); !errors.Is(err, privatespace.ErrBadType) {
		t.Fatalf("neither a medium nor a picture: %v", err)
	}
	none := e.bob
	none.Policy.PrivateQuotaBytes = 0
	if _, err := e.svc.Create(e.ctx, none, "x.mkv", 10); !errors.Is(err, privatespace.ErrDisabled) {
		t.Fatalf("no quota: %v", err)
	}
	e.free = 1 << 30
	if _, err := e.svc.Create(e.ctx, e.bob, "x.mkv", 10); !errors.Is(err, privatespace.ErrStorageFull) {
		t.Fatalf("disk: %v", err)
	}
}

func TestANameCannotLeaveTheSpace(t *testing.T) {
	e := newEnv(t)
	body := e.video()
	e.send(e.alice, "../../../../evil.mkv", body)
	e.send(e.alice, `..\..\evil2.mkv`, body)
	var found []string
	_ = filepath.WalkDir(filepath.Dir(e.dir), func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.Contains(p, "evil") {
			found = append(found, p)
		}
		return nil
	})
	if len(found) != 2 {
		t.Fatalf("files: %v", found)
	}
	for _, p := range found {
		rel, err := filepath.Rel(e.dir, p)
		if err != nil || strings.HasPrefix(rel, "..") {
			t.Fatalf("outside the space: %s", p)
		}
	}
}

func TestSomethingThatIsNotMediaIsRefusedAtTheEnd(t *testing.T) {
	e := newEnv(t)
	body := []byte("<!doctype html><script>alert(1)</script>" + strings.Repeat(" ", 4096))
	st, err := e.svc.Create(e.ctx, e.alice, "film.mkv", int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	upload, _ := id.Decode(id.Upload, st.ID)
	if _, _, err := e.svc.Append(e.ctx, e.alice, upload, 0, bytes.NewReader(body)); !errors.Is(err, privatespace.ErrNotMedia) {
		t.Fatalf("a page accepted: %v", err)
	}
	if e.svc.Usage(e.ctx, e.alice.AccountID) != 0 {
		t.Fatal("kept on the disk")
	}
	sp, _ := e.svc.SpaceOf(e.ctx, e.alice)
	if sp.ReservedBytes != 0 || len(sp.Uploads) != 0 {
		t.Fatalf("still reserved: %+v", sp)
	}
}

// Bob, and the administrator, have no way in: not by a list, a search, an id,
// a playback session, an upload or a deletion.
func TestNobodyElseReadsASpace(t *testing.T) {
	e := newEnv(t)
	e.send(e.alice, "Secret Video.mkv", e.video())
	e.send(e.alice, "song.mp3", e.song())
	inProgress, err := e.svc.Create(e.ctx, e.alice, "Later.mkv", 100)
	if err != nil {
		t.Fatal(err)
	}
	l := e.sync(e.alice)
	own, err := e.cat.List(e.ctx, e.alice, catalog.Query{Libraries: []id.ID{l.ID}})
	if err != nil || len(own.Items) != 1 {
		t.Fatalf("owner: %+v, %v", own.Items, err)
	}
	video, _ := id.Decode(id.Item, own.Items[0].ID)
	albums, err := e.cat.Albums(e.ctx, e.alice, catalog.MusicQuery{Library: &l.ID}, "")
	if err != nil || len(albums.Items) != 1 || albums.Items[0].Title != "Private Album" {
		t.Fatalf("owner's albums: %+v, %v", albums.Items, err)
	}
	album, _ := id.Decode(id.Item, albums.Items[0].ID)
	artist, _ := id.Decode(id.Artist, albums.Items[0].Artist.ID)
	detail, err := e.cat.AlbumOf(e.ctx, e.alice, album)
	if err != nil {
		t.Fatal(err)
	}
	track, _ := id.Decode(id.Item, detail.Tracks[0].ID)
	upload, _ := id.Decode(id.Upload, inProgress.ID)

	for name, p := range map[string]identity.Principal{"another account": e.bob, "the administrator": e.boss} {
		t.Run(name, func(t *testing.T) {
			ls, err := e.libs.List(e.ctx, p)
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range ls {
				if x.ID == l.ID {
					t.Fatal("in the list of libraries")
				}
			}
			if _, err := e.libs.Get(e.ctx, p, l.ID); !errors.Is(err, library.ErrNotFound) {
				t.Fatalf("library by id: %v", err)
			}
			page, err := e.cat.List(e.ctx, p, catalog.Query{})
			if err != nil || len(page.Items) != 0 {
				t.Fatalf("catalogue: %+v, %v", page.Items, err)
			}
			page, err = e.cat.List(e.ctx, p, catalog.Query{Libraries: []id.ID{l.ID}})
			if err != nil || len(page.Items) != 0 {
				t.Fatalf("catalogue by library id: %+v, %v", page.Items, err)
			}
			found, err := e.cat.Search(e.ctx, p, "Secret", "", 20)
			if err != nil || len(found.Items) != 0 {
				t.Fatalf("search: %+v, %v", found.Items, err)
			}
			for what, it := range map[string]id.ID{"video": video, "album": album, "track": track} {
				if _, err := e.cat.Get(e.ctx, p, it); !errors.Is(err, catalog.ErrNotFound) {
					t.Fatalf("%s by id: %v", what, err)
				}
				if _, err := e.cat.Playable(e.ctx, p, it, nil); !errors.Is(err, catalog.ErrNotFound) && !errors.Is(err, catalog.ErrNotPlayable) {
					t.Fatalf("%s playable: %v", what, err)
				}
				if err := e.svc.DeleteItem(e.ctx, p, it, "item"); !errors.Is(err, privatespace.ErrNotFound) {
					t.Fatalf("%s deleted: %v", what, err)
				}
			}
			a, err := e.cat.Albums(e.ctx, p, catalog.MusicQuery{Library: &l.ID}, "")
			if err != nil || a.Total != 0 {
				t.Fatalf("albums by library id: %+v, %v", a, err)
			}
			if _, err := e.cat.AlbumOf(e.ctx, p, album); !errors.Is(err, catalog.ErrNotFound) {
				t.Fatalf("album: %v", err)
			}
			if _, err := e.cat.ArtistOf(e.ctx, p, artist); !errors.Is(err, catalog.ErrNotFound) {
				t.Fatalf("artist: %v", err)
			}
			if _, err := e.cat.AlbumCover(e.ctx, p, album); !errors.Is(err, catalog.ErrNotFound) {
				t.Fatalf("cover: %v", err)
			}
			s, err := e.cat.SearchMusic(e.ctx, p, "secret", 10)
			if err != nil || len(s.Tracks)+len(s.Albums)+len(s.Artists) != 0 {
				t.Fatalf("music search: %+v, %v", s, err)
			}
			if _, err := e.svc.Offset(e.ctx, p, upload); !errors.Is(err, privatespace.ErrNotFound) {
				t.Fatalf("upload seen: %v", err)
			}
			if _, _, err := e.svc.Append(e.ctx, p, upload, 0, strings.NewReader("x")); !errors.Is(err, privatespace.ErrNotFound) {
				t.Fatalf("upload written: %v", err)
			}
			if err := e.svc.Abort(e.ctx, p, upload); !errors.Is(err, privatespace.ErrNotFound) {
				t.Fatalf("upload cancelled: %v", err)
			}
			sp, err := e.svc.SpaceOf(e.ctx, p)
			if err != nil || sp.UsedBytes != 0 || len(sp.Uploads) != 0 {
				t.Fatalf("space: %+v, %v", sp, err)
			}
		})
	}

	// The administrator's actions by item id.
	title := "Pirate"
	if _, err := e.cat.Correct(e.ctx, e.boss, video, catalog.Correction{"title": []byte(`"` + title + `"`)}); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("corrected: %v", err)
	}
	if _, err := e.cat.Dismiss(e.ctx, e.boss, video); err == nil {
		t.Fatal("dismissed")
	}

	// A folder of a space cannot become a library.
	if pc, err := e.libs.TestPath(e.ctx, e.boss, filepath.Join(e.dir, "x")); err == nil && pc.Problem == "" {
		t.Fatalf("a space offered as a library: %+v", pc)
	}

	// What administrators see of a reading: not its title.
	plays := playstore.New(e.db)
	rec := playback.Record{ID: id.New(), AccountID: e.alice.AccountID, ItemID: video, Mode: playback.DirectPlay, State: "ready", Network: "local"}
	pl, err := e.cat.Playable(e.ctx, e.alice, video, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec.VersionID, rec.FileID = pl.VersionID, pl.FileID
	rec.Plan = playback.Plan{Tracks: []playback.Track{}, Reasons: []playback.Reason{}}
	now := time.Now().UTC().Truncate(time.Millisecond)
	rec.StartedAt, rec.LastActivity = now, now
	if err := plays.Create(e.ctx, rec); err != nil {
		t.Fatal(err)
	}
	live, err := plays.Live(e.ctx, now.Add(-time.Minute), 10)
	if err != nil || len(live) != 1 {
		t.Fatalf("live: %+v, %v", live, err)
	}
	if live[0].Title != playback.PrivateContentTitle || !live[0].Private || live[0].Episode != nil {
		t.Fatalf("title shown: %+v", live[0].Title)
	}
}

func TestItStaysOutOfWhatItsOwnerSeesByDefault(t *testing.T) {
	e := newEnv(t)
	e.send(e.alice, "Secret Video.mkv", e.video())
	e.send(e.alice, "song.mp3", e.song())
	e.sync(e.alice)
	page, err := e.cat.List(e.ctx, e.alice, catalog.Query{})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("on the home page: %+v, %v", page.Items, err)
	}
	found, err := e.cat.Search(e.ctx, e.alice, "Secret", "", 20)
	if err != nil || len(found.Items) != 0 {
		t.Fatalf("in the search: %+v, %v", found.Items, err)
	}
	a, err := e.cat.Albums(e.ctx, e.alice, catalog.MusicQuery{}, "")
	if err != nil || a.Total != 0 {
		t.Fatalf("in the albums: %+v, %v", a, err)
	}
}

func TestTheOwnerDeletesFromTheDisk(t *testing.T) {
	e := newEnv(t)
	body := e.video()
	e.send(e.alice, "Video.mkv", body)
	l := e.sync(e.alice)
	page, err := e.cat.List(e.ctx, e.alice, catalog.Query{Libraries: []id.ID{l.ID}})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("%+v %v", page, err)
	}
	item, _ := id.Decode(id.Item, page.Items[0].ID)
	if err := e.svc.DeleteItem(e.ctx, e.alice, item, ""); !errors.Is(err, privatespace.ErrNeedConfirm) {
		t.Fatalf("no confirmation: %v", err)
	}
	if err := e.svc.DeleteItem(e.ctx, e.alice, item, "item"); err != nil {
		t.Fatal(err)
	}
	if e.svc.Usage(e.ctx, e.alice.AccountID) != 0 {
		t.Fatal("still on the disk")
	}
	page, err = e.cat.List(e.ctx, e.alice, catalog.Query{Libraries: []id.ID{l.ID}})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("still listed: %+v, %v", page.Items, err)
	}
}

// failingProber fails as a busy or broken server does, then answers.
type failingProber struct {
	err error
	out ma.Analysis
}

func (p *failingProber) Probe(context.Context, *storage.Root, string) (ma.Analysis, error) {
	return p.out, p.err
}

// A whole file that could not be checked is kept: sending its end again, with
// nothing left to send, checks it again.
func TestAnUploadNotCheckedIsKept(t *testing.T) {
	e := newEnv(t)
	p := &failingProber{err: errors.New("ffprobe: timed out")}
	svc, err := privatespace.New(sqlstore.New(e.db), e.libs, privatespace.Options{Dir: e.dir, Prober: p, IsMedia: scanner.Indexable,
		Free: func(string) (int64, bool) { return e.free, true }, MinFree: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{"film.mkv": []byte("a film"), "photo.png": []byte("\x89PNG\r\n\x1a\n and a picture")} {
		p.err = errors.New("ffprobe: timed out")
		size := int64(len(body))
		st, err := svc.Create(e.ctx, e.alice, name, size)
		if err != nil {
			t.Fatal(name, err)
		}
		upload, _ := id.Decode(id.Upload, st.ID)
		if _, done, err := svc.Append(e.ctx, e.alice, upload, 0, bytes.NewReader(body)); err == nil || done || errors.Is(err, privatespace.ErrNotMedia) {
			t.Fatalf("%s: done %v, %v", name, done, err)
		}
		if st, err := svc.Offset(e.ctx, e.alice, upload); err != nil || st.Offset != size {
			t.Fatalf("%s lost: %+v %v", name, st, err)
		}
		p.err, p.out = nil, ma.Analysis{Streams: []ma.Stream{{Kind: ma.Video, Width: 10, Height: 10}}}
		if _, done, err := svc.Append(e.ctx, e.alice, upload, size, bytes.NewReader(nil)); err != nil || !done {
			t.Fatalf("%s again: done %v, %v", name, done, err)
		}
	}
}

// The private spaces moved (a data directory copied elsewhere, or another
// setting): what the library still shows is counted, the source follows its
// folder once the old one is gone, and a new file is seen all the same.
func TestTheSpaceFollowsItsFolder(t *testing.T) {
	e := newEnv(t)
	old := e.dir
	oldDir := e.svc.AccountDir(e.alice.AccountID)
	if err := os.MkdirAll(oldDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "film.mkv"), make([]byte, 700), 0o600); err != nil {
		t.Fatal(err)
	}
	lib, src, err := e.libs.EnsurePrivate(e.ctx, e.alice.AccountID, oldDir)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := privatespace.New(sqlstore.New(e.db), e.libs, privatespace.Options{Dir: filepath.Join(t.TempDir(), "private")})
	if err != nil {
		t.Fatal(err)
	}
	// The files stayed behind: this said 0.
	if sp, err := moved.SpaceOf(e.ctx, e.alice); err != nil || sp.UsedBytes != 700 {
		t.Fatalf("used %d (%v), want 700", sp.UsedBytes, err)
	}
	// Both folders there: a second source, so that new files are seen too.
	newDir := moved.AccountDir(e.alice.AccountID)
	if err := os.MkdirAll(newDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, "autre.mkv"), make([]byte, 50), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := moved.Settle(e.ctx); err != nil {
		t.Fatal(err)
	}
	if l, _, _, _ := e.libs.PrivateOf(e.ctx, e.alice.AccountID); l.ID != lib.ID || len(l.Sources) != 2 || moved.Usage(e.ctx, e.alice.AccountID) != 750 {
		t.Fatalf("sources %+v, usage %d", l.Sources, moved.Usage(e.ctx, e.alice.AccountID))
	}

	// Another account's whole folder moved: same source, new place.
	bobOld := e.svc.AccountDir(e.bob.AccountID)
	if err := os.MkdirAll(bobOld, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, src, err = e.libs.EnsurePrivate(e.ctx, e.bob.AccountID, bobOld); err != nil {
		t.Fatal(err)
	}
	bobNew := moved.AccountDir(e.bob.AccountID)
	if err := os.Rename(bobOld, bobNew); err != nil {
		t.Fatal(err)
	}
	if err := moved.Settle(e.ctx); err != nil {
		t.Fatal(err)
	}
	if l, _, _, _ := e.libs.PrivateOf(e.ctx, e.bob.AccountID); len(l.Sources) != 1 || l.Sources[0].ID != src.ID || l.Sources[0].Root != bobNew {
		t.Fatalf("after the move from %s: %+v", old, l.Sources)
	}
}
