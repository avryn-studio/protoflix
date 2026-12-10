package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/sqlitedb"
	workerstore "protoflix/server/internal/workerapi/sqlstore"
	"protoflix/server/migrations"
)

// An administrator enrolls a remote worker, gets its token once, sees it in the
// list and revokes it (ADR 0020, V2 step 3a).
func TestWorkersRoutes(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "w.db")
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
	pin := make([]byte, 32)
	e := newIDEnv(t, func(o *Options) { o.Workers, o.WorkerPin, o.InternalAPI = workerstore.New(db), pin, true })
	body := strings.Replace(setupBody, `"device"`, `"session_mode":"token","device"`, 1)
	w := e.do(req{method: "POST", path: "/api/v1/setup", body: body, origin: self})
	expect(t, w, http.StatusCreated, "")
	var g struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &g)
	auth := map[string]string{"Authorization": "Bearer " + g.Token}

	expect(t, e.do(req{method: "GET", path: "/api/v1/admin/workers"}), http.StatusUnauthorized, "")
	w = e.do(req{method: "POST", path: "/api/v1/admin/workers", header: auth, body: `{"name":"gpu"}`})
	expect(t, w, http.StatusCreated, "")
	var enrolled struct {
		Worker struct{ ID string } `json:"worker"`
		Token  string              `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &enrolled)
	if !strings.HasPrefix(enrolled.Token, "pfw1_") || !strings.HasPrefix(enrolled.Worker.ID, "wrk_") {
		t.Fatalf("enrolled: %s", w.Body)
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/workers", header: auth, body: `{"name":"gpu"}`}), http.StatusConflict, "name_taken")
	expect(t, e.do(req{method: "POST", path: "/api/v1/admin/workers", header: auth, body: `{"name":""}`}), http.StatusUnprocessableEntity, "validation_failed")
	w = e.do(req{method: "GET", path: "/api/v1/admin/workers", header: auth})
	expect(t, w, http.StatusOK, "")
	if strings.Contains(w.Body.String(), enrolled.Token) || !strings.Contains(w.Body.String(), `"name":"gpu"`) {
		t.Fatalf("list: %s", w.Body)
	}
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/admin/workers/" + enrolled.Worker.ID, header: auth}), http.StatusNoContent, "")
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/admin/workers/" + enrolled.Worker.ID, header: auth}), http.StatusNotFound, "not_found")
}
