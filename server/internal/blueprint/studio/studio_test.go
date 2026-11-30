package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/blueprint/build"
	"protoflix/server/internal/blueprint/examples"
	"protoflix/server/internal/modules/repo"
)

func rssManifest(t *testing.T, id string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../../../api/blueprints/examples/rss-accueil/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Replace(b, []byte(`"x.rss_accueil"`), []byte(`"`+id+`"`), 1)
}

func TestDrafts(t *testing.T) {
	s := New(t.TempDir())
	if _, err := s.Put(Draft{ID: "official.id", Manifest: json.RawMessage(`{}`), Graph: json.RawMessage(`{}`)}); err == nil {
		t.Error("an id without x.")
	}
	if _, err := s.Put(Draft{ID: "x.a", Manifest: json.RawMessage(`{`), Graph: json.RawMessage(`{}`)}); err == nil {
		t.Error("not JSON")
	}
	if _, err := s.Put(Draft{ID: "x.rss", Manifest: rssManifest(t, "x.rss"), Graph: examples.RSS().JSON()}); err != nil {
		t.Fatal(err)
	}
	list, err := s.List()
	if err != nil || len(list) != 1 || list[0].Name != "Flux RSS à l'accueil" {
		t.Fatalf("%v %v", list, err)
	}
	if d, err := s.Get("x.rss"); err != nil || len(d.Graph) == 0 {
		t.Fatal(err)
	}
	if _, err := s.Get("../x"); err != ErrNotFound {
		t.Error(err)
	}
	if err := s.Delete("x.rss"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("x.rss"); err != ErrNotFound {
		t.Error(err)
	}
}

func TestCheckShowsPinsAndProblems(t *testing.T) {
	r := Check(rssManifest(t, "x.rss"), examples.RSS().JSON(), "")
	if r.Error != nil || r.ManifestError != "" || r.CapabilitiesError != "" || r.Analysis.ConfiguredSetting != "feed_url" {
		t.Fatalf("%+v", r)
	}
	if pins := r.Nodes["fetch_feed"]["get"]; len(pins.Inputs) != 2 || pins.Inputs[0].Name != "header_1" || pins.Inputs[1].Name != "address" || !pins.Exec {
		t.Errorf("request pins %+v", pins)
	}
	// A graph being written: a card without its link still has its pins, and the
	// problem points to it.
	b := build.New()
	b.N("ev", "event.surface_render", build.M{"surface": "row"}, nil)
	b.N("txt", "ui.text", nil, nil)
	b.N("get", "http.request", build.M{"method": "GET", "url": "https://api.example.org/{q}"}, nil)
	r = Check(rssManifest(t, "x.rss"), b.JSON(), "")
	if r.Error == nil || r.Nodes[""]["get"].Inputs[0].Name != "q" || r.Nodes[""]["txt"].Outputs[0].Name != "blocks" {
		t.Fatalf("%+v", r)
	}
	// A card without inputs gives an empty list, never null: the editor reads lists.
	b2, _ := json.Marshal(r.Nodes[""]["ev"])
	if !strings.Contains(string(b2), `"inputs":[]`) {
		t.Errorf("event pins %s", b2)
	}
	// The manifest that does not say what the graph does.
	r = Check(bytes.Replace(rssManifest(t, "x.rss"), []byte(`"network_configured"`), []byte(`"network_configured_not"`), 1), examples.RSS().JSON(), "")
	if r.ManifestError == "" {
		t.Error("an unknown capability passed")
	}
}

func TestTrialShowsEveryCard(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<rss><channel><title>T</title><item><title>Un</title><guid>1</guid></item></channel></rss>`)
	}))
	defer srv.Close()
	req := TrialRequest{Manifest: rssManifest(t, "x.rss"), Graph: examples.RSS().JSON(), Event: "surface_render", Surface: "row",
		Settings: map[string]any{"feed_url": srv.URL + "/feed?token=abc", "count": 5.0}}
	res, err := Trial(context.Background(), req, t.TempDir(), Files{})
	if err != nil || res.Error != "" {
		t.Fatalf("%v %+v", err, res)
	}
	if !strings.Contains(mustJSON(res.Result), `"title":"Un"`) {
		t.Errorf("result %s", mustJSON(res.Result))
	}
	seen := map[string]bool{}
	for _, s := range res.Steps {
		seen[s.Node] = true
	}
	for _, n := range []string{"get", "feed", "rec", "keep", "ret_row"} {
		if !seen[n] {
			t.Errorf("no step for %s", n)
		}
	}
	if len(res.Requests) != 1 || res.Requests[0].Status != 200 || strings.Contains(mustJSON(res.Requests), "token=abc") {
		t.Errorf("requests %+v", res.Requests)
	}
	// Another address than the one set is refused, and the trial says so.
	req.Settings["feed_url"] = "http://127.0.0.1:1/x"
	req.Event = "check"
	res, err = Trial(context.Background(), req, t.TempDir(), Files{})
	if err != nil || !strings.Contains(mustJSON(res.Result), `"state":"error"`) {
		t.Errorf("%v %s", err, mustJSON(res))
	}
	// A graph that does not pass is not run: the trial says where it fails.
	b := build.New()
	b.N("ev", "event.surface_render", build.M{"surface": "row"}, nil)
	res, err = Trial(context.Background(), TrialRequest{Manifest: rssManifest(t, "x.rss"), Graph: b.JSON(), Event: "surface_render", Surface: "row"}, t.TempDir(), Files{})
	if err != nil || res.Check == nil {
		t.Errorf("%v %+v", err, res)
	}
}

func TestSecretsAreNotShown(t *testing.T) {
	manifest := []byte(`{"protocol":1,"id":"x.s","version":"1","name":"S","category":"metadata","support":"experimental","requires":[],
	  "engine":{"id":"engine.blueprint","format":1},"capabilities":{},"settings":[{"key":"k","label":"K","type":"secret"}],
	  "surfaces":[{"name":"page","placement":"nav","clients":{"web":true},"audience":"admins","refresh_s":0,"label":{"fr":"P","en":"P"},"icon":"list"}]}`)
	b := build.New()
	b.N("ev", "event.surface_render", build.M{"surface": "page"}, nil)
	b.N("k", "settings.get", build.M{"key": "k"}, nil)
	b.N("s", "secret.format", build.M{"template": "Bearer {k}"}, build.M{"k": "←k.value"})
	b.N("txt", "ui.text", nil, build.M{"text": "x"})
	b.N("ret", "return.page", nil, build.M{"blocks": "←txt.blocks"})
	b.Then("ev", "ret")
	res, err := Trial(context.Background(), TrialRequest{Manifest: manifest, Graph: b.JSON(), Event: "surface_render", Surface: "page",
		Settings: map[string]any{"k": "hunter2"}}, t.TempDir(), Files{})
	if err != nil || res.Error != "" {
		t.Fatalf("%v %+v", err, res)
	}
	if strings.Contains(mustJSON(res), "hunter2") {
		t.Error("the secret is in the trial")
	}
}

func TestPackageInstallsAsAFile(t *testing.T) {
	var buf bytes.Buffer
	if err := Package(rssManifest(t, "x.rss"), examples.RSS().JSON(), "", &buf); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := repo.Unpack(bytes.NewReader(buf.Bytes()), dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "graph.json")); err != nil {
		t.Fatal(err)
	}
	if err := Package(rssManifest(t, "rss.official"), examples.RSS().JSON(), "", &buf); err == nil {
		t.Error("an official id packaged")
	}
	lying := bytes.Replace(rssManifest(t, "x.rss"), []byte(`"network_configured": { "setting": "feed_url", "why": "lire le flux que vous choisissez" }`), nil, 1)
	if err := Package(lying, examples.RSS().JSON(), "", &buf); err == nil {
		t.Error("a lying manifest packaged")
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestStartFromAnExample(t *testing.T) {
	s := New(t.TempDir())
	list := Examples()
	if len(list) < 2 || list[0].Name == "" || list[0].Cards == 0 {
		t.Fatalf("examples %+v", list)
	}
	d, err := s.Start("x.mine", "Mon module", "exemple-surfaces")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(d.Manifest), `"x.mine"`) || !strings.Contains(string(d.Manifest), "Mon module") {
		t.Errorf("manifest %s", d.Manifest)
	}
	if a, _ := s.Assets("x.mine"); len(a) != 2 {
		t.Errorf("images %v", a)
	}
	if r := Check(d.Manifest, d.Graph, s.FilesDir("x.mine")); r.Error != nil || r.ManifestError != "" {
		t.Errorf("the example does not pass once started: %+v %s", r.Error, r.ManifestError)
	}
	if _, err := s.Start("x.mine", "", "rss-accueil"); err == nil {
		t.Error("a draft replaced")
	}
	if _, err := s.Start("x.other", "", "nope"); err == nil {
		t.Error("an unknown example")
	}
}

// A module's folder (an installed module made without code) starts a draft, its
// images with it, under the draft's id; the folder is not changed.
func TestStartFromAModuleFolder(t *testing.T) {
	dir := "../../../../api/blueprints/examples/exemple-surfaces"
	manifest, graph, assets, err := ReadModuleFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(assets) != 2 || CountCards(graph) < 50 {
		t.Fatalf("assets %d, cards %d", len(assets), CountCards(graph))
	}
	s := New(t.TempDir())
	d, err := s.StartFrom("x.copie", "Ma copie", manifest, graph, assets)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(d.Manifest), `"x.copie"`) || !strings.Contains(string(d.Manifest), `"Ma copie"`) {
		t.Errorf("manifest %s", d.Manifest)
	}
	if got, _ := s.Assets("x.copie"); len(got) != 2 {
		t.Errorf("images %v", got)
	}
	if _, err := s.StartFrom("x.copie", "", manifest, graph, assets); err == nil {
		t.Error("a draft was replaced")
	}
}
