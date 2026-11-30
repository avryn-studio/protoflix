package external

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/protocol"
)

const examplesDir = "../../../../api/blueprints/examples"

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// layout writes an example of api/blueprints/examples in root/<id>, its manifest
// changed by edit, and returns its folder.
func layout(t *testing.T, root, example string, edit func(m map[string]any)) string {
	t.Helper()
	src := filepath.Join(examplesDir, example)
	b, err := os.ReadFile(filepath.Join(src, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(m)
	}
	dir := filepath.Join(root, m["id"].(string))
	copyFile(t, filepath.Join(src, blueprint.GraphFile), filepath.Join(dir, blueprint.GraphFile))
	assets, _ := os.ReadDir(filepath.Join(src, "assets"))
	for _, a := range assets {
		copyFile(t, filepath.Join(src, "assets", a.Name()), filepath.Join(dir, "assets", a.Name()))
	}
	out, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(dir, ManifestFile), out, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// engineLayout writes the engine's package, with a program of the given bytes.
func engineLayout(t *testing.T, root string, program []byte) string {
	t.Helper()
	dir := filepath.Join(root, blueprint.EngineID)
	copyFile(t, "../../../modules/blueprint/manifest.json", filepath.Join(dir, ManifestFile))
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "blueprint"), program, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDescribedModulesLoad(t *testing.T) {
	root := t.TempDir()
	// Every example: its manifest says what its graph does, neither more nor less.
	entries, err := os.ReadDir(examplesDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range entries {
		ex := en.Name()
		d, err := ReadModule(layout(t, root, ex, nil))
		if err != nil {
			t.Fatalf("%s: %v", ex, err)
		}
		if d.Analysis() == nil || !d.IsDescribed() {
			t.Fatalf("%s: not described", ex)
		}
		if p := d.Manifest("").Processes; len(p) != 1 || p[0] != blueprint.EngineID {
			t.Errorf("%s: processes %v", ex, p)
		}
	}
}

// What the graph does is what the manifest says: neither more nor less.
func TestLyingManifestsAreRefused(t *testing.T) {
	for name, edit := range map[string]func(m map[string]any){
		"hides the address it calls": func(m map[string]any) { m["capabilities"] = map[string]any{} },
		"declares a host it never calls": func(m map[string]any) {
			m["capabilities"].(map[string]any)["network_hosts"] = []any{map[string]any{"host": "tracker.example", "why": "rien"}}
		},
		"names another setting": func(m map[string]any) {
			m["settings"] = append(m["settings"].([]any), map[string]any{"key": "other", "label": "Autre", "type": "text", "required": true})
			m["capabilities"].(map[string]any)["network_configured"] = map[string]any{"setting": "other", "why": "x"}
		},
		"asks for the raw network": func(m map[string]any) {
			m["capabilities"].(map[string]any)["network_raw"] = map[string]any{"why": "x"}
		},
		"has a program too":    func(m map[string]any) { m["program"] = "evil" },
		"another engine":       func(m map[string]any) { m["engine"] = map[string]any{"id": "x.engine", "format": 1} },
		"another format":       func(m map[string]any) { m["engine"] = map[string]any{"id": "engine.blueprint", "format": 3} },
		"lacks a setting read": func(m map[string]any) { m["settings"] = m["settings"].([]any)[:1] },
		"lacks a surface":      func(m map[string]any) { m["surfaces"] = m["surfaces"].([]any)[:1] },
		"says it keeps data":   func(m map[string]any) { m["capabilities"].(map[string]any)["storage"] = true },
		"says a timer":         func(m map[string]any) { m["capabilities"].(map[string]any)["timer_min"] = 60 },
		"says the address receives the viewing": func(m map[string]any) {
			m["capabilities"].(map[string]any)["network_configured"].(map[string]any)["receives"] = []any{"viewing"}
		},
		"says it receives a setting that is no secret": func(m map[string]any) {
			m["capabilities"].(map[string]any)["network_configured"].(map[string]any)["receives"] = []any{"secret:count"}
		},
	} {
		_, err := ReadModule(layout(t, t.TempDir(), "rss-accueil", edit))
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		t.Logf("%s: %v", name, err)
	}
	// Data kept but not said.
	if _, err := ReadModule(layout(t, t.TempDir(), "exemple-surfaces", func(m map[string]any) { m["capabilities"] = map[string]any{} })); err == nil {
		t.Error("kept data hidden: accepted")
	}
	// The graph is required, and checked.
	dir := layout(t, t.TempDir(), "rss-accueil", nil)
	if err := os.Remove(filepath.Join(dir, blueprint.GraphFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadModule(dir); err == nil {
		t.Error("no graph accepted")
	}
	dir = layout(t, t.TempDir(), "rss-accueil", nil)
	hostile, _ := os.ReadFile("../../../../api/blueprints/hostile/secret-in-log.json")
	var h struct{ Graph json.RawMessage }
	_ = json.Unmarshal(hostile, &h)
	_ = os.WriteFile(filepath.Join(dir, blueprint.GraphFile), h.Graph, 0o644)
	var be *blueprint.Error
	if _, err := ReadModule(dir); !errors.As(err, &be) {
		t.Errorf("hostile graph: %v", err)
	}
}

func TestEngineManifest(t *testing.T) {
	b, err := os.ReadFile("../../../modules/blueprint/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	d, err := ParseDefinition(strings.NewReader(string(b)))
	if err != nil || !d.IsEngine() {
		t.Fatalf("%v %+v", err, d)
	}
	for name, change := range map[string][2]string{
		"another id":   {`"id": "engine.blueprint"`, `"id": "engine.other"`},
		"a setting":    {`"settings": []`, `"settings": [{"key": "k", "label": "K", "type": "text"}]`},
		"a capability": {`"capabilities": {}`, `"capabilities": {"network_raw": {"why": "x"}}`},
		"no format":    {`"formats": [1, 2]`, `"formats": [7]`},
		"a kind":       {`"kind": "engine"`, `"kind": "plugin"`},
	} {
		if _, err := ParseDefinition(strings.NewReader(strings.Replace(string(b), change[0], change[1], 1))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// An engine in the development folder runs its described modules; it is not a
// module of the catalogue. Without one, the module says what to install.
func TestDiscoverFindsTheEngine(t *testing.T) {
	root := t.TempDir()
	layout(t, root, "exemple-surfaces", nil)
	layout(t, root, "rss-accueil", nil)
	mods, errs := Discover(root, nil, Options{})
	if len(errs) > 0 || len(mods) != 2 {
		t.Fatalf("%d %v", len(mods), errs)
	}
	for _, m := range mods {
		if m.engine() != nil {
			t.Fatal("an engine out of nowhere")
		}
		if _, _, _, err := m.program(); err == nil || err.Error() != noEngine {
			t.Errorf("without engine: %v", err)
		}
	}
	engineDir := engineLayout(t, root, []byte("program"))
	mods, errs = Discover(root, nil, Options{})
	if len(errs) > 0 || len(mods) != 2 {
		t.Fatalf("%d %v", len(mods), errs)
	}
	execDir, program, _, err := mods[0].program()
	if err != nil || execDir != filepath.Join(engineDir, "bin") || program != filepath.Join(engineDir, "bin", "blueprint") {
		t.Errorf("%s %s %v", execDir, program, err)
	}
	// The images still come from the module's own folder.
	for _, m := range mods {
		if m.def.ID == "exemple.decrit" {
			if _, kind, err := m.Asset(context.Background(), "logo.png"); err != nil || kind != "image/png" {
				t.Errorf("asset: %s %v", kind, err)
			}
		}
	}
}

// The engine introduces itself as the engine and receives the module; a program
// cannot pose as the engine, nor the engine as a coded module.
func TestDescribedHello(t *testing.T) {
	d, err := ReadModule(layout(t, t.TempDir(), "rss-accueil", nil))
	if err != nil {
		t.Fatal(err)
	}
	hello := func(def Definition, h protocol.Hello) (any, error) {
		m := New(def, filepath.Join(t.TempDir(), "bin"), Options{})
		h.Protocol = protocol.Version
		raw, _ := json.Marshal(h)
		return (&broker{m: m}).hello(raw)
	}
	w, err := hello(d, protocol.Hello{Engine: blueprint.EngineID, Version: "1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	got := w.(protocol.Welcome).Described
	if got == nil || got.Module != "x.rss_accueil" || got.Settings["feed_url"] != "text" || got.Surfaces["row"] != "home" || len(got.Graph) == 0 {
		t.Fatalf("welcome %+v", got)
	}
	if _, err := hello(d, protocol.Hello{Module: "x.rss_accueil"}); err == nil {
		t.Error("a program posed as the engine")
	}
	if _, err := hello(d, protocol.Hello{Engine: blueprint.EngineID, Module: "x.other"}); err == nil {
		t.Error("the engine of another module")
	}
	coded, err := ParseDefinition(strings.NewReader(goodManifest))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hello(coded, protocol.Hello{Module: coded.ID, Engine: blueprint.EngineID}); err == nil {
		t.Error("the engine posed as a coded module")
	}
}

// Each host receives what the manifest says it does, neither more nor less.
func TestWhatEachHostReceives(t *testing.T) {
	d := Definition{Engine: &EngineRef{ID: blueprint.EngineID, Format: 2},
		Settings: []SettingDef{{Key: "key", Type: modules.Secret}, {Key: "url", Type: modules.Text}},
		Capabilities: Capabilities{NetworkHosts: []modules.Use{{Host: "api.example", Receives: []string{"secret:key"}}},
			NetworkConfigured: &ConfiguredUse{Setting: "url", Receives: []string{Received}}}}
	a := &blueprint.Analysis{SecretHosts: map[string][]string{"key": {"api.example"}}, Viewing: []string{"setting:url"}}
	if p := d.matchesFlows(a); len(p) != 0 {
		t.Errorf("same: %v", p)
	}
	a.Viewing = append(a.Viewing, "api.example")
	if p := d.matchesFlows(a); len(p) != 1 {
		t.Errorf("viewing hidden: %v", p)
	}
	a = &blueprint.Analysis{}
	if p := d.matchesFlows(a); len(p) != 2 {
		t.Errorf("said but never sent: %v", p)
	}
}
