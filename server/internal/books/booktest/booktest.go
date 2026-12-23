// Package booktest makes small books for the tests: none is kept in the repository.
package booktest

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"maps"
	"slices"
	"strings"
)

// EPUB describes a book to make. Files replaces or adds entries of the archive; one
// with an empty content is left out.
type EPUB struct {
	Title, Language string
	Authors         []string
	Series          string
	Index           string
	Chapters        []string // the bodies
	Files           map[string]string
}

const xhtml = `<?xml version="1.0" encoding="utf-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>t</title>
<link rel="stylesheet" href="style.css"/></head><body>%s</body></html>`

// Build writes the archive.
func (e EPUB) Build() []byte {
	if e.Title == "" {
		e.Title = "Le Livre d’essai"
	}
	if e.Language == "" {
		e.Language = "fr"
	}
	if e.Chapters == nil {
		e.Chapters = []string{"<h1>Un</h1><p>Premier.</p>", "<h1>Deux</h1><p>Second.</p>"}
	}
	var meta, man, spine, nav strings.Builder
	for i, a := range e.Authors {
		fmt.Fprintf(&meta, `<dc:creator id="a%d">%s</dc:creator>`, i, a)
	}
	if e.Series != "" {
		fmt.Fprintf(&meta, `<meta name="calibre:series" content="%s"/><meta name="calibre:series_index" content="%s"/>`, e.Series, e.Index)
	}
	files := map[string]string{
		"META-INF/container.xml": `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="OEBPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"OEBPS/style.css":        "p { margin: 0 }",
		"OEBPS/cover.png":        string(PNG(60, 90)),
	}
	order := []string{"META-INF/container.xml", "OEBPS/book.opf", "OEBPS/nav.xhtml", "OEBPS/style.css", "OEBPS/cover.png"}
	for i, c := range e.Chapters {
		name := fmt.Sprintf("c%d.xhtml", i+1)
		files["OEBPS/"+name] = fmt.Sprintf(xhtml, c)
		order = append(order, "OEBPS/"+name)
		fmt.Fprintf(&man, `<item id="c%d" href="%s" media-type="application/xhtml+xml"/>`, i+1, name)
		fmt.Fprintf(&spine, `<itemref idref="c%d"/>`, i+1)
		fmt.Fprintf(&nav, `<li><a href="%s">Chapitre %d</a></li>`, name, i+1)
	}
	files["OEBPS/nav.xhtml"] = fmt.Sprintf(xhtml, `<nav epub:type="toc"><ol>`+nav.String()+`</ol></nav>`)
	files["OEBPS/book.opf"] = `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="u">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="u">x</dc:identifier><dc:title>` + e.Title + `</dc:title><dc:language>` + e.Language +
		`</dc:language>` + meta.String() + `</metadata><manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
<item id="css" href="style.css" media-type="text/css"/><item id="cover" href="cover.png" media-type="image/png" properties="cover-image"/>` +
		man.String() + `</manifest><spine>` + spine.String() + `</spine></package>`
	for name, data := range e.Files {
		if _, known := files[name]; !known {
			order = append(order, name)
		}
		files[name] = data
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	w, _ := z.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	_, _ = w.Write([]byte("application/epub+zip"))
	for _, name := range order {
		if files[name] == "" {
			continue
		}
		w, err := z.Create(name)
		if err != nil {
			panic(err)
		}
		_, _ = w.Write([]byte(files[name]))
	}
	if err := z.Close(); err != nil {
		panic(err)
	}
	return out.Bytes()
}

func picture(w, h int) image.Image {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.Set(x, y, color.RGBA{uint8(40 + 160*x/w), uint8(60 + 120*y/h), 120, 255})
		}
	}
	return m
}

// PNG makes a picture.
func PNG(w, h int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, picture(w, h))
	return b.Bytes()
}

// JPEG makes a picture.
func JPEG(w, h int) []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, picture(w, h), nil)
	return b.Bytes()
}

// PDF describes a file to make: pages of text, or scans.
type PDF struct {
	Title, Author string
	Pages         []string
	// Scan: the first page is only this JPEG.
	Scan []byte
	// Scans: so many pages are, over their text, which nobody sees.
	Scans int
	// Image is the whole object of the scan, in place of the JPEG; Tree is added to the
	// root of the pages.
	Image, Tree string
	// Packed: objects in a compressed stream, as recent programs write them.
	Packed bool
	// Encrypt is the content of the /Encrypt dictionary.
	Encrypt string
	// Extra objects, numbered from 100.
	Extra []string
	// Catalog is added to the document's root.
	Catalog string
	// Draw gives the content streams themselves, in place of Pages; Font the entries of
	// the font /F1.
	Draw []string
	Font string
}

// Build writes the file.
func (p PDF) Build() []byte {
	if p.Draw != nil {
		p.Pages = p.Draw
	}
	if p.Pages == nil {
		p.Pages = []string{"Page une", "Page deux", "Page trois"}
	}
	objs := map[int]string{}
	var kids strings.Builder
	n := 10
	for i, text := range p.Pages {
		content := fmt.Sprintf("BT /F1 24 Tf 72 700 Td (%s) Tj ET", text)
		if p.Draw != nil {
			content = text
		}
		res := "/Font << /F1 3 0 R >>"
		if i == 0 && p.Scan != nil {
			content, res = "q 612 0 0 792 0 0 cm /Im Do Q", "/XObject << /Im 5 0 R >>"
		}
		if i < p.Scans {
			content = fmt.Sprintf("BT 3 Tr /F1 24 Tf 72 700 Td (%s) Tj ET q 612 0 0 792 0 0 cm /Im Do Q", text)
			res = "/Font << /F1 3 0 R >> /XObject << /Im 5 0 R >>"
		}
		fmt.Fprintf(&kids, "%d 0 R ", n)
		objs[n] = fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Contents %d 0 R /Resources << %s >> >>", n+1, res)
		objs[n+1] = fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content)
		n += 2
	}
	objs[1] = "<< /Type /Catalog /Pages 2 0 R " + p.Catalog + " >>"
	objs[2] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d /MediaBox [0 0 612 792] %s >>", kids.String(), len(p.Pages), p.Tree)
	if p.Font == "" {
		p.Font = "/Subtype /Type1 /BaseFont /Helvetica"
	}
	objs[3] = "<< /Type /Font " + p.Font + " >>"
	objs[4] = fmt.Sprintf("<< /Title (%s) /Author (%s) /CreationDate (D:20030201) >>", p.Title, p.Author)
	if p.Scan != nil {
		objs[5] = fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width 612 /Height 792 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n%s\nendstream", len(p.Scan), p.Scan)
	}
	if p.Image != "" {
		objs[5] = p.Image
	}
	if p.Encrypt != "" {
		objs[6] = "<< " + p.Encrypt + " >>"
	}
	for i, o := range p.Extra {
		objs[100+i] = o
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.5\n%\xE2\xE3\xCF\xD3\n")
	nums := slices.Sorted(maps.Keys(objs))
	size := nums[len(nums)-1] + 1
	at, packed := map[int]int{}, map[int]int{}
	var head, body strings.Builder
	for _, k := range nums {
		if p.Packed && !strings.Contains(objs[k], "stream\n") && k != 6 {
			packed[k] = len(packed)
			fmt.Fprintf(&head, "%d %d ", k, body.Len())
			body.WriteString(objs[k] + " ")
			continue
		}
		at[k] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", k, objs[k])
	}
	tail := "/Root 1 0 R /Info 4 0 R"
	if p.Encrypt != "" {
		tail += " /Encrypt 6 0 R"
	}
	if !p.Packed {
		start := out.Len()
		fmt.Fprintf(&out, "xref\n0 %d\n", size)
		for k := range size {
			if o, ok := at[k]; ok {
				fmt.Fprintf(&out, "%010d 00000 n \n", o)
			} else {
				out.WriteString("0000000000 65535 f \n")
			}
		}
		fmt.Fprintf(&out, "trailer\n<< /Size %d %s >>\nstartxref\n%d\n%%%%EOF\n", size, tail, start)
		return out.Bytes()
	}
	pack := size
	at[pack] = out.Len()
	data := deflate([]byte(head.String() + body.String()))
	fmt.Fprintf(&out, "%d 0 obj\n<< /Type /ObjStm /N %d /First %d /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream\nendobj\n", pack, len(packed), head.Len(), len(data), data)
	start := out.Len()
	at[pack+1] = start
	var rows bytes.Buffer
	prev := make([]byte, 6)
	for k := range pack + 2 {
		row := make([]byte, 6)
		if i, ok := packed[k]; ok {
			row = []byte{2, 0, 0, byte(pack >> 8), byte(pack), byte(i)}
		} else if o, ok := at[k]; ok {
			row = []byte{1, byte(o >> 24), byte(o >> 16), byte(o >> 8), byte(o), 0}
		}
		rows.WriteByte(2) // PNG « up », as every program does
		for i := range row {
			rows.WriteByte(row[i] - prev[i])
		}
		prev = row
	}
	data = deflate(rows.Bytes())
	fmt.Fprintf(&out, "%d 0 obj\n<< /Type /XRef /Size %d /W [1 4 1] %s /Filter /FlateDecode /DecodeParms << /Predictor 12 /Columns 6 >> /Length %d >>\nstream\n%s\nendstream\nendobj\nstartxref\n%d\n%%%%EOF\n",
		pack+1, pack+2, tail, len(data), data, start)
	return out.Bytes()
}

func deflate(b []byte) []byte {
	var out bytes.Buffer
	z := zlib.NewWriter(&out)
	_, _ = z.Write(b)
	_ = z.Close()
	return out.Bytes()
}
