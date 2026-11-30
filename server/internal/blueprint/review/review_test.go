package review

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/modules/repo"
)

const examples = "../../../../api/blueprints/examples"

// copyExample lays out an example under another id, with its manifest changed.
func copyExample(t *testing.T, name, id string, change func(string) string) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(examples, name)
	m, err := os.ReadFile(filepath.Join(src, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	// The first "id" of the manifest is the module's.
	s := string(m)
	i := strings.Index(s, `"id": "`) + len(`"id": "`)
	j := strings.Index(s[i:], `"`)
	s = s[:i] + id + s[i+j:]
	if change != nil {
		s = change(s)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	g, _ := os.ReadFile(filepath.Join(src, "graph.json"))
	_ = os.WriteFile(filepath.Join(dir, "graph.json"), g, 0o644)
	if assets, err := os.ReadDir(filepath.Join(src, "assets")); err == nil {
		_ = os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
		for _, a := range assets {
			b, _ := os.ReadFile(filepath.Join(src, "assets", a.Name()))
			_ = os.WriteFile(filepath.Join(dir, "assets", a.Name()), b, 0o644)
		}
	}
	return dir
}

func pack(t *testing.T, dir string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := repo.Pack(dir, &buf); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "m.pfmod")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func levels(r *Report) map[string]string {
	out := map[string]string{}
	for _, f := range r.Findings {
		out[f.Rule] = f.Level
	}
	return out
}

func TestExamplesPass(t *testing.T) {
	ctx := context.Background()
	r, err := File(ctx, pack(t, copyExample(t, "exemple-surfaces", "x.demo", nil)), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Passed || r.Sheet == nil {
		t.Fatalf("%+v", r.Findings)
	}
	for _, tr := range r.Sheet.Trials {
		if !tr.Shown {
			t.Errorf("surface %s not shown: %s", tr.Surface, tr.Error)
		}
	}
	if len(r.Sheet.Outline) < 10 || len(r.Sheet.Images) != 2 {
		t.Errorf("outline %d, images %d", len(r.Sheet.Outline), len(r.Sheet.Images))
	}

	r, err = File(ctx, pack(t, copyExample(t, "rss-accueil", "x.rss", nil)), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Passed || levels(r)["network"] != Info {
		t.Fatalf("%+v", r.Findings)
	}
	// Offline, the feed cannot be read: the row says so, which is not a fault.
	for _, tr := range r.Sheet.Trials {
		if tr.Surface == "row" && (tr.Shown == false && !tr.Offline) {
			t.Errorf("row trial %+v", tr)
		}
	}
	var md bytes.Buffer
	if err := Markdown(r, &md); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Vérification automatique : passée", "l'adresse que l'administrateur saisit", "`feed_url`", "Requête HTTP : GET l'adresse du réglage feed_url"} {
		if !strings.Contains(md.String(), want) {
			t.Errorf("sheet lacks %q:\n%s", want, md.String())
		}
	}
}

func TestWhatTheReviewRefuses(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		dir  func() string
		rule string
	}{
		"an official id": {func() string { return copyExample(t, "rss-accueil", "rss.official", nil) }, "id"},
		"a program": {func() string {
			d := copyExample(t, "rss-accueil", "x.rss", nil)
			_ = os.MkdirAll(filepath.Join(d, "bin"), 0o755)
			_ = os.WriteFile(filepath.Join(d, "bin", "evil"), []byte("#!/bin/sh"), 0o755)
			return d
		}, "program"},
		"a lying manifest": {func() string {
			return copyExample(t, "rss-accueil", "x.rss", func(s string) string {
				return strings.Replace(s, `"network_configured": { "setting": "feed_url", "why": "lire le flux que vous choisissez" }`, ``, 1)
			})
		}, "graph.manifest"},
		"a fake image": {func() string {
			d := copyExample(t, "exemple-surfaces", "x.demo", nil)
			_ = os.WriteFile(filepath.Join(d, "assets", "fake.png"), []byte("<svg onload=alert(1)>"), 0o644)
			return d
		}, "images"},
	} {
		r, err := File(ctx, pack(t, c.dir()), Options{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if r.Passed || levels(r)[c.rule] != Block {
			t.Errorf("%s: %+v", name, r.Findings)
		}
	}
	// Not a module file at all.
	path := filepath.Join(t.TempDir(), "x.pfmod")
	_ = os.WriteFile(path, []byte("not gzip"), 0o600)
	if r, err := File(ctx, path, Options{}); err != nil || r.Passed {
		t.Errorf("%v %+v", err, r)
	}
}

func TestAcquisitionModulesAskTheReviewer(t *testing.T) {
	d := copyExample(t, "rss-accueil", "x.rss", func(s string) string {
		return strings.Replace(s, `"category": "metadata"`, `"category": "acquisition"`, 1)
	})
	r, err := Dir(context.Background(), d, Options{})
	if err != nil || !r.Passed || levels(r)["content"] != Warn {
		t.Fatalf("%v %+v", err, r)
	}
}
