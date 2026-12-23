package translate_test

import (
	"context"
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/books"
	"protoflix/server/internal/books/booktest"
	bookstore "protoflix/server/internal/books/sqlstore"
	"protoflix/server/internal/books/translate"
	"protoflix/server/internal/books/translate/sqlstore"
	"protoflix/server/internal/identity"
	idstore "protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/library"
	libstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/llm"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/scanner"
	scanstore "protoflix/server/internal/scanner/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// line runs nothing by itself: a test does.
type line struct {
	works []translate.Work
	dead  bool
}

func (l *line) Enqueue(_ context.Context, w translate.Work) (string, error) {
	l.works = append(l.works, w)
	return "job", nil
}
func (l *line) Live(context.Context, string) bool { return !l.dead }

type env struct {
	*testing.T
	ctx       context.Context
	dir, out  string
	libs      *library.Service
	ids       *identity.Service
	sc        *scanner.Scanner
	shelf     *books.Service
	tr        *translate.Service
	q         *line
	m         *loud
	conf      llm.Config
	lib       library.Library
	boss, kid identity.Principal
	pictures  bool
	restart   func()
}

func newEnv(t *testing.T) *env {
	t.Helper()
	data := t.TempDir()
	e := &env{T: t, ctx: t.Context(), dir: filepath.Join(data, "livres"), out: filepath.Join(data, "tr"), q: &line{}, m: &loud{},
		conf: llm.Config{Provider: llm.ProviderClaude, Model: "claude-opus-5-6", Keyed: true}}
	if err := os.MkdirAll(e.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mig, err := sqlitedb.NewMigrator(filepath.Join(data, "p.db"), migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mig.Up(e.ctx); err != nil {
		t.Fatal(err)
	}
	mig.Close()
	db, err := sqlitedb.Open(e.ctx, filepath.Join(data, "p.db"), sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	e.libs = library.NewService(libstore.New(db), library.Options{DataDir: filepath.Join(data, "data")})
	e.sc = scanner.New(scanstore.New(db), scanner.Options{})
	e.restart = func() {
		st, base := sqlstore.New(db), bookstore.New(db)
		e.shelf = books.New(translate.Shelve(base, st, e.out), books.Options{Visible: e.libs.VisibleIDs, CacheDir: filepath.Join(data, "cache"),
			Private: func(ctx context.Context, p identity.Principal) (id.ID, bool) {
				l, _, ok, err := e.libs.PrivateOf(ctx, p.AccountID)
				return l.ID, err == nil && ok
			}})
		t.Cleanup(e.shelf.Close)
		e.tr = translate.New(translate.Options{Dir: e.out, Store: st, Books: base, Queue: e.q})
		e.tr.SetShelf(e.shelf)
		e.tr.Use(e.conf, e.m)
	}
	e.restart()
	if e.ids, err = identity.NewService(idstore.New(db), identity.Options{Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2)}); err != nil {
		t.Fatal(err)
	}
	meta := identity.RequestMeta{ClientIP: netip.MustParseAddr("192.168.1.2"), Network: identity.NetworkLocal}
	dev := identity.DeviceInfo{Name: "t", Client: "t"}
	g, err := e.ids.Setup(e.ctx, identity.NewAccount{Email: "boss@example.test", Password: "correct horse battery", DisplayName: "Boss"}, dev, "", meta)
	if err != nil {
		t.Fatal(err)
	}
	e.boss, _ = e.ids.Authenticate(e.ctx, g.Token, meta)
	if e.lib, err = e.libs.Create(e.ctx, e.boss, "Livres", library.Books, []string{e.dir}); err != nil {
		t.Fatal(err)
	}
	pol := identity.DefaultPolicy(identity.RoleAdult)
	pol.AgeLimit = "12"
	inv, err := e.ids.CreateInvitation(e.ctx, e.boss, identity.InvitationRequest{Role: identity.RoleAdult, Policy: &pol})
	if err != nil {
		t.Fatal(err)
	}
	a, err := e.ids.AcceptInvitation(e.ctx, inv.Code, identity.NewAccount{Email: "kid@example.test", Password: "another long password", DisplayName: "Kid"}, dev, "", meta)
	if err != nil {
		t.Fatal(err)
	}
	e.kid, _ = e.ids.Authenticate(e.ctx, a.Token, meta)
	return e
}

// age makes a file old enough for a scan to trust it.
func (e *env) age(name string, by time.Duration) {
	at := time.Now().Add(-by)
	if err := os.Chtimes(name, at, at); err != nil {
		e.Fatal(err)
	}
}

// add puts a file in a library and has it read.
func (e *env) add(lib library.Library, name string, data []byte) books.Record {
	e.Helper()
	src := lib.Sources[0]
	if err := os.WriteFile(filepath.Join(src.Root, name), data, 0o644); err != nil {
		e.Fatal(err)
	}
	e.age(filepath.Join(src.Root, name), time.Hour)
	if _, err := e.sc.Scan(e.ctx, scanner.SourceInfo{ID: src.ID, Root: src.Root, Keep: scanner.IndexableAny}, true, true, nil); err != nil {
		e.Fatal(err)
	}
	if _, err := e.shelf.Claim(e.ctx, src.ID); err != nil {
		e.Fatal(err)
	}
	if _, err := e.shelf.Index(e.ctx, src.ID, nil); err != nil {
		e.Fatal(err)
	}
	l, _, err := e.shelf.List(e.ctx, e.boss, books.Query{Library: &lib.ID})
	if err != nil {
		e.Fatal(err)
	}
	for _, b := range l {
		r, err := e.shelf.Get(e.ctx, e.boss, b.ID)
		if err != nil {
			e.Fatal(err)
		}
		if slices.ContainsFunc(r.Files, func(f books.File) bool { return f.RelPath == name }) {
			return r
		}
	}
	e.Fatalf("%s is no book", name)
	return books.Record{}
}

// ready prepares and agrees; it gives the translation's id.
func (e *env) start(r books.Record, to string) id.ID {
	e.Helper()
	v, err := e.tr.Prepare(e.ctx, e.boss, r.ID, r.Files[0].ID, to, e.pictures)
	if err != nil {
		e.Fatal(err)
	}
	tr, _ := id.Decode(id.File, v.Items[len(v.Items)-1].ID)
	if _, err := e.tr.Start(e.ctx, e.boss, r.ID, tr, v.Setup.Destination); err != nil {
		e.Fatal(err)
	}
	return tr
}

func (e *env) run(last bool) error {
	_, err := e.tr.Run(e.ctx, e.q.works[len(e.q.works)-1], last, nil)
	return err
}

func (e *env) row(r books.Record) translate.Row {
	e.Helper()
	v, err := e.tr.View(e.ctx, e.boss, r.ID)
	if err != nil || len(v.Items) != 1 {
		e.Fatalf("%v %+v", err, v)
	}
	return v.Items[0]
}

func long(n int, word string) string {
	return "<p>" + strings.Repeat(word+" speaks to the others here. ", n) + "</p>"
}

func code(err error) string {
	var c interface{ ErrorCode() string }
	if errors.As(err, &c) {
		return c.ErrorCode()
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// A book from the estimate to the page read, its original untouched.
func TestTranslateEPUB(t *testing.T) {
	e := newEnv(t)
	src := booktest.EPUB{Title: "The Sea", Language: "en", Authors: []string{"A. Writer"},
		Chapters: []string{`<h1>One</h1><p>Hello <i>dear</i> reader<a href="c2.xhtml#n1">1</a>.</p>`, `<h1>Two</h1><p id="n1">A note.</p>`}}.Build()
	r := e.add(e.lib, "sea.epub", src)

	v, err := e.tr.Prepare(e.ctx, e.boss, r.ID, r.Files[0].ID, "fre", false)
	if err != nil {
		t.Fatal(err)
	}
	d := v.Items[0].Admin
	if v.Items[0].Status != translate.Ready || d.Passages < 5 || d.Estimate.Output == 0 || d.EstimateUSD == nil || *d.EstimateUSD <= 0 || v.Setup.Home || v.Setup.Host != "api.anthropic.com" {
		t.Fatalf("%+v %+v", v.Setup, d)
	}
	if len(e.m.calls) != 0 || len(e.q.works) != 0 {
		t.Fatal("something was sent before the agreement")
	}
	tr, _ := id.Decode(id.File, v.Items[0].ID)
	if _, err := e.tr.Start(e.ctx, e.boss, r.ID, tr, "elsewhere"); code(err) != "ai_changed" {
		t.Fatal(err)
	}
	if _, err := e.tr.Start(e.ctx, e.boss, r.ID, tr, v.Setup.Destination); err != nil {
		t.Fatal(err)
	}
	if r2, _ := e.shelf.Get(e.ctx, e.boss, r.ID); len(r2.Files) != 1 {
		t.Fatal("shown before it is done")
	}
	if err := e.run(true); err != nil {
		t.Fatal(err)
	}
	got, err := e.shelf.Get(e.ctx, e.boss, r.ID)
	if err != nil || len(got.Files) != 2 || got.Files[1].ID != tr || got.Files[1].Problem != translate.Problem || len(got.Files[1].Outline.TOC) != 2 {
		t.Fatalf("%v %+v", err, got.Files)
	}
	c, err := e.shelf.Chapter(e.ctx, e.boss, r.ID, tr, 0)
	if err != nil || !strings.Contains(c.HTML, "HELLO <i>DEAR</i> READER") || !strings.Contains(c.HTML, "data-chapter") || c.Language != "fr" {
		t.Fatalf("%v %s", err, c.HTML)
	}
	if hits, _, err := e.shelf.Search(e.ctx, e.boss, r.ID, tr, "a note"); err != nil || len(hits) != 1 {
		t.Fatal(err, hits)
	}
	if now, _ := os.ReadFile(filepath.Join(e.dir, "sea.epub")); string(now) != string(src) {
		t.Fatal("the original changed")
	}
	row := e.row(r)
	if row.Status != translate.Done || row.Admin.Used.Input == 0 || row.Admin.UsedUSD == nil || row.Admin.Kept != 0 {
		t.Fatalf("%+v", row.Admin)
	}
	if _, err := e.tr.Prepare(e.ctx, e.boss, r.ID, r.Files[0].ID, "fre", false); code(err) != "ai_done" {
		t.Fatal(err)
	}
	if _, err := e.tr.Prepare(e.ctx, e.boss, r.ID, tr, "eng", false); code(err) != "not_found" {
		t.Fatal(err)
	}

	// Where one stands, and marks: in the translation as in any file.
	if _, err := e.shelf.SetProgress(e.ctx, e.boss, r.ID, books.Progress{File: &tr, Place: 1, Percent: 0.5}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.shelf.AddBookmark(e.ctx, e.boss, r.ID, books.Bookmark{File: &tr, Place: 1}); err != nil {
		t.Fatal(err)
	}
	got, _ = e.shelf.Get(e.ctx, e.boss, r.ID)
	marks, _ := e.shelf.Bookmarks(e.ctx, e.boss, r.ID)
	if got.Progress == nil || got.Progress.File == nil || *got.Progress.File != tr || len(marks) != 1 || marks[0].File == nil || *marks[0].File != tr {
		t.Fatalf("%+v %+v", got.Progress, marks)
	}
	note, err := e.shelf.AddNote(e.ctx, e.boss, r.ID, books.Note{File: &tr, Place: 1, Length: 4, Color: "yellow", Quote: "DEAR"})
	if err != nil {
		t.Fatal(err)
	}
	said := "kept"
	edited, err := e.shelf.EditNote(e.ctx, e.boss, r.ID, note.ID, nil, &said)
	notes, _ := e.shelf.Notes(e.ctx, e.boss, r.ID)
	if err != nil || edited.File == nil || *edited.File != tr || len(notes) != 1 || notes[0].File == nil || *notes[0].File != tr {
		t.Fatalf("%v %+v %+v", err, edited, notes)
	}
	if _, err := e.shelf.SetProgress(e.ctx, e.boss, r.ID, books.Progress{File: &r.Files[0].ID}); err != nil {
		t.Fatal(err)
	}
	if got, _ = e.shelf.Get(e.ctx, e.boss, r.ID); *got.Progress.File != r.Files[0].ID {
		t.Fatal("back in the original")
	}

	e.shelf.Close()
	if err := e.tr.Delete(e.ctx, e.boss, r.ID, tr); err != nil {
		t.Fatal(err)
	}
	got, _ = e.shelf.Get(e.ctx, e.boss, r.ID)
	marks, _ = e.shelf.Bookmarks(e.ctx, e.boss, r.ID)
	// What someone wrote stays, without its place.
	if notes, _ = e.shelf.Notes(e.ctx, e.boss, r.ID); len(notes) != 1 || notes[0].Text != said || notes[0].File != nil {
		t.Fatalf("%+v", notes)
	}
	left, _ := os.ReadDir(e.out)
	if len(got.Files) != 1 || len(marks) != 0 || len(left) != 0 {
		t.Fatalf("%+v %+v %v", got.Files, marks, left)
	}
}

func TestTranslatePDF(t *testing.T) {
	e := newEnv(t)
	r := e.add(e.lib, "doc.pdf", booktest.PDF{Title: "A Report", Pages: []string{"The words of the first page.", "The words of the second page."}}.Build())
	tr := e.start(r, "fre")
	if err := e.run(true); err != nil {
		t.Fatal(err)
	}
	c, err := e.shelf.Chapter(e.ctx, e.boss, r.ID, tr, 0)
	if err != nil || !strings.Contains(c.HTML, "THE WORDS OF THE SECOND PAGE.") {
		t.Fatal(err, c.HTML)
	}
	if l, _ := os.ReadDir(e.out); len(l) != 1 {
		t.Fatal("the draft stayed")
	}
	scan := e.add(e.lib, "scan.pdf", booktest.PDF{Title: "A Scan", Scan: booktest.JPEG(612, 792), Pages: []string{""}}.Build())
	if _, err := e.tr.Prepare(e.ctx, e.boss, scan.ID, scan.Files[0].ID, "fre", false); code(err) != "pdf_scanned" {
		t.Fatal(err)
	}
}

// Whatever stops a run, what was paid for is not asked again.
func TestResume(t *testing.T) {
	e := newEnv(t)
	var chapters []string
	for i := range 12 {
		chapters = append(chapters, long(60, "Person"+string(rune('A'+i))))
	}
	r := e.add(e.lib, "long.epub", booktest.EPUB{Title: "Long", Chapters: chapters}.Build())

	// The provider fails for good in the middle.
	e.m.answer = func(call int, _ []string) ([]string, error) {
		if call == 3 {
			return nil, &llm.Fault{Code: llm.FaultCredit}
		}
		return nil, nil
	}
	tr := e.start(r, "fre")
	if err := e.run(false); err == nil || err.Error() != llm.FaultCredit {
		t.Fatal(err)
	}
	row := e.row(r)
	if row.Status != translate.Failed || row.Admin.Code != llm.FaultCredit || row.Admin.Translated == 0 {
		t.Fatalf("%+v", row.Admin)
	}
	before := row.Admin.Estimate

	// The server starts again, and an administrator goes on.
	e.restart()
	v, err := e.tr.Prepare(e.ctx, e.boss, r.ID, r.Files[0].ID, "fre", false)
	if err != nil || v.Items[0].ID != id.Encode(id.File, tr) || v.Items[0].Admin.Estimate.Output >= before.Output {
		t.Fatalf("%v %+v", err, v.Items)
	}
	// Someone stops it during a call: that call is kept.
	e.m.answer = func(call int, _ []string) ([]string, error) {
		if call == 5 {
			if _, err := e.tr.Stop(e.ctx, e.boss, r.ID, tr); err != nil {
				t.Error(err)
			}
		}
		return nil, nil
	}
	if _, err := e.tr.Start(e.ctx, e.boss, r.ID, tr, v.Setup.Destination); err != nil {
		t.Fatal(err)
	}
	stopped := e.q.works[len(e.q.works)-1]
	if err := e.run(true); err != nil || e.row(r).Status != translate.Stopped || len(e.m.calls) != 5 {
		t.Fatal(err, e.row(r).Status, len(e.m.calls))
	}
	e.m.answer = nil

	// The server dies in a call: its context ends.
	ctx, kill := context.WithCancel(e.ctx)
	e.m.answer = func(call int, _ []string) ([]string, error) {
		if call == 7 {
			kill()
			return nil, ctx.Err()
		}
		return nil, nil
	}
	if _, err := e.tr.Start(e.ctx, e.boss, r.ID, tr, v.Setup.Destination); err != nil {
		t.Fatal(err)
	}
	if _, err := e.tr.Run(ctx, e.q.works[len(e.q.works)-1], false, nil); !errors.Is(err, context.Canceled) || e.row(r).Status != translate.Translating {
		t.Fatal(err)
	}
	if _, err := e.tr.Run(e.ctx, stopped, true, nil); err != nil || e.row(r).Status != translate.Translating {
		t.Fatal("an older run did something", err)
	}
	if err := e.run(true); err != nil || e.row(r).Status != translate.Done {
		t.Fatal(err)
	}
	// Two calls failed with their passages; every other passage was sent once.
	seen := map[string]int{}
	for _, a := range e.m.asked {
		seen[a]++
	}
	twice := 0
	for _, n := range seen {
		if n > 2 {
			t.Fatal("asked", n, "times")
		}
		if n == 2 {
			twice++
		}
	}
	if lost := len(passagesIn(e.m.calls[2])) + len(passagesIn(e.m.calls[6])); twice != lost {
		t.Fatalf("%d asked twice, %d lost", twice, lost)
	}
}

// Names are carried from a passage to the next ones, the first choice staying.
func TestGlossary(t *testing.T) {
	e := newEnv(t)
	r := e.add(e.lib, "names.epub", booktest.EPUB{Title: "Names", Chapters: []string{long(110, "Rabbit"), long(110, "Duchess"), long(90, "Rabbit and Duchess")}}.Build())
	e.m.terms = func(call int) []map[string]string {
		if call == 1 {
			return []map[string]string{{"source": "Rabbit", "target": "Lapin", "note": "a man"}}
		}
		return []map[string]string{{"source": "rabbit", "target": "Lièvre", "note": ""}, {"source": "Duchess", "target": "Duchesse", "note": ""}}
	}
	e.start(r, "fre")
	if err := e.run(true); err != nil {
		t.Fatal(err)
	}
	last := ""
	for _, c := range e.m.calls {
		if strings.Contains(c, "Rabbit and Duchess speaks") {
			last = c
		}
	}
	if len(e.m.calls) < 3 || !strings.Contains(last, "- Rabbit = Lapin (a man)") || !strings.Contains(last, "- Duchess = Duchesse") || strings.Contains(last, "Lièvre") || !strings.Contains(last, "Just before") {
		t.Fatalf("%d calls, %.600s", len(e.m.calls), last)
	}
}

// What a model refuses, cuts or spoils costs a passage at most, never the book.
func TestBadAnswers(t *testing.T) {
	e := newEnv(t)
	body := ""
	for _, w := range []string{"one", "two", "three", "four", "five", "six"} {
		body += "<p>Paragraph <b>" + w + "</b> of it<img src=\"cover.png\"/> here.</p>"
	}
	r := e.add(e.lib, "bad.epub", booktest.EPUB{Title: "Bad", Chapters: []string{body}}.Build())
	e.m.answer = func(_ int, texts []string) ([]string, error) {
		out := make([]string, len(texts))
		for i, x := range texts {
			switch out[i] = strings.ToUpper(x); {
			case strings.Contains(x, "two"):
				return nil, llm.ErrDeclined
			case strings.Contains(x, "four"):
				out[i] = "PARAGRAPH <1>FOUR OF IT"
			case strings.Contains(x, "five") && len(texts) > 1:
				out[i] = ""
			}
		}
		return out, nil
	}
	tr := e.start(r, "ger")
	if err := e.run(true); err != nil {
		t.Fatal(err)
	}
	c, err := e.shelf.Chapter(e.ctx, e.boss, r.ID, tr, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"PARAGRAPH <b>ONE</b>", "Paragraph <b>two</b>", "PARAGRAPH FOUR OF IT<img", "PARAGRAPH <b>FIVE</b>"} {
		if !strings.Contains(c.HTML, want) {
			t.Errorf("no %s in %s", want, c.HTML)
		}
	}
	if k := e.row(r).Admin.Kept; k != 1 {
		t.Error(k)
	}

	// A model that never answers does not go through the whole book at someone's cost.
	big := e.add(e.lib, "big.epub", booktest.EPUB{Title: "Big", Chapters: []string{strings.Repeat("<p>x</p>", 3) + long(400, "Zed") + long(400, "Yan") + long(400, "Xav")}}.Build())
	e.m.answer = func(int, []string) ([]string, error) { return nil, llm.ErrDeclined }
	e.start(big, "ger")
	n := len(e.m.calls)
	if err := e.run(true); err == nil || err.Error() != llm.FaultAnswer || len(e.m.calls)-n > 13 {
		t.Fatal(err, len(e.m.calls)-n)
	}
}

func TestAgreementHolds(t *testing.T) {
	e := newEnv(t)
	r := e.add(e.lib, "a.epub", booktest.EPUB{Title: "Agreed", Chapters: []string{long(200, "Ann"), long(200, "Bob")}}.Build())
	e.start(r, "fre")
	e.tr.Use(llm.Config{Provider: llm.ProviderClaude, Model: "claude-fable-5-2", Keyed: true}, e.m)
	if err := e.run(true); err == nil || err.Error() != "ai_changed" || len(e.m.calls) != 0 {
		t.Fatal(err)
	}
	e.tr.Use(e.conf, nil)
	if _, err := e.tr.Prepare(e.ctx, e.boss, r.ID, r.Files[0].ID, "fre", false); code(err) != "ai_off" {
		t.Fatal(err)
	}
	// The file changed since.
	e.tr.Use(e.conf, e.m)
	e.start(r, "fre")
	name := filepath.Join(e.dir, "a.epub")
	if err := os.WriteFile(name, booktest.EPUB{Title: "Agreed", Chapters: []string{"<p>Other words.</p>"}}.Build(), 0o644); err != nil {
		t.Fatal(err)
	}
	e.age(name, 2*time.Hour)
	r = e.add(e.lib, "b.epub", booktest.EPUB{Title: "Another"}.Build())
	if err := e.run(true); err == nil || err.Error() != "ai_book_changed" {
		t.Fatal(err)
	}
}

// Rights are the books': what one may not open has no translation either.
func TestRights(t *testing.T) {
	e := newEnv(t)
	r := e.add(e.lib, "adult.epub", booktest.EPUB{Title: "Adult"}.Build())
	e.start(r, "fre")
	if _, err := e.tr.Prepare(e.ctx, e.kid, r.ID, r.Files[0].ID, "ger", false); code(err) != "forbidden" {
		t.Fatal(err)
	}
	if err := e.run(true); err != nil {
		t.Fatal(err)
	}
	tr, _ := id.Decode(id.File, e.row(r).ID)
	see := func(want string) {
		t.Helper()
		_, err1 := e.tr.View(e.ctx, e.kid, r.ID)
		_, err2 := e.shelf.Chapter(e.ctx, e.kid, r.ID, tr, 0)
		f, _, err3 := e.shelf.OpenFile(e.ctx, e.kid, r.ID, tr)
		if f != nil {
			f.Close()
		}
		if code(err1) != want || code(err2) != want || code(err3) != want {
			t.Fatal(err1, err2, err3)
		}
	}
	see("not_found") // unknown age, under a limit
	for age, want := range map[string]string{"18": "not_found", "10": ""} {
		if _, err := e.shelf.Edit(e.ctx, e.boss, r.ID, books.Edit{AgeRating: &age}); err != nil {
			t.Fatal(err)
		}
		see(want)
	}
	young := "10"
	if _, err := e.shelf.Edit(e.ctx, e.boss, r.ID, books.Edit{AgeRating: &young}); err != nil {
		t.Fatal(err)
	}
	e.kid.Policy.AllLibraries = false
	see("not_found")
	e.kid.Policy.AllLibraries = true
	v, err := e.tr.View(e.ctx, e.kid, r.ID)
	if err != nil || v.Setup != nil || len(v.Items) != 1 || v.Items[0].Admin != nil {
		t.Fatalf("%v %+v", err, v)
	}
	if err := e.tr.Delete(e.ctx, e.kid, r.ID, tr); code(err) != "forbidden" {
		t.Fatal(err)
	}
	other := e.add(e.lib, "other.epub", booktest.EPUB{Title: "Other"}.Build())
	if err := e.tr.Delete(e.ctx, e.boss, other.ID, tr); code(err) != "not_found" {
		t.Fatal(err)
	}
}

func TestSweep(t *testing.T) {
	e := newEnv(t)
	r := e.add(e.lib, "kept.epub", booktest.EPUB{Title: "Kept"}.Build())
	e.start(r, "fre")
	if err := e.run(true); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	l, _ := os.ReadDir(e.out)
	lost := filepath.Join(e.out, strings.Repeat("0", 32)+".epub")
	_ = os.WriteFile(lost, []byte("x"), 0o600)
	for _, name := range []string{lost, filepath.Join(e.out, l[0].Name())} {
		_ = os.Chtimes(name, old, old)
	}
	if err := e.tr.Sweep(e.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lost); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("not swept")
	}
	if _, err := os.Stat(filepath.Join(e.out, l[0].Name())); err != nil {
		t.Fatal(err)
	}
}
