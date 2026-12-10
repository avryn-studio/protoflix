package external

import (
	"strings"
	"testing"
)

// A module's words in English reach the catalogue under the hosts the server
// shows, with the server's own words in English beside them.
func TestManifestText(t *testing.T) {
	src := strings.Replace(goodManifest, `"capabilities": {`, `"text": {"en": {"name": "Test EN", "settings": {"key": {"label": "API key"}},
	  "network": {"api.example.org": {"why": "the API, in English"}, "network_raw": {"why": "peers"}}}},
	  "capabilities": {"network_raw": {"why": "pairs"}, `, 1)
	d, err := ParseDefinition(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	m := New(d, "bin", Options{DataDir: "data"}).Manifest()
	en := m.Text["en"]
	if en.Name != "Test EN" || en.Settings["key"].Label != "API key" || en.Network["api.example.org"].Why != "the API, in English" {
		t.Errorf("english: %+v", en)
	}
	if raw := en.Network[RawHost]; raw.Why != "peers" || !strings.Contains(raw.Host, "unchecked") {
		t.Errorf("raw use: %+v", raw)
	}
	if _, ok := en.Network["network_raw"]; ok {
		t.Error("the kind's name is left as a host")
	}

	// Without any text, the server still says its own words in English.
	d, err = ParseDefinition(strings.NewReader(strings.Replace(goodManifest, `"capabilities": {`, `"capabilities": {"network_public": {"why": "w"}, `, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if pub := New(d, "bin", Options{DataDir: "data"}).Manifest().Text["en"].Network[PublicHost]; !strings.Contains(pub.Host, "public address") || pub.Why != "" {
		t.Errorf("public use: %+v", pub)
	}
	if New(d, "bin", Options{}).Manifest().Text["de"].Name != "" {
		t.Error("a language never given")
	}

	for name, text := range map[string]string{
		"french":            `"fr": {"name": "x"}`,
		"not a language":    `"english": {"name": "x"}`,
		"unknown setting":   `"en": {"settings": {"nope": {"label": "x"}}}`,
		"unknown choice":    `"en": {"settings": {"key": {"choices": {"z": "x"}}}}`,
		"undeclared host":   `"en": {"network": {"other.example.org": {"why": "x"}}}`,
		"undeclared kind":   `"en": {"network": {"network_public": {"why": "x"}}}`,
		"host said":         `"en": {"network": {"api.example.org": {"host": "elsewhere", "why": "x"}}}`,
		"storage":           `"en": {"storage": ["x"]}`,
		"name too long":     `"en": {"name": "` + strings.Repeat("x", 81) + `"}`,
		"unknown text item": `"en": {"title": "x"}`,
	} {
		src := strings.Replace(goodManifest, `"capabilities": {`, `"text": {`+text+`}, "capabilities": {`, 1)
		if _, err := ParseDefinition(strings.NewReader(src)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
