package store

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/modules/external"
	"protoflix/server/internal/modules/repo"
)

const examples = "../../../../api/blueprints/examples"

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), b, info.Mode().Perm())
	})
	if err != nil {
		t.Fatal(err)
	}
}

// describedDir lays out an example under another id, its manifest changed by edit.
func describedDir(t *testing.T, example, id string, edit func(m map[string]any)) (string, external.Definition) {
	t.Helper()
	dir := t.TempDir()
	copyTree(t, filepath.Join(examples, example), dir)
	b, _ := os.ReadFile(filepath.Join(dir, repo.ManifestName))
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	m["id"] = id
	if edit != nil {
		edit(m)
	}
	b, _ = json.Marshal(m)
	if err := os.WriteFile(filepath.Join(dir, repo.ManifestName), b, 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := external.ParseDefinition(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return dir, d
}

// engineDir lays out the engine's package with a program.
func engineDir(t *testing.T, program string) (string, external.Definition) {
	t.Helper()
	dir := t.TempDir()
	b, err := os.ReadFile("../../../modules/blueprint/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, repo.ManifestName), b, 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "bin"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "bin", "blueprint"), []byte(program), 0o755); err != nil {
		t.Fatal(err)
	}
	d, err := external.ParseDefinition(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return dir, d
}

// publishDir signs and publishes a folder as it is.
func (w *world) publishDir(dir string, d external.Definition, seq uint64) {
	w.t.Helper()
	var buf bytes.Buffer
	if err := repo.Pack(dir, &buf); err != nil {
		w.t.Fatal(err)
	}
	f := filepath.Join(w.t.TempDir(), "a.tar.gz")
	_ = os.WriteFile(f, buf.Bytes(), 0o600)
	sha, size, err := repo.FileDigest(f)
	if err != nil {
		w.t.Fatal(err)
	}
	tree, err := repo.TreeDigest(dir)
	if err != nil {
		w.t.Fatal(err)
	}
	def, _ := os.ReadFile(filepath.Join(dir, repo.ManifestName))
	rel, err := repo.SignRelease(repo.Release{ID: d.ID, Sequence: seq, Version: d.Version, Definition: def,
		Platforms: map[string]repo.Artifact{testPlatform: {Size: size, SHA256: sha, Tree: tree}}}, w.release)
	if err != nil {
		w.t.Fatal(err)
	}
	w.mu.Lock()
	w.files[repo.ArchivePath(d.ID, seq, testPlatform)] = buf.Bytes()
	w.releases[d.ID] = rel
	w.seqs[d.ID] = seq
	w.mu.Unlock()
	w.signIndex(1 << 40)
}

// A described module comes from the signed repository with its graph and images;
// the engine is installed apart, from the official repository only, and found at
// each start. A manifest that hides what its graph does is refused.
func TestDescribedModuleFromTheRepository(t *testing.T) {
	w := newWorld(t)
	dir, d := describedDir(t, "rss-accueil", "demo.rss", nil)
	w.publishDir(dir, d, 1)
	w.check()
	if err := w.install(d); err != nil {
		t.Fatal(err)
	}
	r := w.store.running["demo.rss"].(*fakeRunner)
	if r.def.Analysis() == nil || r.def.Analysis().ConfiguredSetting != "feed_url" {
		t.Fatalf("graph not read: %+v", r.def)
	}
	if r.opts.Engines == nil || r.opts.Engines(blueprint.EngineID, 1) != nil {
		t.Fatal("an engine before one is installed")
	}
	installed := filepath.Join(w.dataDir, "modules", "demo.rss", w.store.st.Install["demo.rss"].Current.Dir)
	for _, f := range []string{"graph.json", "manifest.json"} {
		if info, err := os.Stat(filepath.Join(installed, f)); err != nil || info.Mode().Perm()&0o111 != 0 {
			t.Errorf("%s: %v", f, err)
		}
	}

	edir, ed := engineDir(t, "engine program")
	w.publishDir(edir, ed, 1)
	w.check()
	if err := w.install(ed); err != nil {
		t.Fatal(err)
	}
	e := r.opts.Engines(blueprint.EngineID, 1)
	if e == nil || e.Program != "blueprint" || e.Verify() != nil {
		t.Fatalf("engine %+v", e)
	}
	if b, err := os.ReadFile(filepath.Join(e.ExecDir, e.Program)); err != nil || string(b) != "engine program" {
		t.Fatalf("engine files: %v", err)
	}
	// Changed on disk, the engine no longer starts anything.
	if err := os.WriteFile(filepath.Join(e.ExecDir, e.Program), []byte("other"), 0o755); err != nil {
		t.Fatal(err)
	}
	if e.Verify() == nil {
		t.Error("a changed engine passed its check")
	}
	if r.opts.Engines(blueprint.EngineID, 3) != nil {
		t.Error("an engine for a format it does not read")
	}

	// A manifest that hides the address its graph calls is refused at installation.
	lying, ld := describedDir(t, "rss-accueil", "demo.liar", func(m map[string]any) { m["capabilities"] = map[string]any{} })
	w.publishDir(lying, ld, 1)
	w.check()
	if err := w.install(ld); err == nil {
		t.Fatal("a lying manifest was installed")
	} else {
		t.Log(err)
	}
	if w.cat.Has("demo.liar") {
		t.Error("in the catalogue")
	}
	if err := w.store.Install(context.Background(), OfficialID, "demo.liar", 1, capabilityDigest(ld), false); err == nil {
		t.Error("installed on a second try")
	}
}
