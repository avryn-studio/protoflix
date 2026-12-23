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

	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/modules"
	modsqlstore "protoflix/server/internal/modules/sqlstore"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/subtitles/ai"
	"protoflix/server/internal/updates"
	"protoflix/server/migrations"
)

// coreSource stands for TMDB: a function of the server with a secret.
type coreSource struct{ key string }

func (m *coreSource) Manifest() modules.Manifest {
	return modules.Manifest{ID: "metadata.test", Name: "Source", Category: "metadata", Support: "experimental", Core: true,
		Network:  []modules.Use{{Host: "api.example.org", Why: "fiches"}},
		Settings: []modules.Setting{{Key: "api_key", Label: "Clé", Type: modules.Secret, Required: true}}}
}
func (m *coreSource) Configure(_ context.Context, on bool, s map[string]any) {
	m.key, _ = s["api_key"].(string)
	if !on {
		m.key = ""
	}
}
func (m *coreSource) Check(context.Context) error { return nil }
func (m *coreSource) Unavailable() string         { return "" }

// TestServerFeatures: updates and metadata sources are set on their own routes,
// with a module's guarantees, and the catalogue no longer has them.
func TestServerFeatures(t *testing.T) {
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
	src := &coreSource{}
	up := updates.New(updates.Options{Dir: t.TempDir(), Version: "1.0.0"}) // no layout: not managed
	translations := ai.New(ai.Options{})
	mods := modules.NewService(modsqlstore.New(db), box, nil, src, &purgeModule{}, &ai.Module{S: translations},
		&updates.Module{S: up, DefaultURL: "https://updates.example.org/latest.json"})
	if err := mods.Start(ctx); err != nil {
		t.Fatal(err)
	}
	e := &idEnv{t: t, h: NewHandler(Options{
		Logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		Build:           buildinfo.Info{Version: "test"},
		Identity:        ident,
		Modules:         mods,
		Updates:         up,
		MetadataSources: []string{"metadata.test"},
		Translations:    translations,
		LocalNetworks:   []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("10.0.0.0/8")},
		AllowedOrigins:  []string{"http://localhost:5173"},
	})}
	cs := e.browserSession()
	call := func(method, path, body string, hdr ...string) *http.Response {
		h := map[string]string{headerCSRF: csrfOf(cs)}
		for i := 0; i+1 < len(hdr); i += 2 {
			h[hdr[i]] = hdr[i+1]
		}
		return e.do(req{method: method, path: path, body: body, origin: self, cookies: cs, header: h}).Result()
	}
	decode := func(r *http.Response, want int, v any) {
		t.Helper()
		b, _ := io.ReadAll(r.Body)
		if r.StatusCode != want {
			t.Fatalf("status %d, want %d: %s", r.StatusCode, want, b)
		}
		if v != nil {
			if err := json.Unmarshal(b, v); err != nil {
				t.Fatalf("%v: %s", err, b)
			}
		}
	}

	// The catalogue: only the optional modules, the translation among them.
	var list []modules.View
	decode(call("GET", "/api/v1/admin/modules", ""), 200, &list)
	if len(list) != 2 || list[0].ID != ai.ModuleID || list[0].State != "disabled" || list[1].ID != "test.mod" {
		t.Fatalf("catalogue: %+v", list)
	}
	for _, id := range []string{"metadata.test", updates.ModuleID} {
		decode(call("GET", "/api/v1/admin/modules/"+id, ""), 404, nil)
		decode(call("PATCH", "/api/v1/admin/modules/"+id, `{"enabled":true}`), 404, nil)
		decode(call("POST", "/api/v1/admin/modules/"+id+"/purge", "", headerConfirmPurge, id), 404, nil)
	}

	// Metadata sources: off at first, hosts shown, the secret never returned.
	var srcs struct{ Items []modules.Feature }
	decode(call("GET", "/api/v1/admin/metadata-sources", ""), 200, &srcs)
	if len(srcs.Items) != 1 || srcs.Items[0].State != "disabled" || !strings.Contains(mustJSON(srcs.Items[0].Capabilities), "api.example.org") {
		t.Fatalf("sources: %+v", srcs)
	}
	var f modules.Feature
	decode(call("PATCH", "/api/v1/admin/metadata-sources/metadata.test", `{"enabled":true}`), 200, &f)
	if f.State != "needs_setup" {
		t.Fatalf("without its key: %s", f.State)
	}
	resp := call("PATCH", "/api/v1/admin/metadata-sources/metadata.test", `{"settings":{"api_key":"s3cret"}}`)
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || strings.Contains(string(raw), "s3cret") || !strings.Contains(string(raw), `"has_value":true`) {
		t.Fatalf("set the key: %d %s", resp.StatusCode, raw)
	}
	if src.key != "s3cret" {
		t.Fatal("the source did not get its key")
	}
	decode(call("PATCH", "/api/v1/admin/metadata-sources/test.mod", `{"enabled":true}`), 404, nil)
	decode(call("POST", "/api/v1/admin/metadata-sources/metadata.test/purge", "", headerConfirmPurge, "metadata.test"), 409, nil)
	decode(call("PATCH", "/api/v1/admin/metadata-sources/metadata.test", `{"enabled":false}`), 200, nil)
	decode(call("POST", "/api/v1/admin/metadata-sources/metadata.test/purge", ""), 428, nil)
	decode(call("POST", "/api/v1/admin/metadata-sources/metadata.test/purge", "", headerConfirmPurge, "metadata.test"), 204, nil)
	decode(call("GET", "/api/v1/admin/metadata-sources", ""), 200, &srcs)
	if s := srcs.Items[0].Settings[0]; s.HasValue == nil || *s.HasValue {
		t.Fatalf("the key survived the purge: %+v", s)
	}

	// Subtitle translation: off at first, set up without ever giving its key back.
	// It stays off here: switched on, it would ask the provider about the key.
	const translation = "/api/v1/admin/subtitle-translation"
	resp = call("PATCH", translation, `{"settings":{"claude_key":"s3cret"}}`)
	raw, _ = io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || strings.Contains(string(raw), "s3cret") || !strings.Contains(string(raw), `"has_value":true`) ||
		!strings.Contains(string(raw), `"ready":false`) || !strings.Contains(string(raw), `"model":"claude-opus-5-5"`) {
		t.Fatalf("translation: %d %s", resp.StatusCode, raw)
	}
	decode(call("POST", translation+"/trial", `{"language":"fr"}`), 409, nil)
	decode(call("POST", translation+"/purge", ""), 428, nil)
	decode(call("POST", translation+"/purge", "", headerConfirmPurge, ai.ModuleID), 204, nil)
	resp = call("GET", translation, "")
	if raw, _ = io.ReadAll(resp.Body); strings.Contains(string(raw), `"has_value":true`) {
		t.Fatalf("a key survived the purge: %s", raw)
	}

	// Updates: settings on their own route, the switch refused where the
	// server cannot update itself.
	var st struct {
		Policy  string
		Feature modules.Feature
	}
	decode(call("GET", "/api/v1/admin/updates", ""), 200, &st)
	if st.Feature.ID != updates.ModuleID || st.Feature.State != "unavailable" {
		t.Fatalf("updates: %+v", st)
	}
	decode(call("PATCH", "/api/v1/admin/updates", `{"settings":{"policy":"auto","window_start":2}}`), 200, &st)
	got := map[string]any{}
	for _, s := range st.Feature.Settings {
		got[s.Key] = s.Value
	}
	if got["policy"] != "auto" || got["window_start"] != float64(2) {
		t.Fatalf("settings: %v", got)
	}
	decode(call("PATCH", "/api/v1/admin/updates", `{"settings":{"policy":"sometimes"}}`), 422, nil)
	decode(call("PATCH", "/api/v1/admin/updates", `{"enabled":true}`), 409, nil)

	// The active list for clients has no function of the server.
	var active []string
	decode(call("GET", "/api/v1/modules", ""), 200, &active)
	if len(active) != 0 {
		t.Fatalf("active: %v", active)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
