package examples

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "write api/blueprints/examples from the Go examples")

const dir = "../../../../api/blueprints/examples"

// The files are what the Go examples give, and they pass the checks.
func TestExamples(t *testing.T) {
	for name, f := range All {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name, "graph.json")
			want := f().JSON()
			if *update {
				if err := os.WriteFile(path, want, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
				t.Fatalf("%s differs from the Go example: go test ./internal/blueprint/examples -update", path)
			}
			manifest, err := os.ReadFile(filepath.Join(dir, name, "manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			p, err := Program(manifest, f())
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%d cards, %+v", p.Analysis.Nodes, p.Analysis)
		})
	}
}
