package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/notify/outside"
	notifystore "protoflix/server/internal/notify/sqlstore"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// An administrator adds a destination, sees its signing secret once, and never
// reads its address again (ADR 0034).
func TestNotificationDestinationRoutes(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "n.db")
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
	box, err := secretbox.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	e := newIDEnv(t, func(o *Options) {
		o.NotifyOutside = outside.New(outside.Options{Store: notifystore.NewDestinations(db, box), Events: []string{"job.failed"}})
	})
	const base = "/api/v1/admin/notification-destinations"
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: strings.Replace(setupBody, `"device"`, `"session_mode":"token","device"`, 1), origin: self})
	expect(t, w, http.StatusCreated, "")
	var g struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	auth := map[string]string{"Authorization": "Bearer " + g.Token}

	expect(t, e.do(req{method: "GET", path: base}), http.StatusUnauthorized, "")
	expect(t, e.do(req{method: "POST", path: base, body: `{}`, origin: self}), http.StatusUnauthorized, "")
	const hidden = "hidden-path"
	body := `{"kind":"webhook","name":"Maison","events":["job.failed"],"url":"https://example.org/` + hidden + `"}`
	w = e.do(req{method: "POST", path: base, header: auth, body: body})
	expect(t, w, http.StatusCreated, "")
	var made struct {
		Destination struct{ ID string } `json:"destination"`
		Secret      string              `json:"secret"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &made)
	if !strings.HasPrefix(made.Secret, "pfwh_") || !strings.HasPrefix(made.Destination.ID, "ntd_") || strings.Contains(w.Body.String(), hidden) {
		t.Fatalf("made: kind of secret, id or address")
	}
	w = e.do(req{method: "GET", path: base, header: auth})
	expect(t, w, http.StatusOK, "")
	if s := w.Body.String(); strings.Contains(s, made.Secret) || strings.Contains(s, hidden) || !strings.Contains(s, `"name":"Maison"`) {
		t.Fatalf("list: %s", s)
	}
	w = e.do(req{method: "PATCH", path: base + "/" + made.Destination.ID, header: auth, body: `{"enabled":false}`})
	expect(t, w, http.StatusOK, "")
	if s := w.Body.String(); strings.Contains(s, "secret") || !strings.Contains(s, `"enabled":false`) {
		t.Fatalf("changed: %s", s)
	}
	expect(t, e.do(req{method: "DELETE", path: base + "/" + made.Destination.ID, header: auth}), http.StatusNoContent, "")
	expect(t, e.do(req{method: "DELETE", path: base + "/" + made.Destination.ID, header: auth}), http.StatusNotFound, "not_found")
}
