package external

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/surfaces"
)

const surfacesManifest = `{
  "protocol": 1, "id": "test.good", "version": "1.0.0", "name": "Test", "description": "d",
  "category": "metadata", "support": "experimental", "program": "testmod",
  "surfaces": [
    {"name": "queue", "placement": "nav", "clients": {"tv": false, "web": true}, "audience": "downloads_allowed",
     "refresh_s": 5, "label": {"fr": "File", "en": "Queue"}, "icon": "download"},
    {"name": "note", "placement": "title", "clients": {"tv": true}, "audience": "everyone",
     "refresh_s": 0, "label": {"fr": "Note", "en": "Note"}, "icon": "star", "since": 1}
  ]
}`

func TestSurfacesInTheManifest(t *testing.T) {
	d, err := ParseDefinition(strings.NewReader(surfacesManifest))
	if err != nil {
		t.Fatal(err)
	}
	decl := New(d, t.TempDir(), Options{}).Surfaces()
	if len(decl) != 2 || decl[0].Module != "test.good" || decl[0].Clients["tv"] || !decl[0].Clients["web"] || decl[0].Since != 1 ||
		decl[1].Label["en"] != "Note" || decl[0].RefreshS != 5 {
		t.Fatalf("%+v", decl)
	}
	for name, bad := range map[string][2]string{
		"unknown field":     {`"icon": "star"`, `"icon": "star", "html": "<b>"`},
		"bad name":          {`"name": "queue"`, `"name": "Queue!"`},
		"same name":         {`"name": "note"`, `"name": "queue"`},
		"unknown placement": {`"placement": "nav"`, `"placement": "sidebar"`},
		"unknown audience":  {`"audience": "everyone"`, `"audience": "children"`},
		"refresh too often": {`"refresh_s": 5`, `"refresh_s": 2`},
		"unknown icon":      {`"icon": "download"`, `"icon": "skull"`},
		"unknown client":    {`"clients": {"tv": true}`, `"clients": {"watch": true}`},
		"no client":         {`"clients": {"tv": true}`, `"clients": {}`},
		"no english":        {`"en": "Note"`, `"de": "Note"`},
		"label too long":    {`"en": "Queue"`, `"en": "` + strings.Repeat("q", 61) + `"`},
	} {
		if _, err := ParseDefinition(strings.NewReader(strings.Replace(surfacesManifest, bad[0], bad[1], 1))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestAssetsAreImagesOfTheModuleOnly(t *testing.T) {
	d, err := ParseDefinition(strings.NewReader(surfacesManifest))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	assets := filepath.Join(root, "assets")
	if err := os.MkdirAll(assets, 0o755); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(assets, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("logo.png", b.Bytes())
	write("fake.png", []byte("<svg onload=alert(1)>"))
	write("huge.png", append(b.Bytes(), make([]byte, maxAssetBytes)...))
	if err := os.WriteFile(filepath.Join(root, "secret.png"), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	m := New(d, filepath.Join(root, "bin"), Options{})
	body, kind, err := m.Asset(context.Background(), "logo.png")
	if err != nil || kind != "image/png" || !bytes.Equal(body, b.Bytes()) {
		t.Fatalf("%s %v", kind, err)
	}
	for _, name := range []string{"fake.png", "huge.png", "../secret.png", "missing.png", "logo.svg", "LOGO.png"} {
		if _, _, err := m.Asset(context.Background(), name); err == nil {
			t.Errorf("%s: served", name)
		} else if (name == "missing.png" || name == "../secret.png") && !errors.Is(err, surfaces.ErrNoAsset) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type host struct{ on map[string]bool }

func (h *host) Add(p surfaces.Provider) { h.on[p.Surfaces()[0].Module] = true }
func (h *host) Remove(module string)    { delete(h.on, module) }

// A module is in the clients while it is enabled, and only then.
func TestSurfacesFollowTheModule(t *testing.T) {
	d, err := ParseDefinition(strings.NewReader(surfacesManifest))
	if err != nil {
		t.Fatal(err)
	}
	h := &host{on: map[string]bool{}}
	m := New(d, t.TempDir(), Options{Surfaces: h})
	m.mu.Lock()
	m.offer(true)
	m.mu.Unlock()
	if !h.on["test.good"] {
		t.Fatal("not offered")
	}
	m.Configure(context.Background(), false, nil)
	if h.on["test.good"] {
		t.Error("still offered once disabled")
	}
	m.mu.Lock()
	m.offer(true)
	m.mu.Unlock()
	m.Close()
	if h.on["test.good"] {
		t.Error("still offered once closed")
	}
	// Undeclared surfaces never reach the program.
	if _, err := m.Render(context.Background(), surfaces.Request{Surface: "other"}); err == nil {
		t.Error("undeclared surface asked")
	}
	if _, err := m.Action(context.Background(), surfaces.Request{Surface: "queue"}, "Bad!", nil); err == nil {
		t.Error("bad action name sent")
	}
}
