package external

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodManifest = `{
  "protocol": 1, "id": "test.good", "version": "1.0.0", "name": "Test", "description": "d",
  "category": "metadata", "support": "experimental", "program": "testmod",
  "capabilities": {"network_hosts": [{"host": "api.example.org", "why": "the API"}]},
  "settings": [{"key": "key", "label": "Key", "type": "secret"}]
}`

func TestManifestRefusals(t *testing.T) {
	if _, err := ParseDefinition(strings.NewReader(goodManifest)); err != nil {
		t.Fatalf("good manifest: %v", err)
	}
	for name, bad := range map[string][2]string{
		"unknown field":        {`"support"`, `"catalog_read": true, "support"`},
		"unknown capability":   {`"network_hosts"`, `"media_read": true, "network_hosts"`},
		"other protocol":       {`"protocol": 1`, `"protocol": 2`},
		"bad id":               {`"test.good"`, `"../etc"`},
		"path in program":      {`"testmod"`, `"../../bin/sh"`},
		"absolute program":     {`"testmod"`, `"/bin/sh"`},
		"unknown category":     {`"metadata"`, `"anything"`},
		"unknown support":      {`"experimental"`, `"proven"`},
		"host with scheme":     {`"api.example.org"`, `"https://api.example.org"`},
		"host with port":       {`"api.example.org"`, `"api.example.org:443"`},
		"wildcard host":        {`"api.example.org"`, `"*.example.org"`},
		"address as host":      {`"api.example.org"`, `"169.254.169.254"`},
		"single label host":    {`"api.example.org"`, `"localhost"`},
		"host without why":     {`"the API"`, `""`},
		"reserved setting":     {`"key": "key"`, `"key": "enabled"`},
		"unknown type":         {`"secret"`, `"blob"`},
		"default on a secret":  {`"type": "secret"`, `"type": "secret", "default": "x"`},
		"default not a bool":   {`"type": "secret"`, `"type": "bool", "default": "false"`},
		"default not an int":   {`"type": "secret"`, `"type": "int", "default": 1.5`},
		"default over max":     {`"type": "secret"`, `"type": "int", "default": 9, "max": 3`},
		"default not a choice": {`"type": "secret"`, `"type": "choice", "default": "z"`},
	} {
		if _, err := ParseDefinition(strings.NewReader(strings.Replace(goodManifest, bad[0], bad[1], 1))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for _, after := range []string{goodManifest, "}", "]"} {
		if _, err := ParseDefinition(strings.NewReader(goodManifest + after)); err == nil {
			t.Errorf("followed by %q: accepted", after[:1])
		}
	}
}

func writeModule(t *testing.T, root, folder, manifest string) {
	t.Helper()
	dir := filepath.Join(root, folder)
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDiscover(t *testing.T) {
	root := t.TempDir()
	writeModule(t, root, "test.good", goodManifest)
	writeModule(t, root, "test.other", goodManifest) // folder and id differ
	writeModule(t, root, "metadata.tmdb", strings.Replace(goodManifest, "test.good", "metadata.tmdb", 1))
	writeModule(t, root, "test.broken", "{")

	mods, errs := Discover(root, []string{"metadata.tmdb"}, Options{DataDir: t.TempDir()})
	if len(mods) != 1 || mods[0].def.ID != "test.good" {
		t.Fatalf("modules: %d", len(mods))
	}
	if len(errs) != 3 {
		t.Errorf("errors: %v", errs)
	}
	if _, errs := Discover(filepath.Join(root, "none"), nil, Options{}); len(errs) != 1 {
		t.Errorf("missing folder: %v", errs)
	}
}

func TestManifestShowsWhatTheModuleReaches(t *testing.T) {
	d, err := ParseDefinition(strings.NewReader(strings.Replace(goodManifest,
		`"capabilities": {`, `"capabilities": {"network_raw": {"why": "peers"}, `, 1)))
	if err != nil {
		t.Fatal(err)
	}
	m := New(d, "bin", Options{DataDir: "data"}).Manifest()
	if len(m.Network) != 2 || m.Network[0].Host != "api.example.org" || !strings.Contains(m.Network[1].Host, "sans contrôle") {
		t.Errorf("network: %+v", m.Network)
	}
	if len(m.Storage) != 1 || !strings.Contains(filepath.ToSlash(m.Storage[0]), "modules/test.good/data") {
		t.Errorf("storage: %v", m.Storage)
	}
	if got := d.granted(); len(got) != 2 {
		t.Errorf("granted: %v", got)
	}
}
