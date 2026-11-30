package studio

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"protoflix/server/internal/blueprint/examples"
)

// Example names an example an author may start from.
type Example struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Cards       int    `json:"cards"`
	// Screen is its first drawn screen, and Placement where it shows: what the
	// editor draws small to say what the module looks like.
	Screen    json.RawMessage `json:"screen,omitempty"`
	Placement string          `json:"placement,omitempty"`
}

// FirstScreen finds a module's first drawn screen, in the order of its manifest.
func FirstScreen(manifest, graph []byte) (json.RawMessage, string) {
	var m struct {
		Surfaces []struct{ Name, Placement string } `json:"surfaces"`
	}
	var g struct {
		Screens map[string]json.RawMessage `json:"screens"`
	}
	_ = json.Unmarshal(manifest, &m)
	_ = json.Unmarshal(graph, &g)
	for _, sf := range m.Surfaces {
		if sc, ok := g.Screens[sf.Name]; ok {
			return sc, sf.Placement
		}
	}
	return nil, ""
}

// Examples lists them, with the name and description of their manifest.
func Examples() []Example {
	var out []Example
	for _, key := range examples.StarterKeys() {
		manifest, graph, _, ok := examples.Starter(key)
		if !ok {
			continue
		}
		var m struct{ Name, Description string }
		_ = json.Unmarshal(manifest, &m)
		screen, placement := FirstScreen(manifest, graph)
		out = append(out, Example{Key: key, Name: m.Name, Description: m.Description, Cards: CountCards(graph), Screen: screen, Placement: placement})
	}
	return out
}

// CountCards counts a graph's cards, its functions' included.
func CountCards(graph []byte) int {
	var g struct {
		Nodes     []json.RawMessage `json:"nodes"`
		Functions []struct {
			Nodes []json.RawMessage `json:"nodes"`
		} `json:"functions"`
	}
	_ = json.Unmarshal(graph, &g)
	n := len(g.Nodes)
	for _, f := range g.Functions {
		n += len(f.Nodes)
	}
	return n
}

// ReadModuleFiles reads what a draft needs of a module's folder: its manifest,
// its graph, and its images by file name.
func ReadModuleFiles(dir string) (manifest, graph []byte, assets map[string][]byte, err error) {
	if manifest, err = os.ReadFile(filepath.Join(dir, "manifest.json")); err != nil {
		return nil, nil, nil, err
	}
	if graph, err = os.ReadFile(filepath.Join(dir, "graph.json")); err != nil {
		return nil, nil, nil, err
	}
	assets = map[string][]byte{}
	entries, _ := os.ReadDir(filepath.Join(dir, "assets"))
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(dir, "assets", e.Name())); err == nil {
			assets[e.Name()] = b
		}
	}
	return manifest, graph, assets, nil
}

// Start makes a new draft from an example: its graph and images, its manifest
// under the new id and name. An existing draft of that id is not replaced.
func (s *Studio) Start(id, name, key string) (Draft, error) {
	manifest, graph, assets, ok := examples.Starter(key)
	if !ok {
		return Draft{}, invalid("no such example")
	}
	return s.StartFrom(id, name, manifest, graph, assets)
}

// StartFrom makes a new draft from a module's files: an example, or a module
// installed here that was made without code.
func (s *Studio) StartFrom(id, name string, manifest, graph []byte, assets map[string][]byte) (Draft, error) {
	if _, err := s.Get(id); err == nil {
		return Draft{}, &Error{Code: "exists", Message: "a draft already has this id", Status: 409}
	}
	var m map[string]any
	if err := json.Unmarshal(manifest, &m); err != nil {
		return Draft{}, err
	}
	m["id"] = id
	if name = strings.TrimSpace(name); name != "" {
		m["name"] = name
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return Draft{}, err
	}
	d, err := s.Put(Draft{ID: id, Manifest: b, Graph: graph})
	if err != nil {
		return Draft{}, err
	}
	for file, data := range assets {
		if err := s.PutAsset(id, file, bytes.NewReader(data)); err != nil {
			return Draft{}, err
		}
	}
	return d, nil
}
