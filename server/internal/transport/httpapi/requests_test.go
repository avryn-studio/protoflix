package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/catalog"
	catstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/requests"
	reqstore "protoflix/server/internal/requests/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

type oneFilm struct{ metadata.Provider }

func (oneFilm) Name() string { return "tmdb" }
func (oneFilm) Search(_ context.Context, k metadata.Kind, _ string, _ int) ([]metadata.Candidate, error) {
	if k == metadata.Movie {
		return []metadata.Candidate{{ID: "603", Title: "Matrix", Year: 1999, PosterPath: "/m.jpg"}}, nil
	}
	return nil, nil
}
func (oneFilm) Details(_ context.Context, k metadata.Kind, i string) (metadata.Details, error) {
	if k != metadata.Movie || i != "603" {
		return metadata.Details{}, metadata.ErrNotFound
	}
	return metadata.Details{ID: i, Title: "Matrix", Year: 1999, Images: []metadata.Image{{Kind: "poster", Path: "/m.jpg"}}}, nil
}
func (oneFilm) Image(context.Context, string, string) ([]byte, string, error) {
	return []byte("\xff\xd8\xff\xe0 image"), "image/jpeg", nil
}

type anyone struct{}

func (anyone) Principal(_ context.Context, a id.ID) (identity.Principal, bool, error) {
	return identity.Principal{AccountID: a, Policy: identity.Policy{AgeLimit: identity.AgeNone}}, true, nil
}

// The routes: who may call what, and what each one says. The rules are tested with the catalogue.
func TestRequestRoutes(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "c.db")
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
	svc, err := identity.NewService(sqlstore.New(db), identity.Options{
		Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2)})
	if err != nil {
		t.Fatal(err)
	}
	source := func() metadata.Provider { return oneFilm{} }
	reqs := requests.New(requests.Options{Store: reqstore.New(db), Accounts: anyone{}, Source: func() metadata.Provider { return source() },
		Titles: catalog.NewService(catstore.New(db), func(context.Context, identity.Principal) ([]id.ID, error) { return nil, nil })})
	h := NewHandler(Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Build: buildinfo.Info{Version: "test"}, Identity: svc, Requests: reqs,
		Artwork:       &catalog.ArtworkCache{Dir: t.TempDir(), Provider: func(string) metadata.Provider { return oneFilm{} }},
		LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("127.0.0.0/8")},
	})
	e := &jobsEnv{idEnv: &idEnv{t: t, h: h}, svc: svc}
	admin, adult, _, _ := e.tokens()
	const mine, all = "/api/v1/me/requests", "/api/v1/admin/requests"
	ask, request := id.Encode(id.Ask, id.New()), id.Encode(id.Request, id.New())

	// Off, every route says so, and an administrator's stays one.
	for _, r := range []req{
		{method: "GET", path: mine}, {method: "POST", path: mine, body: `{"title_id":"movie-603"}`}, {method: "DELETE", path: mine + "/" + ask},
		{method: "GET", path: mine + "/search?q=matrix"}, {method: "GET", path: mine + "/titles/movie-603"}, {method: "GET", path: mine + "/titles/movie-603/poster"},
		{method: "GET", path: all}, {method: "PATCH", path: all + "/" + request, body: `{"state":"accepted"}`},
	} {
		if r.method == "GET" {
			expect(t, e.do(r), http.StatusUnauthorized, "")
		} else { // without a session nor a token, a write stops at the cross-site guard
			expect(t, e.do(r), http.StatusForbidden, "csrf_rejected")
		}
		r.header = admin
		expect(t, e.do(r), http.StatusForbidden, "module_disabled")
		if strings.HasPrefix(r.path, all) {
			r.header = adult
			expect(t, e.do(r), http.StatusForbidden, "forbidden")
		}
	}
	(&requests.Module{S: reqs}).Configure(ctx, true, nil)

	into := func(method, path, body string, header map[string]string, v any) {
		t.Helper()
		w := e.do(req{method: method, path: path, body: body, header: header})
		expect(t, w, http.StatusOK, "")
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			t.Fatal(err, w.Body)
		}
	}
	var found struct{ Items []requests.TitleView }
	into("GET", mine+"/search?q=matrix", "", adult, &found)
	if len(found.Items) != 1 || found.Items[0].ID != "movie-603" || found.Items[0].PosterURL == nil {
		t.Fatalf("found: %+v", found)
	}
	w := e.do(req{method: "GET", path: *found.Items[0].PosterURL + "?w=360", header: adult})
	expect(t, w, http.StatusOK, "")
	if w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("poster: %v", w.Header())
	}
	expect(t, e.do(req{method: "GET", path: mine + "/titles/movie-603/poster?w=5", header: adult}), http.StatusBadRequest, "bad_request")
	expect(t, e.do(req{method: "GET", path: mine + "/search", header: adult}), http.StatusUnprocessableEntity, "validation_failed")
	expect(t, e.do(req{method: "POST", path: mine, body: `{"title_id":"movie-1"}`, header: adult}), http.StatusNotFound, "not_found")
	expect(t, e.do(req{method: "POST", path: mine, body: `{"title_id":"movie-603","note":"` + strings.Repeat("é", 281) + `"}`, header: adult}), http.StatusUnprocessableEntity, "validation_failed")

	var asked requests.View
	into("POST", mine, `{"title_id":"movie-603","note":"Pour <b>dimanche</b>"}`, adult, &asked)
	if asked.State != requests.Pending || asked.Note != "Pour <b>dimanche</b>" {
		t.Fatalf("asked: %+v", asked)
	}
	var list requests.List
	into("GET", mine, "", adult, &list)
	if len(list.Items) != 1 || list.Waiting != 1 || *list.WaitingMax != requests.WaitingDefault {
		t.Fatalf("mine: %+v", list)
	}
	var theirs struct{ Items []requests.AdminView }
	into("GET", all, "", admin, &theirs)
	if len(theirs.Items) != 1 || len(theirs.Items[0].Askers) != 1 {
		t.Fatalf("all: %+v", theirs)
	}
	at := all + "/" + theirs.Items[0].ID
	expect(t, e.do(req{method: "PATCH", path: at, body: `{"state":"arrived"}`, header: admin}), http.StatusUnprocessableEntity, "validation_failed")
	expect(t, e.do(req{method: "PATCH", path: all + "/nope", body: `{"state":"accepted"}`, header: admin}), http.StatusNotFound, "not_found")
	var answer requests.AdminView
	into("PATCH", at, `{"state":"refused","reason":"Déjà vu"}`, admin, &answer)
	if answer.State != requests.Refused || answer.Reason != "Déjà vu" {
		t.Fatalf("answer: %+v", answer)
	}
	expect(t, e.do(req{method: "DELETE", path: mine + "/" + asked.ID, header: admin}), http.StatusNotFound, "not_found")
	expect(t, e.do(req{method: "DELETE", path: mine + "/" + asked.ID, header: adult}), http.StatusNoContent, "")
	expect(t, e.do(req{method: "DELETE", path: mine + "/" + asked.ID, header: adult}), http.StatusNotFound, "not_found")

	source = func() metadata.Provider { return nil }
	expect(t, e.do(req{method: "GET", path: mine + "/search?q=other", header: adult}), http.StatusConflict, "metadata_source_off")
}
