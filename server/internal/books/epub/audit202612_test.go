package epub

import (
	"strings"
	"testing"

	"protoflix/server/internal/books/booktest"
)

// The text of nested elements must not be copied at every level.
func TestNestedText(t *testing.T) {
	one := strings.Repeat("<a>", 250) + strings.Repeat("x", 65000) + strings.Repeat("</a>", 250)
	doc, err := parseXML([]byte("<r>" + strings.Repeat(one, 8) + "</r>"))
	if err != nil {
		return // refused: fine
	}
	var total func(*node) int
	total = func(n *node) int {
		s := len(n.text)
		for _, c := range n.children {
			s += total(c)
		}
		return s
	}
	if got := total(doc); got > 32<<20 {
		t.Errorf("%d kB of XML keep %d MB of text", 8*66, got>>20)
	}
}

// What is taken out of a sheet must not join what surrounds it into a loading function.
func TestCSSPiecesDoNotJoin(t *testing.T) {
	for _, s := range []string{
		`a{b:ur<l(//evil.example/x)}`, `a{b:u<r<l(//evil.example/x)}`, `a{b:ur\` + "\n" + `l(//evil.example/x)}`,
		`@imp<ort "//evil.example/x";`, `@<import "//evil.example/x";`, `<@import "//evil.example/x";`,
		`a{b:image-<set("//evil.example/x" 1x)}`, `a{beha<vior:x}`, `a{b:url<(//evil.example/x)}`,
		`a{b:ur@import x;l(//evil.example/x)}`, `@@import "//evil.example/x";`, `a{b:ur@charset "x";l(//evil.example/x)}`,
	} {
		once := rewriteCSS(s, func(string) string { return "" })
		seen := ""
		rewrite(once, func(r string) string { seen += r; return "" }, func(r string) { seen += r })
		low := strings.ToLower(once)
		if seen != "" || strings.Contains(low, "url(") || strings.Contains(low, "@import") || strings.Contains(low, "image-set(") || strings.Contains(low, "behavior") {
			t.Errorf("%q gave %q (loads %q)", s, once, seen)
		}
	}
}

// A ligature is found by its two letters and the other way round, as in the catalogue; the passage shown
// is the book's own (audit 2026-12).
func TestLigaturesAreFound(t *testing.T) {
	b := open(t, booktest.EPUB{Chapters: []string{"<p>Un cœur, un coeur, CÆSAR.</p>"}})
	for q, want := range map[string]string{"coeur": "cœur,coeur", "cœur": "cœur,coeur", "caesar": "CÆSAR", "oeu": "œu,oeu"} {
		hits, _, err := b.Search(t.Context(), q, 10)
		var got []string
		for _, h := range hits {
			got = append(got, h.Match)
		}
		if err != nil || strings.Join(got, ",") != want {
			t.Errorf("%s: %q, %v; want %s", q, got, err, want)
		}
	}
	if hits, _, _ := b.Search(t.Context(), "coeur", 1); len(hits) != 1 || hits[0].Offset != 3 || hits[0].Length != 4 {
		t.Errorf("%+v", hits)
	}
}

// Older books say their encoding; its letters are those of that encoding, not Latin-1's (audit 2026-12).
func TestOlderEncodings(t *testing.T) {
	for in, want := range map[string]string{
		"<?xml version='1.0' encoding='windows-1252'?><p>\x93c\x9cur\x94 \xe9</p>": "“cœur” é",
		"<?xml version='1.0' encoding='ISO-8859-1'?><p>c\x9cur</p>":                "cœur",
		"<?xml version='1.0' encoding='windows-1251'?><p>\xcc\xe8\xf0</p>":         "Мир",
		"<?xml version='1.0' encoding='iso-8859-15'?><p>\xa4</p>":                  "€",
		"<html><head><meta charset=windows-1250></head><p>\xb3</p>":                "ł",
		"@charset \"windows-1252\"; .a::before{content:'\x9c'}":                    "œ",
		"<p>\xff</p>": "\uFFFD",
	} {
		if got := string(toUTF8([]byte(in))); !strings.Contains(got, want) {
			t.Errorf("%q: %q", in, got)
		}
	}
}
