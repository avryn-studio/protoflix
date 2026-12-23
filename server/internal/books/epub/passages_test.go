package epub_test

import (
	"archive/zip"
	"bytes"
	"io"
	"reflect"
	"strings"
	"testing"

	"protoflix/server/internal/books/booktest"
	"protoflix/server/internal/books/epub"
)

func open(t *testing.T, data []byte) *epub.Book {
	t.Helper()
	b, err := epub.Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func entry(t *testing.T, data []byte, name string) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := z.Open(name)
	if err != nil {
		t.Fatal(name, err)
	}
	out, _ := io.ReadAll(f)
	return string(out)
}

func textsOf(t *testing.T, body string) []string {
	t.Helper()
	l, err := open(t, booktest.EPUB{Chapters: []string{body}}.Build()).Passages()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range l {
		if p.Chapter == 0 {
			out = append(out, p.Text)
		}
	}
	return out
}

func TestPassages(t *testing.T) {
	for body, want := range map[string][]string{
		`<h1 class="t">Un</h1><p>Il dit&#160;: «&nbsp;<i>Non</i>&nbsp;».</p>`:                   {"Un", "Il dit\u00a0: «\u00a0<1>Non</1>\u00a0»."},
		"<p>\n  Deux\n  lignes <br/>et <br></br> trois </p>":                                    {"Deux lignes <1/>et <2/> trois"},
		`<p><span class="c"><b>Tout gras</b></span></p>`:                                        {"Tout gras"},
		`<p><a id="p1"/>Texte<a href="n.xhtml#n1" id="r1"><sup>1</sup></a> suite.</p>`:          {"Texte<1><2>1</2></1> suite."},
		`<div><span class="x"><p>Un.</p><p>Deux.</p></span></div>`:                              {"Un.", "Deux."},
		`<p>La fonction <code>print("a")</code> et <svg><text>non</text></svg> ici</p>`:         {"La fonction <1/> et <2/> ici"},
		`<pre><code>if a &lt; b</code></pre><p>Fin</p>`:                                         {"Fin"},
		`<pre>Un vers` + "\n" + `  un autre</pre>`:                                              {"Un vers\n  un autre"},
		`<p>***</p><p>12</p><p><img src="cover.png" alt="Un dessin"/></p>`:                      nil,
		`<p>Ancre<span id="q"></span> vide</p>`:                                                 {"Ancre<1/> vide"},
		`<p>Un <1> piège</p><p>&lt;1&gt; aussi</p><p>bon</p>`:                                   {"bon"},
		`<p>Coupé<!-- note --> net</p><script>var a = "non"</script><ruby>漢<rt>kan</rt></ruby>`: {"Coupé net", "漢"},
	} {
		got := textsOf(t, body)
		if strings.Contains(body, "<1>") {
			got = got[len(got)-1:]
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s\n got %q\nwant %q", body, got, want)
		}
	}
}

// A book rewritten with its own texts is the same to a reader; nothing but its passages
// and its language changes.
func TestRewriteKeepsTheBook(t *testing.T) {
	body := `<h1 class="t" id="h">Le <em>début</em></h1>
<p class="a" style="x">Il <i>court</i> &amp; <a href="c2.xhtml#n1" id="r1">1</a><img src="cover.png" alt="x"/> vite.</p>
<table><tr><td>Un</td><td><b>Deux</b></td></tr></table>`
	src := booktest.EPUB{Title: "Vingt &amp; mille", Chapters: []string{body, `<p id="n1">Note.</p>`},
		Files: map[string]string{"META-INF/signatures.xml": "<s/>", "OEBPS/data.bin": "\x00\x01"}}.Build()
	b := open(t, src)
	upper := func(s string) string { // letters only, never the marks
		return strings.ToUpper(s)
	}
	var out bytes.Buffer
	if err := b.Rewrite(&out, "ar", true, upper); err != nil {
		t.Fatal(err)
	}
	got := entry(t, out.Bytes(), "OEBPS/c1.xhtml")
	for _, want := range []string{`<h1 class="t" id="h">LE <em>DÉBUT</em></h1>`,
		`<p class="a" style="x">IL <i>COURT</i> &amp; <a href="c2.xhtml#n1" id="r1">1</a><img src="cover.png" alt="x"/> VITE.</p>`,
		`<table><tr><td>UN</td><td><b>DEUX</b></td></tr></table>`, `lang="ar" xml:lang="ar" dir="rtl">`, `<title>t</title>`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
	if !strings.Contains(entry(t, out.Bytes(), "OEBPS/nav.xhtml"), `<a href="c1.xhtml">CHAPITRE 1</a>`) {
		t.Error("table of contents")
	}
	opf := entry(t, out.Bytes(), "OEBPS/book.opf")
	if !strings.Contains(opf, "<dc:title>VINGT &amp; MILLE</dc:title><dc:language>ar</dc:language>") || !strings.Contains(opf, `<spine page-progression-direction="rtl">`) {
		t.Error(opf)
	}
	if entry(t, out.Bytes(), "OEBPS/cover.png") != entry(t, src, "OEBPS/cover.png") || entry(t, out.Bytes(), "OEBPS/data.bin") != "\x00\x01" {
		t.Error("another file changed")
	}
	z, _ := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if z.File[0].Name != "mimetype" || z.File[0].Method != zip.Store {
		t.Error("mimetype first, stored")
	}
	for _, f := range z.File {
		if f.Name == "META-INF/signatures.xml" {
			t.Error("a signature that no longer holds")
		}
	}
	again := open(t, out.Bytes())
	if again.Meta.Title != "VINGT & MILLE" || !again.RTL || again.Chapters() != 2 {
		t.Errorf("%+v", again.Meta)
	}
}

// The passages of a book in an older encoding come out in UTF-8, and say so.
func TestRewriteOldEncoding(t *testing.T) {
	doc := `<?xml version="1.0" encoding="iso-8859-1"?><html><head><title/><meta http-equiv="Content-Type" content="text/html; charset=iso-8859-1"/></head><body><p>` + "\xe9t\xe9" + `</p></body></html>`
	b := open(t, booktest.EPUB{Files: map[string]string{"OEBPS/c1.xhtml": doc}}.Build())
	var out bytes.Buffer
	if err := b.Rewrite(&out, "en", false, func(s string) string {
		if s == "été" {
			return "summer – ok"
		}
		return ""
	}); err != nil {
		t.Fatal(err)
	}
	got := entry(t, out.Bytes(), "OEBPS/c1.xhtml")
	if !strings.Contains(got, `encoding="utf-8"`) || !strings.Contains(got, `charset=utf-8`) || !strings.Contains(got, "<p>summer – ok</p>") {
		t.Error(got)
	}
}

func TestMarks(t *testing.T) {
	src := `Un <1>mot</1><2/> et<3><4>12</4></3>`
	for out, want := range map[string]bool{
		`A <1>word</1><2/> and<3><4>12</4></3>`: true, `<2/><3><4>12</4></3> A <1>word</1>`: true,
		`A word`: false, `A <1>word</1><2/><2/> and<3><4>12</4></3>`: false, `<1><2/><3></1><4>12</4></3>`: false, `<9/>`: false,
	} {
		if epub.Fits(src, out) != want {
			t.Error(out)
		}
	}
	if got := epub.Mend(src, `A <1>word and`); got != `A word and<2/><3><4>12</4></3>` {
		t.Error(got)
	}
}
