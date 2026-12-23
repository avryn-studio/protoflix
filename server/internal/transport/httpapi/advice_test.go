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

	"protoflix/server/internal/advice"
	advstore "protoflix/server/internal/advice/sqlstore"
	"protoflix/server/internal/catalog"
	catstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

type twoPeople []advice.Person

func (l twoPeople) People(context.Context) ([]advice.Person, error) { return l, nil }
func (l twoPeople) Principal(_ context.Context, a id.ID) (identity.Principal, bool, error) {
	return identity.Principal{AccountID: a}, a == l[0].ID || a == l[1].ID, nil
}

// The routes: malformed ids, what a person shows of itself, and a title nobody sees. The rules are tested with the catalogue.
func TestAdviceRoutes(t *testing.T) {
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
	cat := catalog.NewService(catstore.New(db), func(context.Context, identity.Principal) ([]id.ID, error) { return nil, nil })
	people := make(twoPeople, 2)
	h := NewHandler(Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Build: buildinfo.Info{Version: "test"}, Identity: svc,
		Advice:        advice.New(advice.Options{Store: advstore.New(db), Accounts: people, Titles: cat}),
		LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("127.0.0.0/8")},
	})
	e := &jobsEnv{idEnv: &idEnv{t: t, h: h}, svc: svc}
	_, adult, adminID, adultID := e.tokens()
	people[0], people[1] = advice.Person{ID: adminID, Name: "A", Color: "#111111"}, advice.Person{ID: adultID, Name: "B", Color: "#222222"}

	expect(t, e.do(req{method: "GET", path: "/api/v1/me/advice"}), http.StatusUnauthorized, "")
	w := e.do(req{method: "GET", path: "/api/v1/me/advice", header: adult})
	expect(t, w, http.StatusOK, "")
	if got := strings.TrimSpace(w.Body.String()); got != `{"items":[]}` {
		t.Fatalf("nothing advised: %s", got)
	}
	w = e.do(req{method: "GET", path: "/api/v1/me/advice/people", header: adult})
	expect(t, w, http.StatusOK, "")
	var got struct{ Items []map[string]any }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Items) != 1 || len(got.Items[0]) != 3 || got.Items[0]["display_name"] != "A" {
		t.Fatalf("people: %s", w.Body)
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/me/advice/people?item_id=nope", header: adult}), http.StatusBadRequest, "bad_request")

	send := func(item, to string) string {
		b, _ := json.Marshal(map[string]string{"item_id": item, "to": to})
		return string(b)
	}
	admin, title := id.Encode(id.Account, adminID), id.Encode(id.Item, id.New())
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/advice", body: send("nope", admin), header: adult}), http.StatusNotFound, "not_found")
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/advice", body: send(title, "nope"), header: adult}), http.StatusNotFound, "not_found")
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/advice", body: send(title, admin), header: adult}), http.StatusNotFound, "not_found")
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/me/advice/nope", header: adult}), http.StatusNotFound, "not_found")
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/me/advice/" + id.Encode(id.Advice, id.New()), header: adult}), http.StatusNotFound, "not_found")
}
