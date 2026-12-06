package surfaces

import (
	"strings"
	"testing"
)

// Audit V1, 5.3: a module's text keeps its line breaks, and loses the characters that turn it around or
// hide it.
func TestModuleTextLosesInvisibleCharacters(t *testing.T) {
	o := &object{where: "x", m: map[string]any{"t": "mot\u202edrowssap\u200b\x7f\u0085\nfin"}, seen: map[string]bool{}}
	out := map[string]any{}
	if err := o.text(out, "t", 100, false); err != nil {
		t.Fatal(err)
	}
	got, _ := out["t"].(string)
	if strings.ContainsAny(got, "\u202e\u200b\x7f\u0085") || !strings.Contains(got, "\n") {
		t.Fatalf("%q", got)
	}
}
