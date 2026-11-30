package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/repo"
	modsqlstore "protoflix/server/internal/modules/sqlstore"
	"protoflix/server/internal/modules/store"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func moduleArchive(t *testing.T, id string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"protocol":1,"id":"` + id + `","version":"1.0","name":"Tool","category":"metadata","support":"validated","program":"tool",
		"capabilities":{"network_hosts":[{"host":"tool.example.org","why":"its service"}]}}`
	if err := os.WriteFile(filepath.Join(dir, repo.ManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "tool"), []byte("program"), 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := repo.Pack(dir, &buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestModuleStoreRoutes(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "h.db")
	mg, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mg.Up(ctx); err != nil {
		t.Fatal(err)
	}
	mg.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ident, err := identity.NewService(sqlstore.New(db), identity.Options{
		Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2),
	})
	if err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.New(store.Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	mods := modules.NewService(modsqlstore.New(db), box, nil, st.Load(nil)...)
	st.SetCatalog(mods)
	t.Cleanup(st.Close)
	e := &idEnv{t: t, h: NewHandler(Options{
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Build:          buildinfo.Info{Version: "test"},
		Identity:       ident,
		Modules:        mods,
		ModuleStore:    st,
		LocalNetworks:  []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("10.0.0.0/8")},
		AllowedOrigins: []string{"http://localhost:5173"},
	})}
	cs := e.browserSession()
	as := func(method, path, body string, extra ...string) req {
		h := map[string]string{headerCSRF: csrfOf(cs)}
		for i := 0; i+1 < len(extra); i += 2 {
			h[extra[i]] = extra[i+1]
		}
		return req{method: method, path: path, body: body, origin: self, cookies: cs, header: h}
	}
	const base = "/api/v1/admin/module-store"

	// An administrator's: nobody else's.
	for _, q := range []req{{method: "GET", path: base}, {method: "POST", path: base + "/check", origin: self}, {method: "POST", path: base + "/files", origin: self},
		{method: "POST", path: base + "/install", origin: self}, {method: "POST", path: "/api/v1/admin/modules/x.tool/rollback", origin: self}} {
		expect(t, e.do(q), http.StatusUnauthorized, "")
	}

	w := e.do(as("GET", base, ""))
	expect(t, w, http.StatusOK, "")
	var ov store.Overview
	if err := json.Unmarshal(w.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	if ov.Sources == nil || ov.Offers == nil || ov.CheckedAt != nil {
		t.Errorf("overview %s", w.Body)
	}

	// A file: read, shown, then installed on a yes.
	expect(t, e.do(as("POST", base+"/files", moduleArchive(t, "x.tool"))), http.StatusBadRequest, "")
	octet := []string{"Content-Type", "application/octet-stream"}
	expect(t, e.do(as("POST", base+"/files", "not an archive", octet...)), http.StatusUnprocessableEntity, "module_refused")
	expect(t, e.do(as("POST", base+"/files", moduleArchive(t, "demo.mod"), octet...)), http.StatusUnprocessableEntity, "module_refused")
	w = e.do(as("POST", base+"/files", moduleArchive(t, "x.tool"), octet...))
	expect(t, w, http.StatusOK, "")
	var o store.Offer
	if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	if o.Official || o.Token == "" || o.ID != "x.tool" {
		t.Fatalf("offer %s", w.Body)
	}
	route := base + "/files/" + o.Token + "/install"
	yes := `{"capabilities_digest":"` + o.CapabilitiesDigest + `","accept_risk":true}`
	expect(t, e.do(as("POST", base+"/files/nothex/install", yes)), http.StatusNotFound, "")
	expect(t, e.do(as("POST", route, `{"capabilities_digest":"`+o.CapabilitiesDigest+`"}`)), http.StatusPreconditionRequired, "module_risk_not_accepted")
	expect(t, e.do(as("POST", route, `{"capabilities_digest":"other","accept_risk":true}`)), http.StatusConflict, "module_capabilities_changed")
	w = e.do(as("POST", route, yes))
	expect(t, w, http.StatusOK, "")
	var v modules.View
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if v.Installation == nil || v.Installation.Official || v.Installation.Version != "1.0" || v.Support != "experimental" {
		t.Errorf("view %s", w.Body)
	}

	var details string
	if err := db.Reader().QueryRowContext(ctx, `SELECT details FROM audit_events WHERE action = 'module.installed'`).Scan(&details); err != nil {
		t.Fatalf("no audit line: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(details), &got); err != nil {
		t.Fatal(err)
	}
	if got["module"] != "x.tool" || got["official"] != false || got["risk_accepted"] != true {
		t.Errorf("audit %s", details)
	}

	expect(t, e.do(as("POST", "/api/v1/admin/modules/x.tool/rollback", "")), http.StatusConflict, "module_no_previous")
	expect(t, e.do(as("POST", "/api/v1/admin/modules/x.none/rollback", "")), http.StatusNotFound, "")

	// Sources: refused without the yes, or badly written.
	pub := "ed25519:" + "O2onvM62pC1io6jQKm8Nc2UyFXcd4kOmOsBIoYtZ2ik="
	addr := `"name":"Other","url":"https://other.example.org","public_key":"` + pub + `"`
	expect(t, e.do(as("POST", base+"/sources", `{`+addr+`}`)), http.StatusPreconditionRequired, "module_risk_not_accepted")
	expect(t, e.do(as("POST", base+"/sources", `{"name":"Other","url":"http://other.example.org","public_key":"`+pub+`","accept_risk":true}`)), http.StatusUnprocessableEntity, "validation_failed")
	w = e.do(as("POST", base+"/sources", `{`+addr+`,"accept_risk":true}`))
	expect(t, w, http.StatusCreated, "")
	var src store.Source
	if err := json.Unmarshal(w.Body.Bytes(), &src); err != nil {
		t.Fatal(err)
	}
	expect(t, e.do(as("DELETE", base+"/sources/official", "")), http.StatusNotFound, "")
	expect(t, e.do(as("DELETE", base+"/sources/"+src.ID, "")), http.StatusNoContent, "")

	// Leaving: the program goes with its data.
	expect(t, e.do(as("POST", "/api/v1/admin/modules/x.tool/purge", "", headerConfirmPurge, "x.tool")), http.StatusNoContent, "")
	expect(t, e.do(as("GET", "/api/v1/admin/modules/x.tool", "")), http.StatusNotFound, "")
}
