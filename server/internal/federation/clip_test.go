package federation

import "testing"

// A peer's name is shown on one line: no control characters, no marks that
// turn the text around, one space between words (V2, administration).
func TestClipKeepsOneCleanLine(t *testing.T) {
	cases := map[string]string{
		"Salon":                     "Salon",
		"  Salon\nCuisine\t ":       "Salon Cuisine",
		"Salon\x1b[31mRouge":        "Salon [31mRouge",
		"Chez \u202eelociN":         "Chez elociN",
		"Bureau\u2066 de\u2069 Léa": "Bureau de Léa",
		"\x00\x07":                  "ProtoFlix",
		"Famille 👨‍👩‍👧":             "Famille 👨‍👩‍👧",
	}
	for in, want := range cases {
		if got := clip(in, maxLabel, "ProtoFlix"); got != want {
			t.Errorf("clip(%q) = %q, want %q", in, got, want)
		}
	}
	if got := clip("abcdef", 3, ""); got != "abc" {
		t.Errorf("clip cuts at %q", got)
	}
}
