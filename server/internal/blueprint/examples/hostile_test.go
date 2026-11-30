package examples

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/blueprint"
)

const (
	hostileDir = "../../../../api/blueprints/hostile"
	schemaPath = "../../../../api/blueprints/graph.schema.json"
)

type hostileFile struct {
	Description string          `json:"description"`
	Code        string          `json:"code"`
	Schema      bool            `json:"schema,omitempty"`
	Graph       json.RawMessage `json:"graph"`
}

func loadSchema(t *testing.T) *schema {
	t.Helper()
	b, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		t.Fatal(err)
	}
	return &schema{root: root}
}

func same(got, want []byte) bool {
	return bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want)
}

// Each hostile graph is refused by the checks, with its reason; the structural
// ones by the schema too. Each example passes both.
func TestHostileGraphsAreRefused(t *testing.T) {
	sch := loadSchema(t)
	env, err := Env([]byte(HostileManifest))
	if err != nil {
		t.Fatal(err)
	}
	for name, h := range Hostiles {
		out, _ := json.MarshalIndent(hostileFile{Description: h.Description, Code: h.Code, Graph: h.Graph().JSON()}, "", "  ")
		out = append(out, '\n')
		path := filepath.Join(hostileDir, name+".json")
		if *update {
			if err := os.WriteFile(path, out, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := os.ReadFile(path); err != nil || !same(got, out) {
			t.Errorf("%s differs from the Go example: go test ./internal/blueprint/examples -update", path)
		}
	}
	files, _ := filepath.Glob(filepath.Join(hostileDir, "*.json"))
	if len(files) < len(Hostiles)+3 {
		t.Fatalf("%d hostile files", len(files))
	}
	for _, path := range files {
		name := strings.TrimSuffix(filepath.Base(path), ".json")
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var h hostileFile
		if err := json.Unmarshal(b, &h); err != nil || h.Code == "" || h.Description == "" {
			t.Fatalf("%s: %v", name, err)
		}
		var doc any
		_ = json.Unmarshal(h.Graph, &doc)
		schemaErr := sch.validate(doc)
		if h.Schema && schemaErr == nil {
			t.Errorf("%s: the schema accepts it", name)
		}
		g, err := blueprint.ParseBytes(h.Graph)
		if err == nil {
			_, err = blueprint.Check(g, env)
		}
		var be *blueprint.Error
		if !errors.As(err, &be) || be.Code != h.Code {
			t.Errorf("%s: %v, want %s", name, err, h.Code)
			continue
		}
		t.Logf("%s: %v (schema: %v)", name, err, schemaErr)
	}
	for name := range All {
		b, _ := os.ReadFile(filepath.Join(dir, name, "graph.json"))
		var doc any
		_ = json.Unmarshal(b, &doc)
		if err := sch.validate(doc); err != nil {
			t.Errorf("example %s: %v", name, err)
		}
	}
}

// The schema names every card of version 1, and only those.
func TestSchemaCards(t *testing.T) {
	sch := loadSchema(t)
	node := sch.root["$defs"].(map[string]any)["Node"].(map[string]any)
	enum := node["properties"].(map[string]any)["card"].(map[string]any)["enum"].([]any)
	if len(enum) != len(blueprint.Cards()) {
		t.Errorf("%d cards in the schema, %d in the engine", len(enum), len(blueprint.Cards()))
	}
	for _, k := range enum {
		if blueprint.CardOf(k.(string)) == nil {
			t.Errorf("%s in the schema", k)
		}
	}
}

// api/blueprints/cards.json is the catalogue the editor reads.
func TestCardsFile(t *testing.T) {
	out, err := json.MarshalIndent(map[string]any{"format": blueprint.Format, "cards": blueprint.Cards()}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	out = append(out, '\n')
	path := "../../../../api/blueprints/cards.json"
	if *update {
		if err := os.WriteFile(path, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := os.ReadFile(path); err != nil || !same(got, out) {
		t.Errorf("%s differs: go test ./internal/blueprint/examples -update", path)
	}
}
