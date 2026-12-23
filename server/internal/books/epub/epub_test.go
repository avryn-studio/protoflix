package epub

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/books/booktest"
)

func open(t *testing.T, e booktest.EPUB) *Book {
	t.Helper()
	b, err := try(e.Build())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func try(data []byte) (*Book, error) { return Open(bytes.NewReader(data), int64(len(data))) }

func chapter(t *testing.T, body string) Chapter {
	t.Helper()
	c, err := open(t, booktest.EPUB{Chapters: []string{body, "<p id='fin'>x</p>"}}).Chapter(0)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMetadata(t *testing.T) {
	b := open(t, booktest.EPUB{Title: "Vingt mille lieues", Authors: []string{"Jules Verne"}, Series: "Voyages", Index: "6"})
	m := b.Meta
	if m.Title != "Vingt mille lieues" || len(m.Authors) != 1 || m.Authors[0].Name != "Jules Verne" || m.Series != "Voyages" || *m.SeriesIndex != 6 || m.Language != "fr" {
		t.Fatalf("%+v", m)
	}
	if b.Chapters() != 2 || len(b.TOC) != 2 || b.TOC[1].Chapter != 1 || b.TOC[1].Title != "Chapitre 2" {
		t.Fatalf("%d %+v", b.Chapters(), b.TOC)
	}
	if c, err := b.Cover(); err != nil || !bytes.HasPrefix(c, []byte("\x89PNG")) {
		t.Fatal(err)
	}
}

func TestMetadataEPUB3AndCalibre(t *testing.T) {
	m, err := ParseOPF(strings.NewReader(`<package xmlns:opf="o" xmlns:dc="d"><metadata>
<dc:title id="t">Sous-titre</dc:title><dc:title id="m">Le vrai</dc:title><meta refines="#m" property="title-type">main</meta>
<dc:creator opf:role="aut" opf:file-as="Verne, Jules">Jules Verne</dc:creator><dc:creator opf:role="ill">Un Dessinateur</dc:creator>
<dc:creator id="z">Traductrice</dc:creator><meta refines="#z" property="role">trl</meta>
<dc:identifier opf:scheme="ISBN">978-2-07-036024-5</dc:identifier><dc:date>1870-03-01T00:00:00Z</dc:date>
<dc:description>&lt;p&gt;Un &lt;b&gt;monstre&lt;/b&gt; marin.&lt;/p&gt;&lt;script&gt;x()&lt;/script&gt;</dc:description><dc:subject>Aventure</dc:subject>
<meta property="belongs-to-collection" id="c">Voyages extraordinaires</meta><meta refines="#c" property="collection-type">series</meta><meta refines="#c" property="group-position">6.5</meta>
</metadata></package>`))
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "Le vrai" || len(m.Authors) != 1 || m.Authors[0].SortName != "Verne, Jules" || m.ISBN != "9782070360245" || m.Published != "1870-03-01" ||
		!strings.HasPrefix(m.Synopsis, "Un monstre marin.") || strings.Contains(m.Synopsis, "<") || m.Series != "Voyages extraordinaires" || *m.SeriesIndex != 6.5 {
		t.Fatalf("%+v", m)
	}
}

// Nothing a chapter holds may run, load, or send.
func TestHostileChapter(t *testing.T) {
	for name, body := range map[string]string{
		"script":        `<p>ok</p><script>alert(1)</script><script src="https://evil.example/x.js"/>`,
		"handler":       `<p onclick="alert(1)" ONLOAD="x">ok</p><img src="x" onerror="alert(1)"/>`,
		"javascript":    `<p>ok</p><a href="javascript:alert(1)">l</a><a href=" java&#10;script:alert(1)">l</a><a href="data:text/html,x">l</a><a href="vbscript:x">l</a>`,
		"iframe":        `<p>ok</p><iframe src="https://evil.example"/><object data="x.swf"/><embed src="x"/><portal src="https://evil.example"/>`,
		"form":          `<p>ok</p><form action="https://evil.example"><input name="password"/><button formaction="https://evil.example">b</button></form>`,
		"remote":        `<p>ok</p><img src="https://evil.example/pixel.gif"/><img src="//evil.example/p"/><img srcset="https://evil.example/2x 2x"/><video src="https://evil.example/v" poster="https://evil.example/p"/>`,
		"style attr":    `<p style="background:url(https://evil.example/a);color:red">ok</p><p style="background:u\72l(https://evil.example/b)">x</p><p style="background:image-set('https://evil.example/c' 1x)">x</p>`,
		"style element": `<p>ok</p><style>@import "https://evil.example/a.css"; @import url(//evil.example/b); p{background:url('https://evil.example/c')} q{b:\75\72\6c (https://evil.example/d)} </style>`,
		"svg":           `<p>ok</p><svg xmlns:xlink="x" onload="alert(1)"><script>alert(1)</script><a xlink:href="javascript:alert(1)"><text>t</text></a><use href="https://evil.example/#a"/><foreignObject><iframe src="https://evil.example"/></foreignObject><image xlink:href="https://evil.example/p.png"/><animate attributeName="href" to="javascript:alert(1)"/><rect fill="url(https://evil.example/#p)"/><set onbegin="alert(1)"/></svg>`,
		"mathml":        `<p>ok</p><math><maction actiontype="statusline" xlink:href="javascript:alert(1)"><mi href="javascript:alert(1)">x</mi></maction><annotation-xml encoding="text/html"><img src="x" onerror="alert(1)"/></annotation-xml></math>`,
		"base meta":     `<p>ok</p><base href="https://evil.example/"/><meta http-equiv="refresh" content="0;url=https://evil.example"/><link rel="prefetch" href="https://evil.example"/><link rel="stylesheet" href="https://evil.example/s.css"/>`,
		"mutation":      `<p>ok</p><noscript><p title="&lt;/noscript&gt;&lt;img src=x onerror=alert(1)&gt;"/></noscript><title>&lt;img src=x onerror=alert(1)&gt;</title><p title="&quot;&gt;&lt;script&gt;alert(1)&lt;/script&gt;">x</p>`,
		"broken":        `<p>ok<br><img src=x onerror=alert(1)><svg/onload=alert(1)><script>alert(1)`,
		"comment":       `<p>ok</p><!--><img src=x onerror=alert(1)>--><![CDATA[<img src=x onerror=alert(1)>]]>`,
	} {
		t.Run(name, func(t *testing.T) {
			c := chapter(t, body)
			if !strings.Contains(c.HTML, "ok") {
				t.Fatalf("the text is lost: %s", c.HTML)
			}
			assertSafe(t, c)
		})
	}
}

var (
	tagRe    = regexp.MustCompile(`<(/?[A-Za-z][^\s>/]*)([^>]*)>`)
	cssText  = regexp.MustCompile(`"[^"]*"`)
	cssOwn   = regexp.MustCompile(`url\("pf-res:\d+"\)`)
	cssLoads = regexp.MustCompile(`(?i)url\(|image-set\(|@import`)
	attrRe   = regexp.MustCompile(`([\w:-]+)="([^"]*)"`)
)

func assertSafe(t *testing.T, c Chapter) {
	t.Helper()
	for _, m := range tagRe.FindAllStringSubmatch(c.HTML, -1) {
		name := strings.ToLower(strings.TrimPrefix(m[1], "/"))
		if !allowed[name] && !svgAllowed[name] && !mathAllowed[name] {
			t.Errorf("element %q in %s", name, c.HTML)
		}
		for _, a := range attrRe.FindAllStringSubmatch(m[2], -1) {
			switch {
			case strings.HasPrefix(strings.ToLower(a[1]), "on"), a[1] == "src", a[1] == "srcset", a[1] == "action", a[1] == "href" && a[2] != "#":
				t.Errorf("attribute %s in %s", a[0], c.HTML)
			case a[1] != "data-external" && a[1] != "title" && strings.Contains(a[2], "evil"):
				t.Errorf("address %s in %s", a[0], c.HTML)
			}
		}
	}
	for _, s := range c.Styles {
		// An address in a string or among words is only text; after url( it would not be.
		bare := cssText.ReplaceAllString(cssOwn.ReplaceAllString(s, ""), "")
		if cssLoads.MatchString(bare) || strings.Contains(s, "<") {
			t.Errorf("sheet: %s", s)
		}
	}
}

// Thousands of chapters assembled from hostile pieces, the same at each run.
func TestSanitizerAgainstPieces(t *testing.T) {
	pieces := []string{"<p>", "</p>", "<svg>", "</svg>", "<math>", "</math>", "<style>", "</style>", "<script>", "</script>", "<!--", "-->", "<![CDATA[", "]]>",
		`<img src=x onerror=alert(1)>`, `<img src="https://evil.example/a"/>`, `<a href="javascript:alert(1)">`, "</a>", "<table>", "<tr>", "<td>", "</table>",
		"<title>", "</title>", "<noscript>", "</noscript>", "<foreignObject>", "<desc>", "</desc>", "<mi>", "<mglyph>", "<annotation-xml encoding='text/html'>",
		"<textarea>", "</textarea>", "<select>", "<template>", "</template>", "&lt;script&gt;", "&#60;img src=x&#62;", "\"", "'", "<", ">", "\x00", "é", "text",
		`<div style="background:url(https://evil.example/)">`, "</div>", "@import 'https://evil.example/x';", "u\\72l(https://evil.example/)", "{", "}", "<br>", "<br/>", "<plaintext>", "<xmp>"}
	rnd := rand.New(rand.NewPCG(3, 4))
	for range 4000 {
		var body strings.Builder
		for range 1 + rnd.IntN(12) {
			body.WriteString(pieces[rnd.IntN(len(pieces))])
		}
		b, err := try(booktest.EPUB{Chapters: []string{body.String()}, Files: map[string]string{"OEBPS/cover.png": "x"}}.Build())
		if err != nil {
			continue // the protective reading refused the whole package
		}
		c, err := b.Chapter(0)
		if err != nil {
			continue
		}
		if assertSafe(t, c); t.Failed() {
			t.Fatalf("from %q", body.String())
		}
	}
}

func TestLinksPicturesAndAnchors(t *testing.T) {
	c := chapter(t, `<p id="a">Été 😀</p><p id="b"><a href="c2.xhtml#fin">suite</a> <a href="https://example.org/x?a=1&amp;b=2">site</a><a id="v"/></p><img src="cover.png" alt="La &quot;mer&quot;"/><img src="missing.png" alt="absente"/>`)
	for _, want := range []string{`data-chapter="1" data-anchor="fin"`, `data-external="https://example.org/x?a=1&amp;b=2"`, `id="b-a"`, `alt="La &#34;mer&#34;"`, `aria-label="absente"`} {
		if !strings.Contains(c.HTML, want) {
			t.Errorf("no %s in %s", want, c.HTML)
		}
	}
	if len(c.Pictures) != 1 || c.Anchors["a"] != 0 || c.Anchors["b"] != 6 || c.Length != UTF16Len(c.Text) || c.Length != 16 {
		t.Fatalf("%+v", c)
	}
}

func TestSVGCoverBecomesAPicture(t *testing.T) {
	c := chapter(t, `<svg viewBox="0 0 6 9"><image xlink:href="cover.png" width="6" height="9"/><rect width="1"/></svg><p>x</p>`)
	if !regexp.MustCompile(`<svg[^>]*></svg><img data-res="\d+" alt=""><p>x</p>`).MatchString(c.HTML) {
		t.Fatal(c.HTML)
	}
}

func TestStyles(t *testing.T) {
	b := open(t, booktest.EPUB{Files: map[string]string{
		"OEBPS/style.css": `@charset "utf-8"; @import "more.css"; p::before{content:"\201C a"} p{background:url(cover.png)} b{background:url(../../../etc/passwd)} /* url(x) */ i{behavior:url(x)}`,
		"OEBPS/more.css":  `@import "style.css"; h1{color:red}`}})
	c, err := b.Chapter(0)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(c.Styles, "\n")
	if !strings.Contains(all, "h1{color:red}") || !regexp.MustCompile(`url\("pf-res:\d+"\)`).MatchString(all) || !strings.Contains(all, "“a") || strings.Contains(all, "passwd") || strings.Contains(all, "behavior") {
		t.Fatal(all)
	}
	if len(c.Styles) > 32 {
		t.Fatal("imports loop")
	}
}

func TestProtected(t *testing.T) {
	enc := func(alg, uri string) string {
		return `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><EncryptedData xmlns="http://www.w3.org/2001/04/xmlenc#"><EncryptionMethod Algorithm="` + alg + `"/><CipherData><CipherReference URI="` + uri + `"/></CipherData></EncryptedData></encryption>`
	}
	aes := "http://www.w3.org/2001/04/xmlenc#aes128-cbc"
	for scheme, files := range map[string]map[string]string{
		"adobe":   {"META-INF/rights.xml": "<r/>", "META-INF/encryption.xml": enc(aes, "OEBPS/c1.xhtml")},
		"apple":   {"META-INF/sinf.xml": "<r/>"},
		"lcp":     {"META-INF/license.lcpl": "{}", "META-INF/encryption.xml": enc(aes, "OEBPS/c1.xhtml")},
		"unknown": {"META-INF/encryption.xml": enc(aes, "OEBPS/c1.xhtml")},
	} {
		_, err := try(booktest.EPUB{Files: files}.Build())
		if p, ok := errors.AsType[*ProtectedError](err); !ok || p.Scheme != scheme {
			t.Errorf("%s: %v", scheme, err)
		}
	}
	// A scrambled font locks nothing.
	b := open(t, booktest.EPUB{Files: map[string]string{"META-INF/encryption.xml": enc("http://www.idpf.org/2008/embedding", "OEBPS/f.otf")}})
	if _, err := b.Chapter(0); err != nil {
		t.Fatal(err)
	}
}

func TestBounds(t *testing.T) {
	start := time.Now()
	// A bomb: 200 MB of zeros in a few kilobytes.
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	w, _ := z.Create("META-INF/container.xml")
	zero := make([]byte, 1<<20)
	for range 200 {
		_, _ = w.Write(zero)
	}
	_ = z.Close()
	if _, err := try(out.Bytes()); !errors.Is(err, ErrTooLarge) {
		t.Errorf("bomb: %v", err)
	}
	// Too many entries.
	out.Reset()
	z = zip.NewWriter(&out)
	for i := range maxEntries + 1 {
		_, _ = z.CreateHeader(&zip.FileHeader{Name: fmt.Sprint(i)})
	}
	_ = z.Close()
	if _, err := try(out.Bytes()); !errors.Is(err, ErrTooLarge) {
		t.Errorf("entries: %v", err)
	}
	// Entities that grow, and one that reads a file.
	for _, dtd := range []string{
		`<!DOCTYPE x [<!ENTITY a "aaaaaaaaaa"><!ENTITY b "&a;&a;&a;&a;&a;&a;&a;&a;&a;&a;">]>`,
		`<!DOCTYPE x [<!ENTITY b SYSTEM "file:///etc/passwd">]>`} {
		b := open(t, booktest.EPUB{Files: map[string]string{"OEBPS/c1.xhtml": dtd + `<html><body><p>ok &b;</p></body></html>`}})
		c, err := b.Chapter(0)
		if err != nil || strings.Contains(c.Text, "aaa") || strings.Contains(c.Text, "root:") || !strings.Contains(c.Text, "ok") {
			t.Errorf("entity: %q %v", c.Text, err)
		}
	}
	// Depth, in a chapter and in the package.
	deep := strings.Repeat("<div>", 100000)
	if c, err := open(t, booktest.EPUB{Chapters: []string{deep}}).Chapter(0); err == nil {
		t.Errorf("depth: %d", len(c.HTML))
	}
	if _, err := try(booktest.EPUB{Files: map[string]string{"OEBPS/book.opf": strings.Repeat("<a>", 100000)}}.Build()); err == nil {
		t.Error("package depth")
	}
	if time.Since(start) > 20*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

func TestPathsStayInside(t *testing.T) {
	b := open(t, booktest.EPUB{Files: map[string]string{"../../evil.png": "x", "/abs.png": "x", `a\b.png`: "x"}})
	for name := range b.files {
		if strings.Contains(name, "evil") || strings.Contains(name, "abs") || strings.Contains(name, `\`) {
			t.Error(name)
		}
	}
	for _, ref := range []string{"../../../etc/passwd", "/etc/passwd", "file:///etc/passwd", "http://x/y", "//x/y", "C:/x"} {
		if p, _, ok := b.resolve("OEBPS/c1.xhtml", ref); ok {
			t.Errorf("%s → %s", ref, p)
		}
	}
	if _, _, err := b.Resource(b.byID["css"]); !errors.Is(err, ErrNotFound) {
		t.Error("a sheet served raw")
	}
}

func TestNotABook(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("hello"), []byte("PK\x03\x04"), booktest.EPUB{Files: map[string]string{"META-INF/container.xml": ""}}.Build(),
		booktest.EPUB{Files: map[string]string{"OEBPS/c1.xhtml": "", "OEBPS/c2.xhtml": ""}}.Build()} {
		if _, err := try(data); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v", err)
		}
	}
}

func TestSearchAndOutline(t *testing.T) {
	b := open(t, booktest.EPUB{Chapters: []string{"<p>😀 L’Été\n  indien, l'ete encore</p>", "<h2 id='s'>Rien</h2><p>ÉTÉ</p>"}})
	hits, more, err := b.Search(t.Context(), "l'été", 10)
	if err != nil || more || len(hits) != 2 || hits[0].Offset != 3 || hits[0].Match != "L’Été" || hits[1].Match != "l'ete" {
		t.Fatalf("%+v %v", hits, err)
	}
	if hits, _, _ = b.Search(t.Context(), "été indien", 10); len(hits) != 1 || hits[0].Length != 12 {
		t.Fatalf("%+v", hits)
	}
	if hits, more, _ = b.Search(t.Context(), "e", 2); len(hits) != 2 || !more {
		t.Fatalf("%+v", hits)
	}
	o, err := b.Outline()
	if err != nil || len(o.Lengths) != 2 || o.Lengths[1] != 7 || len(o.TOC) != 2 {
		t.Fatalf("%+v %v", o, err)
	}
}
