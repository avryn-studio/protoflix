package sqlstore_test

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/books"
	"protoflix/server/internal/books/booktest"
	"protoflix/server/internal/books/sqlstore"
	"protoflix/server/internal/identity"
	idstore "protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/library"
	libstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/scanner"
	scanstore "protoflix/server/internal/scanner/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

type env struct {
	t                *testing.T
	ctx              context.Context
	path, dir, cache string
	db               *sqlitedb.DB
	libs             *library.Service
	ids              *identity.Service
	sc               *scanner.Scanner
	svc              *books.Service
	shelf            library.Library
	boss, alice, kid identity.Principal
	written          int
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, ctx: t.Context()}
	data := t.TempDir()
	e.path, e.dir, e.cache = filepath.Join(data, "p.db"), filepath.Join(data, "livres"), filepath.Join(data, "cache")
	if err := os.MkdirAll(e.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	m, err := sqlitedb.NewMigrator(e.path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(e.ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	if e.db, err = sqlitedb.Open(e.ctx, e.path, sqlitedb.Options{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.db.Close() })
	e.libs = library.NewService(libstore.New(e.db), library.Options{DataDir: filepath.Join(data, "data")})
	e.sc = scanner.New(scanstore.New(e.db), scanner.Options{})
	e.svc = books.New(sqlstore.New(e.db), books.Options{Visible: e.libs.VisibleIDs, CacheDir: e.cache,
		Private: func(ctx context.Context, p identity.Principal) (id.ID, bool) {
			l, _, ok, err := e.libs.PrivateOf(ctx, p.AccountID)
			return l.ID, err == nil && ok
		}})
	t.Cleanup(e.svc.Close)
	if e.ids, err = identity.NewService(idstore.New(e.db), identity.Options{Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2)}); err != nil {
		t.Fatal(err)
	}
	meta := identity.RequestMeta{ClientIP: netip.MustParseAddr("192.168.1.2"), Network: identity.NetworkLocal}
	dev := identity.DeviceInfo{Name: "t", Client: "t"}
	g, err := e.ids.Setup(e.ctx, identity.NewAccount{Email: "boss@example.test", Password: "correct horse battery", DisplayName: "Boss"}, dev, "", meta)
	if err != nil {
		t.Fatal(err)
	}
	e.boss, _ = e.ids.Authenticate(e.ctx, g.Token, meta)
	if e.shelf, err = e.libs.Create(e.ctx, e.boss, "Livres", library.Books, []string{e.dir}); err != nil {
		t.Fatal(err)
	}
	mk := func(email string, change func(*identity.Policy)) identity.Principal {
		pol := identity.DefaultPolicy(identity.RoleAdult)
		change(&pol)
		inv, err := e.ids.CreateInvitation(e.ctx, e.boss, identity.InvitationRequest{Role: identity.RoleAdult, Policy: &pol})
		if err != nil {
			t.Fatal(err)
		}
		a, err := e.ids.AcceptInvitation(e.ctx, inv.Code, identity.NewAccount{Email: email, Password: "another long password", DisplayName: email[:1]}, dev, "", meta)
		if err != nil {
			t.Fatal(err)
		}
		p, err := e.ids.Authenticate(e.ctx, a.Token, meta)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	e.alice = mk("alice@example.test", func(*identity.Policy) {})
	e.kid = mk("kid@example.test", func(p *identity.Policy) { p.AgeLimit = "10" })
	return e
}

func (e *env) write(name string, data []byte) {
	e.t.Helper()
	name = filepath.Join(e.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0o644); err != nil {
		e.t.Fatal(err)
	}
	// Past the settling window of the scanner, each one later than the last.
	e.written++
	at := time.Now().Add(-24*time.Hour + time.Duration(e.written)*time.Minute)
	if err := os.Chtimes(name, at, at); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) sync(l library.Library) books.Counters {
	e.t.Helper()
	src := l.Sources[0]
	// Forced: these tests empty the folder, which a scan takes for a share gone.
	if _, err := e.sc.Scan(e.ctx, scanner.SourceInfo{ID: src.ID, Root: src.Root, Keep: scanner.IndexableAny}, true, true, nil); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.svc.Claim(e.ctx, src.ID); err != nil {
		e.t.Fatal(err)
	}
	c, err := e.svc.Index(e.ctx, src.ID, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (e *env) list(p identity.Principal, q books.Query) []books.Record {
	e.t.Helper()
	l, total, err := e.svc.List(e.ctx, p, q)
	if err != nil {
		e.t.Fatal(err)
	}
	if total < len(l) {
		e.t.Fatalf("%d books of %d", len(l), total)
	}
	return l
}

func titles(l []books.Record) string {
	var out []string
	for _, r := range l {
		out = append(out, r.Title)
	}
	return strings.Join(out, ", ")
}

func str(s string) *string { return &s }

var verne = booktest.EPUB{Title: "Vingt mille lieues sous les mers", Authors: []string{"Jules Verne"}, Series: "Voyages extraordinaires", Index: "6"}

func TestBooksAreReadGroupedAndFound(t *testing.T) {
	e := newEnv(t)
	e.write("Verne/Vingt mille lieues.epub", verne.Build())
	e.write("Verne/Vingt mille lieues.pdf", booktest.PDF{Title: "x.indd", Pages: []string{"Texte", "Texte", "Texte"}}.Build())
	e.write("Verne/L'Île mystérieuse.epub", booktest.EPUB{Title: "L’Île mystérieuse", Authors: []string{"Verne, Jules"}, Series: "Voyages extraordinaires", Index: "12"}.Build())
	e.write("Divers/Œuvres.epub", booktest.EPUB{Title: "Les Fleurs du mal", Authors: []string{"Charles Baudelaire"}}.Build())
	e.write("Divers/notes_de_cours.pdf", booktest.PDF{Pages: []string{"Texte", "Texte"}}.Build())
	e.write("Divers/casse.epub", []byte("not a zip"))
	e.write("Divers/film.txt", []byte("nothing"))
	c := e.sync(e.shelf)
	if c.Read != 6 || c.Unreadable != 1 || c.Errors != 0 {
		t.Fatalf("read: %+v", c)
	}
	if got := titles(e.list(e.alice, books.Query{})); got != "casse, Les Fleurs du mal, L’Île mystérieuse, notes de cours, Vingt mille lieues sous les mers" {
		t.Fatal(got)
	}
	l := e.list(e.alice, books.Query{Text: "MYSTERIEUSE verne"})
	if len(l) != 1 || l[0].Authors[0].Name != "Jules Verne" || *l[0].SeriesIndex != 12 || l[0].CoverSource != "file" {
		t.Fatalf("%+v", l)
	}
	l = e.list(e.alice, books.Query{Text: "vingt"})
	if len(l) != 1 || len(l[0].Files) != 2 {
		t.Fatalf("an EPUB and its PDF are one book: %+v", l)
	}
	if got := titles(e.list(e.alice, books.Query{Text: "100% _"})); got != "" {
		t.Fatal(got)
	}
	g, n, err := e.svc.Authors(e.ctx, e.alice, books.Query{})
	if err != nil || n != 2 || g[0].Name != "Charles Baudelaire" || g[1].Name != "Jules Verne" || g[1].Books != 2 || len(g[1].Covers) != 2 {
		t.Fatalf("%+v %d %v", g, n, err)
	}
	g, n, err = e.svc.Series(e.ctx, e.alice, books.Query{})
	if err != nil || n != 1 || g[0].Author != "Jules Verne" || g[0].Books != 2 {
		t.Fatalf("%+v %d %v", g, n, err)
	}
	if got := titles(e.list(e.alice, books.Query{Series: g[0].Key, Sort: "series"})); got != "Vingt mille lieues sous les mers, L’Île mystérieuse" {
		t.Fatal(got)
	}
	// The video analysis and the identification see none of them.
	var waiting int
	if err := e.db.Reader().QueryRow(`SELECT count(*) FROM media_files WHERE analysis_version < 1000 OR identify_state <> 'linked'`).Scan(&waiting); err != nil || waiting != 0 {
		t.Fatalf("%d files left to the video, %v", waiting, err)
	}
	counts, err := e.libs.ItemCounts(e.ctx, 99)
	if err != nil || counts[e.shelf.ID].Items != 5 {
		t.Fatalf("%+v %v", counts, err)
	}
	// Nothing to do again, then a file touched is read again.
	if c := e.sync(e.shelf); c.Read != 0 {
		t.Fatalf("read again for nothing: %+v", c)
	}
}

// Two devices that each read on: the one behind is told, and moves nothing.
func TestAPlaceNeverGoesBackUnawares(t *testing.T) {
	e := newEnv(t)
	e.write("a/verne.epub", verne.Build())
	e.sync(e.shelf)
	b := e.list(e.alice, books.Query{})[0]
	f := b.Files[0].ID
	at := func(place, offset int, percent float64) books.Progress {
		return books.Progress{File: &f, Place: place, Offset: offset, Percent: percent}
	}
	move := func(p books.Progress, known time.Time) (books.Progress, *books.FurtherError) {
		t.Helper()
		got, err := e.svc.MoveProgress(e.ctx, e.alice, b.ID, p, known)
		further, ok := errors.AsType[*books.FurtherError](err)
		if err != nil && !ok {
			t.Fatal(err)
		}
		return got, further
	}
	first, no := move(at(0, 10, 0.1), time.Time{})
	if no != nil {
		t.Fatalf("a first place refused: %+v", no)
	}
	phone, no := move(at(1, 3, 0.6), first.UpdatedAt)
	if no != nil || !phone.UpdatedAt.After(first.UpdatedAt) {
		t.Fatalf("%+v %+v", phone, no)
	}
	// The television stayed on the first place, or knew of none.
	for _, known := range []time.Time{first.UpdatedAt, {}} {
		if _, no = move(at(0, 12, 0.15), known); no == nil || no.At.Place != 1 || no.At.Offset != 3 || !no.At.UpdatedAt.Equal(phone.UpdatedAt) {
			t.Fatalf("moved back: %+v", no)
		}
	}
	if got := e.list(e.alice, books.Query{})[0].Progress; got.Place != 1 || got.Offset != 3 {
		t.Fatalf("%+v", got)
	}
	// Further than the other one: kept. Knowing of it, going back is the reader's choice.
	tv, no := move(at(1, 5, 0.7), first.UpdatedAt)
	if no != nil {
		t.Fatalf("a place further on refused: %+v", no)
	}
	if _, no = move(at(0, 0, 0), tv.UpdatedAt); no != nil {
		t.Fatalf("a choice refused: %+v", no)
	}
	// A finished book is further than any page; another edition compares by its share.
	done, _ := e.svc.SetProgress(e.ctx, e.alice, b.ID, books.Progress{File: &f, Place: 0, Percent: 1, Finished: true})
	if _, no = move(at(1, 5, 0.7), tv.UpdatedAt); no == nil || !no.At.Finished {
		t.Fatalf("%+v after %+v", no, done)
	}
	if _, err := e.svc.SetProgress(e.ctx, e.alice, b.ID, books.Progress{Place: 40, Percent: 0.5}); err != nil {
		t.Fatal(err)
	}
	if _, no = move(at(1, 0, 0.4), tv.UpdatedAt); no == nil {
		t.Fatal("0.4 written over 0.5 of another edition")
	}
	if _, no = move(at(1, 0, 0.55), tv.UpdatedAt); no != nil {
		t.Fatalf("%+v", no)
	}
}

func TestAMovedOrReplacedFileKeepsThePlace(t *testing.T) {
	e := newEnv(t)
	e.write("a/verne.epub", verne.Build())
	e.sync(e.shelf)
	b := e.list(e.alice, books.Query{})[0]
	f := b.Files[0].ID
	if _, err := e.svc.SetProgress(e.ctx, e.alice, b.ID, books.Progress{File: &f, Place: 1, Offset: 3, Percent: 0.6}); err != nil {
		t.Fatal(err)
	}
	check := func(step string, files int) {
		t.Helper()
		l := e.list(e.alice, books.Query{})
		if len(l) != 1 || l[0].ID != b.ID || len(l[0].Files) != files || l[0].Progress == nil || l[0].Progress.Place != 1 || l[0].Progress.Offset != 3 {
			t.Fatalf("%s: %+v", step, l)
		}
		r, err := e.svc.Reading(e.ctx, e.alice, 0)
		if err != nil || len(r) != 1 {
			t.Fatalf("%s: reading %+v %v", step, r, err)
		}
	}
	// Moved, seen by a new file of the same book.
	if err := os.Rename(filepath.Join(e.dir, "a"), filepath.Join(e.dir, "b")); err != nil {
		t.Fatal(err)
	}
	e.sync(e.shelf)
	check("moved", 1)
	// Replaced by a better copy, its title corrected.
	v := verne
	v.Title = "Vingt Mille Lieues sous les mers"
	v.Chapters = []string{"<p>Un</p>", "<p>Deux mots</p>", "<p>Trois</p>"}
	e.write("b/verne.epub", v.Build())
	e.sync(e.shelf)
	check("replaced", 1)
	// Gone, then back.
	if err := os.Remove(filepath.Join(e.dir, "b", "verne.epub")); err != nil {
		t.Fatal(err)
	}
	e.sync(e.shelf)
	if l := e.list(e.alice, books.Query{}); len(l) != 0 {
		t.Fatalf("a book without files is listed: %s", titles(l))
	}
	e.write("c/verne.epub", v.Build())
	e.sync(e.shelf)
	check("back", 1)
}

func TestLockedBooksAreSaidSo(t *testing.T) {
	e := newEnv(t)
	v := verne
	v.Files = map[string]string{"META-INF/rights.xml": "<rights/>", "META-INF/encryption.xml": `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><EncryptedData xmlns="http://www.w3.org/2001/04/xmlenc#"><EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes128-cbc"/><CipherData><CipherReference URI="OEBPS/c1.xhtml"/></CipherData></EncryptedData></encryption>`}
	e.write("verne.epub", v.Build())
	if c := e.sync(e.shelf); c.Protected != 1 {
		t.Fatalf("%+v", c)
	}
	b := e.list(e.alice, books.Query{})[0]
	if b.Files[0].State != books.Protected || b.Files[0].Problem == "" || b.Title != verne.Title || len(b.Authors) != 1 {
		t.Fatalf("%+v", b.Files[0])
	}
	if _, err := e.svc.Chapter(e.ctx, e.alice, b.ID, b.Files[0].ID, 0); !errors.Is(err, books.ErrProtected) {
		t.Fatal(err)
	}
	if _, _, err := e.svc.OpenFile(e.ctx, e.alice, b.ID, b.Files[0].ID); !errors.Is(err, books.ErrProtected) {
		t.Fatal(err)
	}
}

func TestRightsOnBooks(t *testing.T) {
	e := newEnv(t)
	e.write("verne.epub", verne.Build())
	e.write("scan.pdf", booktest.PDF{Title: "Un document", Pages: []string{"Texte"}}.Build())
	e.sync(e.shelf)
	b := e.list(e.alice, books.Query{Text: "vingt"})[0]
	f := b.Files[0].ID
	closed := func(who string, p identity.Principal) {
		t.Helper()
		calls := map[string]func() error{
			"get":      func() error { _, err := e.svc.Get(e.ctx, p, b.ID); return err },
			"chapter":  func() error { _, err := e.svc.Chapter(e.ctx, p, b.ID, f, 0); return err },
			"resource": func() error { _, _, err := e.svc.Resource(e.ctx, p, b.ID, f, 0); return err },
			"search":   func() error { _, _, err := e.svc.Search(e.ctx, p, b.ID, f, "premier"); return err },
			"content":  func() error { _, err := e.svc.Content(e.ctx, p, b.ID, f); return err },
			"file":     func() error { _, _, err := e.svc.OpenFile(e.ctx, p, b.ID, f); return err },
			"cover":    func() error { _, err := e.svc.Cover(e.ctx, p, b.ID); return err },
			"progress": func() error { _, err := e.svc.SetProgress(e.ctx, p, b.ID, books.Progress{}); return err },
			"time": func() error {
				return e.svc.AddTime(e.ctx, p, b.ID, books.ReadDay{Day: time.Now().Format(time.DateOnly), Seconds: 9})
			},
			"times": func() error { _, err := e.svc.ReadingTime(e.ctx, p, &b.ID); return err },
			"clear": func() error { return e.svc.ClearProgress(e.ctx, p, b.ID) },
			"marks": func() error { _, err := e.svc.Bookmarks(e.ctx, p, b.ID); return err },
			"notes": func() error { _, err := e.svc.Notes(e.ctx, p, b.ID); return err },
			"note": func() error {
				_, err := e.svc.AddNote(e.ctx, p, b.ID, books.Note{Length: 1, Color: "blue", Quote: "x"})
				return err
			},
			"mark":   func() error { _, err := e.svc.AddBookmark(e.ctx, p, b.ID, books.Bookmark{}); return err },
			"edit":   func() error { _, err := e.svc.Edit(e.ctx, p, b.ID, books.Edit{Title: str("x")}); return err },
			"delete": func() error { return e.svc.Delete(e.ctx, p, b.ID, "item") },
		}
		for name, call := range calls {
			if err := call(); !errors.Is(err, books.ErrNotFound) {
				t.Errorf("%s, %s: %v", who, name, err)
			}
		}
		if l := e.list(p, books.Query{}); slices.ContainsFunc(l, func(r books.Record) bool { return r.ID == b.ID }) {
			t.Errorf("%s: listed", who)
		}
		if g, n, _ := e.svc.Authors(e.ctx, p, books.Query{}); n != 0 || len(g) != 0 {
			t.Errorf("%s: authors %+v", who, g)
		}
	}
	// A book of unknown age is not for a child; one marked for all is.
	closed("a child", e.kid)
	if _, err := e.svc.Edit(e.ctx, e.boss, b.ID, books.Edit{AgeRating: str("all")}); err != nil {
		t.Fatal(err)
	}
	if l := e.list(e.kid, books.Query{}); len(l) != 1 || l[0].ID != b.ID {
		t.Fatalf("%s", titles(l))
	}
	if n, _ := e.libs.ItemCounts(e.ctx, 10); n[e.shelf.ID].Items != 1 {
		t.Fatalf("the count tells the child of hidden books: %+v", n)
	}
	if _, err := e.svc.Edit(e.ctx, e.boss, b.ID, books.Edit{AgeRating: str("16")}); err != nil {
		t.Fatal(err)
	}
	closed("a child, 16", e.kid)
	// Reading gives no right to correct, nor to delete.
	if _, err := e.svc.Edit(e.ctx, e.alice, b.ID, books.Edit{Title: str("x")}); !errors.Is(err, books.ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := e.svc.SetCover(e.ctx, e.alice, b.ID, "manual", booktest.PNG(40, 60)); !errors.Is(err, books.ErrForbidden) {
		t.Fatal(err)
	}
	if err := e.svc.Delete(e.ctx, e.boss, b.ID, "item"); !errors.Is(err, books.ErrForbidden) {
		t.Fatalf("an administrator deletes a shared book: %v", err)
	}
	// A library closed to an account.
	pol := identity.DefaultPolicy(identity.RoleAdult)
	pol.AllLibraries, pol.LibraryIDs = false, nil
	if _, err := e.ids.PutAccountPolicy(e.ctx, e.boss, e.alice.AccountID, pol); err != nil {
		t.Fatal(err)
	}
	e.alice.Policy = pol
	closed("a closed library", e.alice)
}

func TestThePrivateSpaceIsItsOwnersAlone(t *testing.T) {
	e := newEnv(t)
	root := filepath.Join(t.TempDir(), "alice")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	l, src, err := e.libs.EnsurePrivate(e.ctx, e.alice.AccountID, root)
	if err != nil {
		t.Fatal(err)
	}
	l.Sources = []library.Source{src}
	name := filepath.Join(root, "Journal.epub")
	if err := os.WriteFile(name, booktest.EPUB{Title: "Journal", Authors: []string{"Alice"}}.Build(), 0o600); err != nil {
		t.Fatal(err)
	}
	if old := time.Now().Add(-time.Hour); os.Chtimes(name, old, old) != nil {
		t.Fatal("the file keeps its date")
	}
	e.sync(l)
	if got := e.list(e.alice, books.Query{}); len(got) != 0 {
		t.Fatal("her own book is among the shared ones")
	}
	own := e.list(e.alice, books.Query{Library: &l.ID})
	if len(own) != 1 {
		t.Fatalf("%s", titles(own))
	}
	b := own[0]
	for _, p := range []identity.Principal{e.boss, e.kid} {
		if _, err := e.svc.Get(e.ctx, p, b.ID); !errors.Is(err, books.ErrNotFound) {
			t.Fatal(err)
		}
		if _, _, err := e.svc.List(e.ctx, p, books.Query{Library: &l.ID}); !errors.Is(err, books.ErrNotFound) {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.Edit(e.ctx, e.alice, b.ID, books.Edit{Title: str("Mon journal")}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SetProgress(e.ctx, e.alice, b.ID, books.Progress{Percent: 0.5}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Delete(e.ctx, e.alice, b.ID, ""); !errors.Is(err, books.ErrNeedConfirm) {
		t.Fatal(err)
	}
	if err := e.svc.Delete(e.ctx, e.alice, b.ID, "item"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the file is still there")
	}
	if left, _ := filepath.Glob(filepath.Join(e.cache, "books", "*")); len(left) != 0 {
		t.Fatalf("its cover is still in the cache: %v", left)
	}
	if l := e.list(e.alice, books.Query{Library: &l.ID}); len(l) != 0 {
		t.Fatal(titles(l))
	}
}

func TestCorrectionsStay(t *testing.T) {
	e := newEnv(t)
	e.write("verne.epub", verne.Build())
	e.sync(e.shelf)
	b := e.list(e.boss, books.Query{})[0]
	n := 7.5
	r, err := e.svc.Edit(e.ctx, e.boss, b.ID, books.Edit{Title: str(" Vingt\nmille "), Authors: &[]string{"J. Verne", ""}, SeriesIndex: &n, Published: str("1870")})
	if err != nil || r.Title != "Vingt mille" || r.Authors[0].Name != "J. Verne" || *r.SeriesIndex != 7.5 || r.Series != verne.Series {
		t.Fatalf("%+v %v", r, err)
	}
	for _, bad := range []books.Edit{{Title: str("  ")}, {Published: str("hier")}, {AgeRating: str("13")}, {Reset: []string{"files"}}, {Title: str(strings.Repeat("a", 400))}} {
		if _, err := e.svc.Edit(e.ctx, e.boss, b.ID, bad); err == nil {
			t.Errorf("accepted: %+v", bad)
		}
	}
	v := verne
	v.Chapters = []string{"<p>Autre</p>"}
	e.write("verne.epub", v.Build())
	e.sync(e.shelf)
	if r, _ = e.svc.Get(e.ctx, e.boss, b.ID); r.Title != "Vingt mille" || r.Authors[0].Name != "J. Verne" {
		t.Fatalf("a scan undid a correction: %+v", r)
	}
	if r, err = e.svc.Edit(e.ctx, e.boss, b.ID, books.Edit{Reset: []string{"title", "authors", "series"}}); err != nil || r.Title != verne.Title || r.Authors[0].Name != "Jules Verne" || *r.SeriesIndex != 6 || r.Published != "1870" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestCovers(t *testing.T) {
	e := newEnv(t)
	e.write("verne.epub", verne.Build())
	e.write("sans.pdf", booktest.PDF{Title: "Sans couverture", Pages: []string{"Texte"}}.Build())
	e.sync(e.shelf)
	b := e.list(e.boss, books.Query{Text: "vingt"})[0]
	first, err := e.svc.Cover(e.ctx, e.alice, b.ID)
	if err != nil || first[0] != 0xFF {
		t.Fatal(err)
	}
	// The cache is only one.
	if err := os.RemoveAll(filepath.Join(e.cache, "books")); err != nil {
		t.Fatal(err)
	}
	if again, err := e.svc.Cover(e.ctx, e.alice, b.ID); err != nil || len(again) != len(first) {
		t.Fatalf("not made again: %v", err)
	}
	for _, bad := range [][]byte{nil, []byte("<svg xmlns='http://www.w3.org/2000/svg'><script>1</script></svg>"), []byte("\x89PNG\r\n\x1a\nno")} {
		if _, err := e.svc.SetCover(e.ctx, e.boss, b.ID, "manual", bad); !errors.Is(err, books.ErrBadPicture) {
			t.Fatal(err)
		}
	}
	r, err := e.svc.SetCover(e.ctx, e.boss, b.ID, "page", booktest.PNG(100, 200))
	if err != nil || r.CoverSource != "file" {
		t.Fatalf("a page replaced a cover: %v %v", r.CoverSource, err)
	}
	if r, err = e.svc.SetCover(e.ctx, e.boss, b.ID, "manual", booktest.PNG(1000, 2000)); err != nil || r.CoverSource != "manual" {
		t.Fatalf("%v %v", r.CoverSource, err)
	}
	if r, err = e.svc.ResetCover(e.ctx, e.boss, b.ID); err != nil || r.CoverSource != "file" {
		t.Fatalf("%v %v", r.CoverSource, err)
	}
	p := e.list(e.boss, books.Query{Text: "sans couverture"})[0]
	if p.CoverSource != "" {
		t.Fatal(p.CoverSource)
	}
	if r, err = e.svc.SetCover(e.ctx, e.boss, p.ID, "page", booktest.PNG(100, 200)); err != nil || r.CoverSource != "page" {
		t.Fatalf("%v %v", r.CoverSource, err)
	}
}

func TestPlacesAreEachOnesOwn(t *testing.T) {
	e := newEnv(t)
	e.write("verne.epub", verne.Build())
	e.sync(e.shelf)
	b := e.list(e.boss, books.Query{})[0]
	mark, err := e.svc.AddBookmark(e.ctx, e.alice, b.ID, books.Bookmark{Place: 1, Percent: 0.5, Label: "Ici"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AddBookmark(e.ctx, e.alice, b.ID, books.Bookmark{Place: 0, Offset: 2}); err != nil {
		t.Fatal(err)
	}
	l, err := e.svc.Bookmarks(e.ctx, e.alice, b.ID)
	if err != nil || len(l) != 2 || l[1].Label != "Ici" {
		t.Fatalf("%+v %v", l, err)
	}
	if l, _ := e.svc.Bookmarks(e.ctx, e.boss, b.ID); len(l) != 0 {
		t.Fatal("someone else's bookmarks")
	}
	if err := e.svc.DeleteBookmark(e.ctx, e.boss, b.ID, mark.ID); !errors.Is(err, books.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := e.svc.SetProgress(e.ctx, e.alice, b.ID, books.Progress{Place: 1, Percent: 1, Finished: true}); err != nil {
		t.Fatal(err)
	}
	if got := e.list(e.alice, books.Query{State: "finished"}); len(got) != 1 {
		t.Fatal(titles(got))
	}
	if got := e.list(e.boss, books.Query{State: "unread"}); len(got) != 1 || got[0].Progress != nil {
		t.Fatal("the place of someone else")
	}
	for _, bad := range []books.Progress{{Place: -1}, {Percent: 1.2}, {Offset: -4}} {
		if _, err := e.svc.SetProgress(e.ctx, e.alice, b.ID, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	other := id.New()
	if _, err := e.svc.SetProgress(e.ctx, e.alice, b.ID, books.Progress{File: &other}); !errors.Is(err, books.ErrNotFound) {
		t.Fatal(err)
	}

	// The time read adds up by day and by book; a goal is kept, then forgotten.
	today := time.Now().Format(time.DateOnly)
	for _, secs := range []int{40, 60} {
		if err := e.svc.AddTime(e.ctx, e.alice, b.ID, books.ReadDay{Day: today, Seconds: secs}); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []books.ReadDay{{Seconds: 5}, {Seconds: 5, Day: "hier"}, {Seconds: 5, Day: "2020-01-01"}, {Seconds: -1, Day: today}, {Seconds: 90_000, Day: today}} {
		if err := e.svc.AddTime(e.ctx, e.alice, b.ID, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if err := e.svc.SetGoal(e.ctx, e.alice, 20); err != nil {
		t.Fatal(err)
	}
	for _, of := range []*id.ID{nil, &b.ID} {
		if got, err := e.svc.ReadingTime(e.ctx, e.alice, of); err != nil || len(got.Days) != 1 || got.Days[0] != (books.ReadDay{Day: today, Seconds: 100}) || got.Finished != 1 || got.Goal != 20 {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if got, err := e.svc.ReadingTime(e.ctx, e.boss, nil); err != nil || len(got.Days)+got.Finished+got.Goal != 0 {
		t.Fatalf("someone else's time: %+v %v", got, err)
	}
	if e.svc.SetGoal(e.ctx, e.alice, 601) == nil || e.svc.SetGoal(e.ctx, e.alice, 0) != nil {
		t.Fatal("goal")
	}

	// A passage highlighted, then written about: hers alone too.
	good := books.Note{Place: 1, Offset: 4, Length: 12, Percent: 0.5, Color: "yellow", Quote: "la mer  montait"}
	note, err := e.svc.AddNote(e.ctx, e.alice, b.ID, good)
	if err != nil || note.Quote != "la mer montait" {
		t.Fatalf("%+v %v", note, err)
	}
	green, says := "green", " Deux\r\nlignes\x00 "
	if n, err := e.svc.EditNote(e.ctx, e.alice, b.ID, note.ID, nil, &says); err != nil || n.Text != "Deux\nlignes" || n.Color != "yellow" {
		t.Fatalf("%+v %v", n, err)
	}
	if n, err := e.svc.EditNote(e.ctx, e.alice, b.ID, note.ID, &green, nil); err != nil || n.Text != "Deux\nlignes" || n.Color != "green" {
		t.Fatalf("%+v %v", n, err)
	}
	if _, err := e.svc.EditNote(e.ctx, e.boss, b.ID, note.ID, &green, nil); !errors.Is(err, books.ErrNotFound) {
		t.Fatal(err)
	}
	if err := e.svc.DeleteNote(e.ctx, e.boss, b.ID, note.ID); !errors.Is(err, books.ErrNotFound) {
		t.Fatal(err)
	}
	if l, err := e.svc.Notes(e.ctx, e.boss, b.ID); err != nil || len(l) != 0 {
		t.Fatalf("someone else's notes: %v %v", l, err)
	}
	for _, spoil := range []func(*books.Note){
		func(n *books.Note) { n.Length = 0 }, func(n *books.Note) { n.Color = "red" }, func(n *books.Note) { n.Quote = " " },
		func(n *books.Note) { n.Offset = -1 }, func(n *books.Note) { n.Text = strings.Repeat("a", 10_001) }, func(n *books.Note) { n.File = &other },
	} {
		bad := good
		spoil(&bad)
		if _, err := e.svc.AddNote(e.ctx, e.alice, b.ID, bad); err == nil {
			t.Errorf("accepted %.80v", bad)
		}
	}
	if spare, err := e.svc.AddNote(e.ctx, e.alice, b.ID, good); err != nil || e.svc.DeleteNote(e.ctx, e.alice, b.ID, spare.ID) != nil {
		t.Fatal("a note that cannot be removed", err)
	}

	// The export of the account's data holds them, and only hers.
	rows, err := sqlitedb.AccountRows(e.ctx, e.db.Reader(), e.alice.AccountID.Bytes())
	if err != nil || len(rows["book_progress"]) != 1 || len(rows["book_bookmarks"]) != 2 || len(rows["book_notes"]) != 1 {
		t.Fatalf("export: %d, %d, %v", len(rows["book_progress"]), len(rows["book_bookmarks"]), err)
	}
	if rows, _ = sqlitedb.AccountRows(e.ctx, e.db.Reader(), e.boss.AccountID.Bytes()); len(rows["book_progress"])+len(rows["book_bookmarks"])+len(rows["book_notes"]) != 0 {
		t.Fatal("the export of someone else holds them")
	}
	// Deleting the account deletes them, and leaves the book.
	if _, err := e.db.Writer().Exec(`DELETE FROM accounts WHERE id = ?`, e.alice.AccountID.Bytes()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.db.Reader().QueryRow(`SELECT (SELECT count(*) FROM book_progress) + (SELECT count(*) FROM book_bookmarks) + (SELECT count(*) FROM book_notes) + 10 * (SELECT count(*) FROM books)`).Scan(&n); err != nil || n != 10 {
		t.Fatalf("%d left, %v", n, err)
	}
}

// Links between servers share films and series only: nothing of a book may be offered.
func TestLinksNeverOfferBooks(t *testing.T) {
	e := newEnv(t)
	e.write("verne.epub", verne.Build())
	e.sync(e.shelf)
	var n int
	if err := e.db.Reader().QueryRow(`SELECT (SELECT count(*) FROM media_items) + (SELECT count(*) FROM media_versions)`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d media items made of books, %v", n, err)
	}
	if _, err := e.libs.SetAcceptsDownloads(e.ctx, e.boss, e.shelf.ID, true); err == nil {
		t.Fatal("a library of books accepts downloads")
	}
}

func TestTheMigrationLosesNothing(t *testing.T) {
	e := newEnv(t)
	films := filepath.Join(filepath.Dir(e.dir), "films")
	if err := os.MkdirAll(films, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(films, "Alien (1979).mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := e.libs.Create(e.ctx, e.boss, "Films", library.Movies, []string{films})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.sc.Scan(e.ctx, scanner.SourceInfo{ID: l.Sources[0].ID, Root: films}, true, false, nil); err != nil {
		t.Fatal(err)
	}
	e.write("verne.epub", verne.Build())
	e.sync(e.shelf)
	count := func(q string) (n int) {
		t.Helper()
		if err := e.db.Reader().QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	files := `SELECT count(*) FROM media_files f JOIN library_sources s ON s.id = f.source_id JOIN libraries l ON l.id = s.library_id WHERE l.kind = 'movies'`
	if count(files) != 1 || count(`SELECT count(*) FROM books`) != 1 {
		t.Fatal("nothing to protect")
	}
	m, err := sqlitedb.NewMigrator(e.path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.DownTo(e.ctx, 82); err != nil {
		t.Fatal("down:", err)
	}
	if count(files) != 1 || count(`SELECT count(*) FROM libraries`) != 1 || count(`SELECT count(*) FROM pragma_foreign_key_check`) != 0 {
		t.Fatal("down lost something")
	}
	if _, err := m.Up(e.ctx); err != nil {
		t.Fatal("up:", err)
	}
	if count(files) != 1 || count(`SELECT count(*) FROM pragma_foreign_key_check`) != 0 {
		t.Fatal("up lost something")
	}
}
