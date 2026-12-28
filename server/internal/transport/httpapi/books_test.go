package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/books"
	"protoflix/server/internal/books/booktest"
	bookstore "protoflix/server/internal/books/sqlstore"
	"protoflix/server/internal/books/translate"
	trstore "protoflix/server/internal/books/translate/sqlstore"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/library"
	libstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/scanner"
	scanstore "protoflix/server/internal/scanner/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

type bookEnv struct {
	t    *testing.T
	h    http.Handler
	auth string
}

func (e *bookEnv) do(method, path, body string, header map[string]string) *httptest.ResponseRecorder {
	e.t.Helper()
	r := httptest.NewRequest(method, "http://"+serverHost+"/api/v1"+path, strings.NewReader(body))
	r.RemoteAddr = homeAddr
	if e.auth != "" {
		r.Header.Set("Authorization", "Bearer "+e.auth)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func (e *bookEnv) get(path string, into any) *httptest.ResponseRecorder {
	e.t.Helper()
	w := e.do("GET", path, "", nil)
	if w.Code != http.StatusOK {
		e.t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
	}
	if into != nil {
		if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
			e.t.Fatal(err)
		}
	}
	return w
}

// newBookEnv serves a library of these files, scanned and read.
func newBookEnv(t *testing.T, files map[string][]byte) *bookEnv {
	t.Helper()
	ctx := t.Context()
	data := t.TempDir()
	path, dir := filepath.Join(data, "p.db"), filepath.Join(data, "livres")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour) // past the settling window of the scanner
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(dir, name), old, old); err != nil {
			t.Fatal(err)
		}
	}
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
	ids, err := identity.NewService(sqlstore.New(db), identity.Options{Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2)})
	if err != nil {
		t.Fatal(err)
	}
	libs := library.NewService(libstore.New(db), library.Options{DataDir: filepath.Join(data, "data")})
	svc := books.New(bookstore.New(db), books.Options{Visible: libs.VisibleIDs, CacheDir: filepath.Join(data, "cache")})
	t.Cleanup(svc.Close)
	meta := identity.RequestMeta{ClientIP: netip.MustParseAddr("192.168.1.2"), Network: identity.NetworkLocal}
	g, err := ids.Setup(ctx, identity.NewAccount{Email: "a@example.test", Password: "correct horse battery", DisplayName: "A"}, identity.DeviceInfo{Name: "t", Client: "t"}, "", meta)
	if err != nil {
		t.Fatal(err)
	}
	boss, _ := ids.Authenticate(ctx, g.Token, meta)
	lib, err := libs.Create(ctx, boss, "Livres", library.Books, []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	src := scanner.SourceInfo{ID: lib.Sources[0].ID, Root: lib.Sources[0].Root, Keep: scanner.IndexableAny}
	if _, err := scanner.New(scanstore.New(db), scanner.Options{}).Scan(ctx, src, true, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Claim(ctx, src.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Index(ctx, src.ID, nil); err != nil {
		t.Fatal(err)
	}
	tr := translate.New(translate.Options{Dir: filepath.Join(data, "translations"), Store: trstore.New(db), Books: bookstore.New(db)})
	tr.SetShelf(svc)
	return &bookEnv{t: t, auth: g.Token, h: NewHandler(Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Build: buildinfo.Info{Version: "t"}, Identity: ids, Books: svc, BookTranslations: tr,
		LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16")}})}
}

type bookSeen struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Files []struct {
		ID, Format, State, Problem string // names of the JSON, whatever their case
	} `json:"files"`
	Progress *struct {
		Place, Offset int
	} `json:"progress"`
}

func (e *bookEnv) books() map[string]bookSeen {
	e.t.Helper()
	var page struct{ Items []bookSeen }
	e.get("/books", &page)
	out := map[string]bookSeen{}
	for _, b := range page.Items {
		var d bookSeen
		e.get("/books/"+b.ID, &d)
		out[b.Title] = d
	}
	return out
}

// The page a book is shown in: an origin of its own, no network, one script known by its hash.
func TestBookFramesAreClosed(t *testing.T) {
	e := newBookEnv(t, nil)
	e.auth = "" // an iframe without the session's origin sends nothing: the page holds no secret
	for _, kind := range []string{"epub", "pdf"} {
		w := e.do("GET", "/books/frames/"+kind, "", nil)
		csp := w.Header().Get("Content-Security-Policy")
		if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: %d %v", kind, w.Code, w.Header())
		}
		for _, want := range []string{"sandbox allow-scripts;", "default-src 'none'", "script-src 'sha256-", "img-src blob:;", "font-src blob:;", "form-action 'none'", "base-uri 'none'", "frame-ancestors 'self'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: %q missing from %q", kind, want, csp)
			}
		}
		if n := len(w.Header().Values("Content-Security-Policy")); n != 1 {
			t.Errorf("%s: %d policies", kind, n)
		}
		for _, never := range []string{"allow-same-origin", "allow-popups", "allow-top-navigation", "allow-forms", "connect-src", "http:", "https:", "data:", "'unsafe-eval'", "script-src 'unsafe-inline'"} {
			if strings.Contains(csp, never) {
				t.Errorf("%s: %q in %q", kind, never, csp)
			}
		}
		if x := w.Header().Get("X-Frame-Options"); x != "" {
			t.Errorf("%s: X-Frame-Options %q closes the frame to the interface", kind, x)
		}
	}
}

// A hostile book from its file to the answers the reader receives.
func TestHostileBookOverHTTP(t *testing.T) {
	hostile := booktest.EPUB{Title: "Piège", Chapters: []string{
		`<h1 onclick="alert(1)">Titre</h1><script>fetch('/api/v1/me')</script><p style="background:url(https://evil.example/t.png)">Texte lisible</p>
<iframe src="https://evil.example/"></iframe><object data="x.swf"></object><form action="https://evil.example/"><input name="a"/></form>
<img src="https://evil.example/p.gif"/><img src="cover.png" alt="La mer"/><a href="javascript:alert(1)">lien</a><a href="https://example.org/">dehors</a><meta http-equiv="refresh" content="0;url=https://evil.example/"/>`,
		"<p>Fin.</p>",
	}, Files: map[string]string{"OEBPS/style.css": `@import "https://evil.example/a.css"; @font-face{font-family:x;src:url(https://evil.example/f.woff)} p{color:red;background:url(//evil.example/b.png)}`}}
	e := newBookEnv(t, map[string][]byte{"piege.epub": hostile.Build()})
	b := e.books()["Piège"]
	if len(b.Files) != 1 || b.Files[0].State != "ready" {
		t.Fatalf("%+v", b)
	}
	base := "/books/" + b.ID + "/files/" + b.Files[0].ID
	var c struct {
		HTML      string   `json:"html"`
		Styles    []string `json:"styles"`
		Resources []int    `json:"resources"`
	}
	w := e.get(base+"/chapters/0", &c)
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("a chapter never goes out as a page: %s", ct)
	}
	if !strings.Contains(c.HTML, "Texte lisible") || !strings.Contains(c.HTML, `alt="La mer"`) || len(c.Resources) != 1 {
		t.Fatalf("lost: %+v", c)
	}
	if bad := regexp.MustCompile(`(?i)<script|<iframe|<object|<form|<input|<meta|javascript:|\son\w+=|evil\.example`).FindString(c.HTML + strings.Join(c.Styles, "\n")); bad != "" {
		t.Fatalf("%q left in %+v", bad, c)
	}
	// A picture goes out as a picture, closed to anything else.
	w = e.get(base+"/resources/"+strconv.Itoa(c.Resources[0]), nil)
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("resource: %v", w.Header())
	}
	// The raw file downloads; it never opens as a page of this site.
	w = e.get(base, nil)
	if ct := w.Header().Get("Content-Type"); strings.Contains(ct, "html") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("file: %v", w.Header())
	}
	for _, path := range []string{"/chapters/2", "/chapters/-1", "/chapters/x", "/resources/9999"} {
		if w := e.do("GET", base+path, "", nil); w.Code < 400 || w.Code >= 500 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}

func TestProtectedBookSaysSo(t *testing.T) {
	e := newBookEnv(t, map[string][]byte{"drm.epub": booktest.EPUB{Title: "Fermé", Files: map[string]string{
		"META-INF/encryption.xml": `<?xml version="1.0"?><encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes128-cbc"/><enc:CipherData><enc:CipherReference URI="OEBPS/c1.xhtml"/></enc:CipherData></enc:EncryptedData></encryption>`,
		"META-INF/rights.xml":     `<rights/>`,
	}}.Build()})
	b := e.books()["Fermé"]
	if len(b.Files) != 1 || b.Files[0].State != "protected" {
		t.Fatalf("%+v", b)
	}
	if w := e.do("GET", "/books/"+b.ID+"/files/"+b.Files[0].ID+"/chapters/0", "", nil); w.Code < 400 || w.Code >= 500 {
		t.Fatalf("chapter of a protected book: %d", w.Code)
	}
}

// Another device resumes at the same place; a bookmark comes back too; the session is needed for all of it.
func TestBookPlaceOverHTTP(t *testing.T) {
	e := newBookEnv(t, map[string][]byte{"a.epub": booktest.EPUB{Title: "A"}.Build(), "scan.pdf": booktest.PDF{Title: "Carnet de bord", Pages: []string{"Un", "Deux", "Trois"}}.Build()})
	all := e.books()
	a, b := all["A"], all["Carnet de bord"]
	w := e.do("PUT", "/books/"+a.ID+"/progress", `{"file_id":"`+a.Files[0].ID+`","place":1,"offset":3,"percent":0.6,"finished":false}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("progress: %d %s", w.Code, w.Body)
	}
	if got := e.books()["A"]; got.Progress == nil || got.Progress.Place != 1 || got.Progress.Offset != 3 {
		t.Fatalf("%+v", got.Progress)
	}
	// A device that did not know of it is told, with that place, and moves nothing.
	w = e.do("PUT", "/books/"+a.ID+"/progress?known=none", `{"file_id":"`+a.Files[0].ID+`","place":0,"offset":9,"percent":0.2,"finished":false}`, nil)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"code":"book_further"`) || !strings.Contains(w.Body.String(), `"offset":3`) {
		t.Fatalf("a place behind: %d %s", w.Code, w.Body)
	}
	var told struct {
		Progress struct {
			UpdatedAt string `json:"updated_at"`
		} `json:"progress"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &told); err != nil {
		t.Fatal(err)
	}
	w = e.do("PUT", "/books/"+a.ID+"/progress?known="+told.Progress.UpdatedAt, `{"file_id":"`+a.Files[0].ID+`","place":0,"offset":9,"percent":0.2,"finished":false}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("a place chosen: %d %s", w.Code, w.Body)
	}
	if w = e.do("PUT", "/books/"+a.ID+"/progress?known=yesterday", `{"place":0,"percent":0}`, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("a wrong date: %d", w.Code)
	}
	if w := e.do("PUT", "/books/"+a.ID+"/progress", `{"place":-1,"offset":0,"percent":7,"finished":false}`, nil); w.Code < 400 || w.Code >= 500 {
		t.Fatalf("a wrong place: %d", w.Code)
	}
	w = e.do("POST", "/books/"+b.ID+"/bookmarks", `{"file_id":"`+b.Files[0].ID+`","place":2,"offset":0,"percent":0.9,"label":"Page 3"}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("bookmark: %d %s", w.Code, w.Body)
	}
	// The time spent, told with the place.
	today := time.Now().Format(time.DateOnly)
	if w := e.do("POST", "/books/"+a.ID+"/time", `{"seconds":90,"day":"`+today+`"}`, nil); w.Code != http.StatusNoContent {
		t.Fatalf("time: %d %s", w.Code, w.Body)
	}
	if w := e.do("PUT", "/books/goal", `{"minutes":15}`, nil); w.Code != http.StatusNoContent {
		t.Fatalf("goal: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/books/time?book_id="+a.ID, "", nil); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"days":[{"day":"`+today+`","seconds":90}],"finished":0,"goal":15}` {
		t.Fatalf("time read: %d %s", w.Code, w.Body)
	}
	// A passage highlighted, then written about.
	w = e.do("POST", "/books/"+a.ID+"/notes", `{"file_id":"`+a.Files[0].ID+`","place":0,"offset":2,"length":5,"percent":0.1,"color":"blue","quote":"cinq"}`, nil)
	var note struct{ ID, Color, Note, Quote string }
	if err := json.Unmarshal(w.Body.Bytes(), &note); err != nil || w.Code != http.StatusCreated {
		t.Fatalf("note: %d %s", w.Code, w.Body)
	}
	w = e.do("PATCH", "/books/"+a.ID+"/notes/"+note.ID, `{"note":"À relire"}`, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &note); err != nil || w.Code != http.StatusOK || note.Note != "À relire" || note.Color != "blue" || note.Quote != "cinq" {
		t.Fatalf("note changed: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/books/"+a.ID+"/notes", "", nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), note.ID) {
		t.Fatalf("notes: %d %s", w.Code, w.Body)
	}
	if w := e.do("DELETE", "/books/"+a.ID+"/notes/"+note.ID, "", nil); w.Code != http.StatusNoContent {
		t.Fatalf("note removed: %d %s", w.Code, w.Body)
	}
	// A part of the file, as the reader of a PDF asks for it.
	w = e.do("GET", "/books/"+b.ID+"/files/"+b.Files[0].ID, "", map[string]string{"Range": "bytes=0-4"})
	if w.Code != http.StatusPartialContent || w.Body.String() != "%PDF-" {
		t.Fatalf("range: %d %q", w.Code, w.Body)
	}
	e.auth = ""
	for _, path := range []string{"/books", "/books/" + a.ID, "/books/" + a.ID + "/cover", "/books/" + a.ID + "/notes", "/books/" + a.ID + "/files/" + a.Files[0].ID, "/books/" + a.ID + "/files/" + a.Files[0].ID + "/chapters/0"} {
		if w := e.do("GET", path, "", nil); w.Code != http.StatusUnauthorized {
			t.Errorf("%s without a session: %d", path, w.Code)
		}
	}
}
