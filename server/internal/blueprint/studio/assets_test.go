package studio

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/blueprint/examples"
	"protoflix/server/internal/modules/repo"
)

// A draft's images: checked by their bytes, known to the check, shown in the
// preview at the draft's own path, and packaged with the module.
func TestDraftImagesAndPreview(t *testing.T) {
	s := New(t.TempDir())
	ex := "../../../../api/blueprints/examples/exemple-surfaces"
	manifest, err := os.ReadFile(filepath.Join(ex, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	manifest = bytes.Replace(manifest, []byte(`"exemple.decrit"`), []byte(`"x.demo"`), 1)
	graph := examples.Surfaces().JSON()
	if err := s.PutAsset("x.demo", "logo.png", strings.NewReader("x")); err == nil {
		t.Error("an image for a draft that does not exist")
	}
	if _, err := s.Put(Draft{ID: "x.demo", Manifest: manifest, Graph: graph}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutAsset("x.demo", "logo.png", strings.NewReader("<svg onload=alert(1)>")); err == nil {
		t.Error("a text taken as an image")
	}
	if err := s.PutAsset("x.demo", "../x.png", strings.NewReader("x")); err == nil {
		t.Error("a path taken as a name")
	}
	// Without its images, the graph names one it does not have.
	if r := Check(manifest, graph, s.FilesDir("x.demo")); r.Error == nil || !strings.Contains(r.Error.Message, "image") {
		t.Fatalf("missing images: %+v", r.Error)
	}
	for _, name := range []string{"logo.png", "note.png"} {
		b, err := os.ReadFile(filepath.Join(ex, "assets", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.PutAsset("x.demo", name, bytes.NewReader(b)); err != nil {
			t.Fatal(err)
		}
	}
	if list, _ := s.Assets("x.demo"); len(list) != 2 {
		t.Fatalf("assets %v", list)
	}
	if r := Check(manifest, graph, s.FilesDir("x.demo")); r.Error != nil {
		t.Fatal(r.Error)
	}
	res, err := Trial(context.Background(), TrialRequest{Manifest: manifest, Graph: graph, Event: "surface_render", Surface: "page"},
		s.TrialDir("x.demo"), Files{Dir: s.FilesDir("x.demo"), AssetURL: func(n string) string { return "/drafts/x.demo/assets/" + n }})
	if err != nil || res.Error != "" || res.PreviewError != "" {
		t.Fatalf("%v %+v", err, res)
	}
	if p := mustJSON(res.Preview); !strings.Contains(p, `"url":"/drafts/x.demo/assets/logo.png"`) || strings.Contains(p, `"asset"`) {
		t.Errorf("preview %s", p)
	}
	var buf bytes.Buffer
	if err := Package(manifest, graph, s.FilesDir("x.demo"), &buf); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := repo.Unpack(bytes.NewReader(buf.Bytes()), dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "assets", "note.png")); err != nil {
		t.Error(err)
	}
	if err := s.Delete("x.demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.FilesDir("x.demo")); !os.IsNotExist(err) {
		t.Error("images left after the draft")
	}
}
