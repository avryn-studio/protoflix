package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/modules/repo"
)

// packExample makes a module file of the RSS example, with the id given.
func packExample(t *testing.T, id string) string {
	t.Helper()
	src := "../../../api/blueprints/examples/rss-accueil"
	dir := t.TempDir()
	m, err := os.ReadFile(filepath.Join(src, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(strings.Replace(string(m), `"x.rss_accueil"`, `"`+id+`"`, 1)), 0o644)
	g, _ := os.ReadFile(filepath.Join(src, "graph.json"))
	_ = os.WriteFile(filepath.Join(dir, "graph.json"), g, 0o644)
	var buf bytes.Buffer
	if err := repo.Pack(dir, &buf); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "m.pfmod")
	_ = os.WriteFile(path, buf.Bytes(), 0o600)
	return path
}

func TestReview(t *testing.T) {
	sheet := filepath.Join(t.TempDir(), "sheet.md")
	var out bytes.Buffer
	if err := run([]string{"review", "-sheet", sheet, packExample(t, "x.rss")}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "x.rss 1.0.0: passed") {
		t.Errorf("%s", out.String())
	}
	if b, err := os.ReadFile(sheet); err != nil || !strings.Contains(string(b), "# Relecture : Flux RSS") {
		t.Errorf("sheet: %v %.200s", err, b)
	}
	out.Reset()
	if err := run([]string{"review", packExample(t, "rss.official")}, &out); err == nil || !strings.Contains(out.String(), "block") {
		t.Errorf("an official id passed: %s", out.String())
	}
}
