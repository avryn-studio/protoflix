package examples

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The examples the server carries are those of api/blueprints/examples, byte for byte.
func TestStartersMatchTheRepository(t *testing.T) {
	for _, key := range StarterKeys() {
		manifest, graph, assets, ok := Starter(key)
		if !ok {
			t.Fatalf("%s: missing", key)
		}
		dir := filepath.Join("../../../../api/blueprints/examples", key)
		want, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil || !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), bytes.ReplaceAll(manifest, []byte("\r\n"), []byte("\n"))) {
			t.Errorf("%s: the manifest differs from %s (copy it into starters/)", key, dir)
		}
		if g, _ := os.ReadFile(filepath.Join(dir, "graph.json")); !bytes.Equal(bytes.ReplaceAll(g, []byte("\r\n"), []byte("\n")), graph) {
			t.Errorf("%s: the graph differs", key)
		}
		files, _ := os.ReadDir(filepath.Join(dir, "assets"))
		if len(files) != len(assets) {
			t.Errorf("%s: %d images here, %d there", key, len(assets), len(files))
		}
		for _, f := range files {
			b, _ := os.ReadFile(filepath.Join(dir, "assets", f.Name()))
			if !bytes.Equal(b, assets[f.Name()]) {
				t.Errorf("%s: image %s differs", key, f.Name())
			}
		}
	}
	if _, _, _, ok := Starter("nope"); ok {
		t.Error("an unknown example")
	}
}
