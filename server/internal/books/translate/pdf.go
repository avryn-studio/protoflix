package translate

import (
	"archive/zip"
	"fmt"
	"html"
	"io"
	"strings"

	"protoflix/server/internal/books"
	"protoflix/server/internal/books/pdfinfo"
)

/*
 A PDF fixes each letter on its page: a translation, longer or shorter, does not fit
 there. Its text is laid out again as an EPUB, which is then translated as any other.
*/

const pdfStyle = `body { margin: 0 5% }
p { margin: 0; text-indent: 1.2em; text-align: justify }
h1, h2, h3 { margin: 1.4em 0 .7em; text-align: left; line-height: 1.25 }
h1 + p, h2 + p, h3 + p, figure + p { text-indent: 0 }
figure { margin: 1em 0; text-align: center }
img { max-width: 100% }
`

// pagesTogether is a chapter of a file that names none.
const pagesTogether = 20

type section struct {
	title  string
	blocks []pdfinfo.Block
}

func plain(b pdfinfo.Block) string {
	if b.Marked {
		return style.ReplaceAllString(b.Text, "")
	}
	return b.Text
}

// sections cuts the book where its table of contents says, else at its largest headings,
// else every few pages.
func sections(d pdfinfo.Doc) []section {
	var out []section
	starts := map[int]string{}
	switch {
	case len(d.Marks) >= 2:
		next := 0
		for _, m := range d.Marks {
			at := -1
			for i := next; i < len(d.Blocks) && d.Blocks[i].Page <= m.Page; i++ {
				if d.Blocks[i].Page < m.Page {
					continue
				}
				if at < 0 {
					at = i
				}
				if t, b := books.Fold(m.Title), books.Fold(plain(d.Blocks[i])); d.Blocks[i].Level > 0 && b != "" && (strings.Contains(t, b) || strings.Contains(b, t)) {
					at = i
					break
				}
			}
			if at >= 0 {
				if _, taken := starts[at]; !taken {
					starts[at] = m.Title
				}
				next = at + 1
			}
		}
	default:
		heads := 0
		for i, b := range d.Blocks {
			if b.Level == 1 && (i == 0 || d.Blocks[i-1].Level != 1) {
				starts[i] = plain(b)
				heads++
			}
		}
		if heads < 2 || heads > 300 {
			clear(starts)
			for i, b := range d.Blocks {
				if g := b.Page / pagesTogether; i == 0 || g != d.Blocks[i-1].Page/pagesTogether {
					starts[i] = fmt.Sprintf("p. %d–%d", g*pagesTogether+1, min(d.Pages, (g+1)*pagesTogether))
				}
			}
		}
	}
	for i, b := range d.Blocks {
		if t, ok := starts[i]; ok || i == 0 {
			out = append(out, section{title: t})
		}
		s := &out[len(out)-1]
		s.blocks = append(s.blocks, b)
	}
	return out
}

// writeEPUB lays a PDF's text out as an EPUB.
func writeEPUB(w io.Writer, d pdfinfo.Doc, title, language string) error {
	z := zip.NewWriter(w)
	mt, err := z.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	if err != nil {
		return err
	}
	if _, err := io.WriteString(mt, "application/epub+zip"); err != nil {
		return err
	}
	put := func(name string, data []byte) {
		if err != nil {
			return
		}
		var f io.Writer
		if f, err = z.Create(name); err == nil {
			_, err = f.Write(data)
		}
	}
	if language == "" {
		language = "und"
	}
	esc := html.EscapeString
	say := func(x pdfinfo.Block) string {
		if x.Marked {
			return markup(x.Text)
		}
		return esc(x.Text)
	}
	page := func(title, body string) []byte {
		if title == "" {
			title = "-"
		}
		return []byte(`<?xml version="1.0" encoding="utf-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="` + esc(language) + `"><head><title>` + esc(title) + `</title>
<link rel="stylesheet" href="style.css"/></head><body>
` + body + `</body></html>`)
	}
	var man, spine, nav strings.Builder
	pictures, last := 0, -1
	for i, s := range sections(d) {
		var b strings.Builder
		for _, x := range s.blocks {
			if x.Page != last { // where a page of the PDF starts
				last = x.Page
				fmt.Fprintf(&b, "<div id=\"page-%d\"></div>\n", last+1)
			}
			switch {
			case x.Picture != nil:
				pictures++
				ext := strings.TrimPrefix(x.Media, "image/")
				name := fmt.Sprintf("i%d.%s", pictures, ext)
				put("OEBPS/"+name, x.Picture)
				fmt.Fprintf(&man, `<item id="i%d" href="%s" media-type="%s"/>`+"\n", pictures, name, x.Media)
				fmt.Fprintf(&b, "<figure><img src=\"%s\" alt=\"\"/></figure>\n", name)
			case x.Level > 0:
				fmt.Fprintf(&b, "<h%d>%s</h%d>\n", x.Level, say(x), x.Level)
			default:
				fmt.Fprintf(&b, "<p>%s</p>\n", say(x))
			}
		}
		name := fmt.Sprintf("c%d.xhtml", i+1)
		put("OEBPS/"+name, page(s.title, b.String()))
		fmt.Fprintf(&man, `<item id="c%d" href="%s" media-type="application/xhtml+xml"/>`+"\n", i+1, name)
		fmt.Fprintf(&spine, `<itemref idref="c%d"/>`, i+1)
		if s.title != "" {
			fmt.Fprintf(&nav, "<li><a href=\"%s\">%s</a></li>\n", name, esc(s.title))
		}
	}
	put("OEBPS/nav.xhtml", page("", `<nav epub:type="toc"><ol>`+nav.String()+`</ol></nav>`))
	put("OEBPS/style.css", []byte(pdfStyle))
	author := ""
	if d.Author != "" {
		author = "<dc:creator>" + esc(d.Author) + "</dc:creator>"
	}
	put("OEBPS/book.opf", []byte(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="u">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="u">protoflix-pdf</dc:identifier><dc:title>`+esc(title)+`</dc:title><dc:language>`+esc(language)+`</dc:language>`+author+`</metadata>
<manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="css" href="style.css" media-type="text/css"/>
`+man.String()+`</manifest><spine>`+spine.String()+`</spine></package>`))
	put("META-INF/container.xml", []byte(`<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="OEBPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
	if err != nil {
		return err
	}
	return z.Close()
}
