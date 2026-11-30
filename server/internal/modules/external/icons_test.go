package external

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A module may draw its own icon (ADR 0058): path data only, bounded, named by
// a surface that keeps a built-in icon for the clients that do not draw it.
func TestAModuleDrawsItsOwnIcon(t *testing.T) {
	disc := `"M12 2a10 10 0 1 0 0 20a10 10 0 1 0 0-20z", "M12 9a3 3 0 1 0 0 6a3 3 0 1 0 0-6z"`
	withIcon := strings.Replace(surfacesManifest, `"icon": "download"}`, `"icon": "download", "custom_icon": "disc"}`, 1)
	withIcon = strings.Replace(withIcon, `"surfaces": [`, `"icons": {"disc": [`+disc+`]}, "surfaces": [`, 1)
	d, err := ParseDefinition(strings.NewReader(withIcon))
	if err != nil {
		t.Fatal(err)
	}
	decl := New(d, t.TempDir(), Options{}).Surfaces()
	if decl[0].Icon != "download" || len(decl[0].IconPaths) != 2 || !strings.HasPrefix(decl[0].IconPaths[0], "M12 2a10") || decl[1].IconPaths != nil {
		t.Fatalf("%+v", decl)
	}
	for name, bad := range map[string][2]string{
		"no such icon":     {`"custom_icon": "disc"`, `"custom_icon": "vinyl"`},
		"bad icon name":    {`"icons": {"disc"`, `"icons": {"Disc!"`},
		"markup":           {`"M12 9a3`, `<path onload=alert(1)/> M12 9a3`},
		"not a move first": {`"M12 9a3`, `"L12 9a3`},
		"a url":            {`"M12 9a3`, `"Murl(javascript:x) 12 9a3`},
		"no path":          {`[` + disc + `]`, `[]`},
		"too long":         {`"M12 9a3`, `"M` + strings.Repeat("1 ", maxIconPathBytes) + `12 9a3`},
	} {
		if _, err := ParseDefinition(strings.NewReader(strings.Replace(withIcon, bad[0], bad[1], 1))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The YouTube Music module's own manifest draws its icon (ADR 0058).
func TestYouTubeMusicManifestDrawsItsIcon(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", "..", "modules", "ytmusic", "manifest.json"))
	if err != nil {
		t.Skip(err)
	}
	defer f.Close()
	d, err := ParseDefinition(f)
	if err != nil {
		t.Fatal(err)
	}
	if decl := New(d, t.TempDir(), Options{}).Surfaces(); len(decl) == 0 || decl[0].Icon != "music" || len(decl[0].IconPaths) == 0 {
		t.Fatalf("%+v", decl)
	}
}
