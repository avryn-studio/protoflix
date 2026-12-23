package epub

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"golang.org/x/net/html"
)

// node is a small XML tree, for the book's own files (never its chapters).
type node struct {
	name     string
	attr     map[string]string
	text     string // its own text and its descendants', up to maxNodeText
	buf      []byte
	children []*node
}

const (
	maxNodes    = 200000
	maxNodeText = 64 << 10
	maxAllText  = 32 << 20 // of a document, each level counted
)

func (n *node) add(s []byte) {
	if len(n.buf)+len(s) <= maxNodeText {
		n.buf = append(n.buf, s...)
	}
}

// close gives an element its text, and its parent a copy. left is what may still be
// copied for the document: nested elements would otherwise each keep the same text.
func (n *node) close(up *node, left *int) {
	if *left -= len(n.buf); *left < 0 {
		n.buf = nil
		return
	}
	up.add(n.buf)
	n.text, n.buf = string(n.buf), nil
}

// decoder reads XML leniently. encoding/xml never loads a DTD nor an external entity,
// and leaves an entity the document defines as it is written: no bomb, no file read.
func decoder(data []byte) *xml.Decoder {
	d := xml.NewDecoder(bytes.NewReader(toUTF8(data)))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil } // already converted
	return d
}

var encodingRe = regexp.MustCompile(`^<\?xml[^>]*encoding\s*=\s*["']([A-Za-z0-9._-]+)["']`)

var (
	metaRe = regexp.MustCompile(`(?i)<meta\s[^>]{0,200}charset\s*=\s*["']?([A-Za-z0-9._-]+)`)
	cssRe  = regexp.MustCompile(`^@charset "([A-Za-z0-9._-]+)"`)
)

// charsets are the one-byte encodings of older books, by the name a document gives. As browsers do,
// what says ISO-8859-1 or ASCII is read as windows-1252: its quotes and its œ are there.
var charsets = func() map[string]*charmap.Charmap {
	out := map[string]*charmap.Charmap{"koi8-r": charmap.KOI8R, "koi8-u": charmap.KOI8U, "macintosh": charmap.Macintosh}
	for _, e := range charmap.All {
		if c, ok := e.(*charmap.Charmap); ok {
			name := strings.ToLower(c.String())
			if strings.HasPrefix(name, "iso 8859-") || strings.HasPrefix(name, "windows 125") {
				out[strings.Replace(name, " ", "-", 1)] = c
			}
		}
	}
	for _, name := range []string{"iso-8859-1", "latin1", "us-ascii", "ascii", "cp1252"} {
		out[name] = charmap.Windows1252
	}
	return out
}()

// toUTF8 converts UTF-16 documents and those of older books; what is broken in others is replaced.
func toUTF8(b []byte) []byte {
	switch {
	case len(b) >= 2 && (b[0] == 0xFE && b[1] == 0xFF || b[0] == 0xFF && b[1] == 0xFE):
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			if b[0] == 0xFE {
				u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
			} else {
				u = append(u, uint16(b[i+1])<<8|uint16(b[i]))
			}
		}
		return []byte(string(utf16.Decode(u)))
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		b = b[3:]
	}
	if utf8.Valid(b) {
		return b
	}
	for _, re := range []*regexp.Regexp{encodingRe, metaRe, cssRe} {
		m := re.FindSubmatch(b[:min(len(b), 1024)])
		if m == nil {
			continue
		}
		if table := charsets[strings.ToLower(string(m[1]))]; table != nil {
			if out, err := table.NewDecoder().Bytes(b); err == nil {
				return out
			}
		}
	}
	return bytes.ToValidUTF8(b, []byte("\uFFFD"))
}

func parseXML(data []byte) (*node, error) {
	d := decoder(data)
	root := &node{}
	stack := []*node{root}
	count, left := 0, maxAllText
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if len(root.children) > 0 && count > 1 {
				break // a broken end does not lose what was read
			}
			return nil, ErrInvalid
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if count++; count > maxNodes || len(stack) > maxDepth {
				return nil, ErrTooLarge
			}
			n := &node{name: strings.ToLower(t.Name.Local), attr: map[string]string{}}
			for _, a := range t.Attr {
				n.attr[strings.ToLower(a.Name.Local)] = a.Value
			}
			top := stack[len(stack)-1]
			top.children = append(top.children, n)
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 1 {
				n := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				n.close(stack[len(stack)-1], &left)
			}
		case xml.CharData:
			if top := stack[len(stack)-1]; len(stack) > 1 {
				top.add(t)
			}
		}
	}
	for ; len(stack) > 1; stack = stack[:len(stack)-1] {
		stack[len(stack)-1].close(stack[len(stack)-2], &left)
	}
	return root, nil
}

// find walks the tree, first levels first, and returns the elements of this name.
func (n *node) find(name string) []*node {
	var out []*node
	var walk func(*node)
	walk = func(x *node) {
		for _, c := range x.children {
			if c.name == name {
				out = append(out, c)
			}
			walk(c)
		}
	}
	walk(n)
	return out
}

func (n *node) first(name string) *node {
	if l := n.find(name); len(l) > 0 {
		return l[0]
	}
	return nil
}

func oneLine(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > limit {
		s = strings.TrimSpace(string(r[:limit]))
	}
	return s
}

func (b *Book) packagePath() (string, error) {
	data, err := b.read("META-INF/container.xml", maxDocument)
	if err != nil {
		if _, ok := errors.AsType[*ProtectedError](err); ok || errors.Is(err, ErrTooLarge) {
			return "", err
		}
		return "", ErrInvalid
	}
	doc, err := parseXML(data)
	if err != nil {
		return "", err
	}
	for _, r := range doc.find("rootfile") {
		if p := r.attr["full-path"]; safePath(p) && b.files[p] != nil {
			return p, nil
		}
	}
	return "", ErrInvalid
}

// Algorithms that only scramble embedded fonts: the text is free to read. Those fonts
// are left out, never unscrambled.
var fontObfuscation = map[string]bool{"http://www.idpf.org/2008/embedding": true, "http://ns.adobe.com/pdf/enc#RC": true}

// protection says whether the book is locked, and lists its scrambled fonts.
func (b *Book) protection() (map[string]bool, error) {
	scheme := "unknown"
	switch {
	case b.files["META-INF/license.lcpl"] != nil:
		return nil, &ProtectedError{Scheme: "lcp"}
	case b.files["META-INF/sinf.xml"] != nil:
		return nil, &ProtectedError{Scheme: "apple"}
	case b.files["META-INF/rights.xml"] != nil:
		scheme = "adobe"
	}
	if b.files["META-INF/encryption.xml"] == nil {
		return nil, nil
	}
	data, err := b.read("META-INF/encryption.xml", maxDocument)
	if err != nil {
		return nil, err
	}
	doc, err := parseXML(data)
	if err != nil {
		return nil, &ProtectedError{Scheme: scheme}
	}
	hidden := map[string]bool{}
	for _, e := range doc.find("encrypteddata") {
		m, ref := e.first("encryptionmethod"), e.first("cipherreference")
		if m == nil || ref == nil || !fontObfuscation[m.attr["algorithm"]] {
			return nil, &ProtectedError{Scheme: scheme}
		}
		if p, _, ok := b.resolve("x", ref.attr["uri"]); ok {
			hidden[p] = true
		}
	}
	return hidden, nil
}

func (b *Book) readPackage(opf string, hidden map[string]bool) error {
	data, err := b.read(opf, maxDocument)
	if err != nil {
		return err
	}
	doc, err := parseXML(data)
	if err != nil {
		return err
	}
	man, sp := doc.first("manifest"), doc.first("spine")
	if man == nil || sp == nil {
		return ErrInvalid
	}
	for _, c := range man.children {
		if c.name != "item" || len(b.items) >= maxEntries {
			continue
		}
		p, _, ok := b.resolve(opf, c.attr["href"])
		if !ok {
			continue // remote: never loaded
		}
		it := item{id: c.attr["id"], path: p, media: c.attr["media-type"], properties: strings.Fields(c.attr["properties"]),
			fallback: c.attr["fallback"], hidden: hidden[p]}
		if _, dup := b.byPath[p]; !dup {
			b.byPath[p] = len(b.items)
		}
		if _, dup := b.byID[it.id]; !dup {
			b.byID[it.id] = len(b.items)
		}
		b.items = append(b.items, it)
		if slices.Contains(it.properties, "nav") && b.nav == "" {
			b.nav = p
		}
	}
	for _, c := range sp.children {
		if c.name != "itemref" {
			continue
		}
		n, ok := b.byID[c.attr["idref"]]
		for hops := 0; ok && !isDocument(b.items[n].media) && b.items[n].fallback != "" && hops < 8; hops++ {
			n, ok = b.byID[b.items[n].fallback]
		}
		if !ok || !isDocument(b.items[n].media) || b.files[b.items[n].path] == nil {
			continue
		}
		if len(b.spine) >= maxSpine {
			return ErrTooLarge
		}
		if _, dup := b.chapter[b.items[n].path]; !dup {
			b.chapter[b.items[n].path] = len(b.spine)
		}
		b.spine = append(b.spine, n)
	}
	if len(b.spine) == 0 {
		return ErrInvalid
	}
	b.RTL = strings.EqualFold(sp.attr["page-progression-direction"], "rtl")
	if b.nav == "" {
		if n, ok := b.byID[sp.attr["toc"]]; ok {
			b.nav = b.items[n].path
		}
	}
	if b.nav == "" {
		for _, it := range b.items {
			if it.media == "application/x-dtbncx+xml" {
				b.nav = it.path
			}
		}
	}
	var meta []*node
	if m := doc.first("metadata"); m != nil {
		meta = m.children
		for _, c := range m.children { // OEB 1: dc-metadata inside metadata
			if c.name == "dc-metadata" || c.name == "x-metadata" {
				meta = append(meta, c.children...)
			}
		}
	}
	b.Meta = metadataOf(meta)
	b.findCover(meta, doc, opf)
	for _, m := range meta {
		if m.name == "meta" && m.attr["property"] == "rendition:layout" && strings.TrimSpace(m.text) == "pre-paginated" {
			b.Fixed = true
		}
	}
	return nil
}

func isDocument(media string) bool {
	return media == "application/xhtml+xml" || media == "text/html" || media == "text/x-oeb1-document" || media == "application/xml"
}

// ParseOPF reads the metadata of a lone OPF file, as Calibre leaves beside a book.
func ParseOPF(r io.Reader) (Metadata, error) {
	data, err := io.ReadAll(io.LimitReader(r, 4<<20+1))
	if err != nil {
		return Metadata{}, err
	}
	if len(data) > 4<<20 {
		return Metadata{}, ErrTooLarge
	}
	doc, err := parseXML(data)
	if err != nil {
		return Metadata{}, err
	}
	m := doc.first("metadata")
	if m == nil {
		return Metadata{}, ErrInvalid
	}
	return metadataOf(m.children), nil
}

var (
	yearRe = regexp.MustCompile(`^\d{4}(-\d{2}(-\d{2})?)?`)
	isbnRe = regexp.MustCompile(`^(97[89]\d{10}|\d{9}[\dXx])$`)
)

func metadataOf(meta []*node) Metadata {
	var out Metadata
	refines := map[string]map[string]string{} // id → property → value
	named := map[string]string{}
	for _, m := range meta {
		if m.name != "meta" {
			continue
		}
		if n := m.attr["name"]; n != "" && named[n] == "" {
			named[n] = m.attr["content"]
		}
		if p := m.attr["property"]; p != "" {
			ref := strings.TrimPrefix(m.attr["refines"], "#")
			if refines[ref] == nil {
				refines[ref] = map[string]string{}
			}
			if refines[ref][p] == "" {
				refines[ref][p] = strings.TrimSpace(m.text)
			}
		}
	}
	for _, m := range meta {
		text := oneLine(m.text, 300)
		ref := refines[m.attr["id"]]
		if m.attr["id"] == "" {
			ref = nil
		}
		if text == "" {
			continue
		}
		switch m.name {
		case "title":
			if out.Title == "" || ref["title-type"] == "main" {
				out.Title = text
			}
		case "creator":
			role := m.attr["role"]
			if role == "" {
				role = ref["role"]
			}
			if (role == "" || role == "aut") && len(out.Authors) < 20 {
				sort := m.attr["file-as"]
				if sort == "" {
					sort = ref["file-as"]
				}
				out.Authors = append(out.Authors, Author{Name: text, SortName: oneLine(sort, 300)})
			}
		case "language":
			if out.Language == "" && len(text) <= 35 {
				out.Language = text
			}
		case "publisher":
			if out.Publisher == "" {
				out.Publisher = text
			}
		case "date":
			if d := yearRe.FindString(text); d != "" && d[:4] != "0101" && (out.Published == "" || m.attr["event"] == "publication") {
				out.Published = d
			}
		case "description":
			if out.Synopsis == "" {
				out.Synopsis = plainText(m.text, 5000)
			}
		case "subject":
			if len(out.Subjects) < 30 && !slices.Contains(out.Subjects, text) {
				out.Subjects = append(out.Subjects, oneLine(text, 80))
			}
		case "identifier":
			s := strings.ToLower(text)
			s = strings.NewReplacer("urn:isbn:", "", "isbn:", "", "-", "", " ", "").Replace(s)
			if out.ISBN == "" && isbnRe.MatchString(s) {
				out.ISBN = strings.ToUpper(s)
			}
		}
	}
	out.Series = oneLine(named["calibre:series"], 300)
	index := named["calibre:series_index"]
	if out.Series == "" {
		for _, m := range meta {
			if m.name == "meta" && m.attr["property"] == "belongs-to-collection" && m.attr["id"] != "" {
				if r := refines[m.attr["id"]]; r["collection-type"] == "" || r["collection-type"] == "series" {
					out.Series, index = oneLine(m.text, 300), r["group-position"]
					break
				}
			}
		}
	}
	if out.Series != "" {
		if f, err := strconv.ParseFloat(strings.TrimSpace(index), 64); err == nil && f >= 0 && f < 100000 {
			out.SeriesIndex = &f
		}
	}
	return out
}

// plainText keeps the words of a description, often written in HTML.
func plainText(s string, limit int) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var out strings.Builder
loop:
	for out.Len() < 4*limit {
		switch z.Next() {
		case html.ErrorToken:
			break loop
		case html.TextToken:
			out.Write(z.Text())
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "p", "br", "div", "li", "h1", "h2", "h3":
				out.WriteString("\n")
			}
		}
	}
	var lines []string
	for _, l := range strings.Split(html.UnescapeString(out.String()), "\n") {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			lines = append(lines, l)
		}
	}
	t := strings.Join(lines, "\n")
	if r := []rune(t); len(r) > limit {
		t = strings.TrimSpace(string(r[:limit])) + "…"
	}
	return t
}

func (b *Book) findCover(meta []*node, doc *node, opf string) {
	for _, it := range b.items {
		if slices.Contains(it.properties, "cover-image") {
			b.coverRef = it.path
			return
		}
	}
	for _, m := range meta {
		if m.name == "meta" && m.attr["name"] == "cover" {
			n, ok := b.byID[m.attr["content"]]
			if ok && strings.HasPrefix(b.items[n].media, "image/") {
				b.coverRef = b.items[n].path
				return
			}
		}
	}
	if g := doc.first("guide"); g != nil {
		for _, r := range g.children {
			if p, _, ok := b.resolve(opf, r.attr["href"]); ok && strings.EqualFold(r.attr["type"], "cover") && b.resourceAt(p) >= 0 {
				b.coverRef = p
				return
			}
		}
	}
}

// readTOC reads the navigation document (EPUB 3) or the NCX (EPUB 2). A book without a
// readable one has an empty table.
func (b *Book) readTOC() {
	if b.nav == "" {
		return
	}
	data, err := b.read(b.nav, maxDocument)
	if err != nil {
		return
	}
	doc, err := parseXML(data)
	if err != nil {
		return
	}
	left := maxTOC
	if m := doc.first("navmap"); m != nil {
		b.TOC = b.ncx(m, 0, &left)
		return
	}
	navs := doc.find("nav")
	for _, n := range navs {
		if n.attr["type"] == "toc" || len(navs) == 1 {
			if ol := n.first("ol"); ol != nil {
				b.TOC = b.navList(ol, 0, &left)
			}
			return
		}
	}
}

func (b *Book) entry(title, ref string) TOCEntry {
	e := TOCEntry{Title: oneLine(title, 300), Chapter: -1}
	if ref == "" {
		return e
	}
	if p, frag, ok := b.resolve(b.nav, ref); ok {
		if n, ok := b.chapter[p]; ok {
			e.Chapter, e.Anchor = n, frag
		}
	}
	return e
}

func (b *Book) ncx(n *node, depth int, left *int) []TOCEntry {
	var out []TOCEntry
	for _, c := range n.children {
		if c.name != "navpoint" || *left <= 0 || depth > 7 {
			continue
		}
		*left--
		var title, ref string
		for _, x := range c.children {
			switch x.name {
			case "navlabel":
				title = x.text
			case "content":
				ref = x.attr["src"]
			}
		}
		e := b.entry(title, ref)
		e.Children = b.ncx(c, depth+1, left)
		if e.Title != "" {
			out = append(out, e)
		}
	}
	return out
}

func (b *Book) navList(ol *node, depth int, left *int) []TOCEntry {
	var out []TOCEntry
	for _, li := range ol.children {
		if li.name != "li" || *left <= 0 || depth > 7 {
			continue
		}
		*left--
		var e TOCEntry
		for _, x := range li.children {
			switch x.name {
			case "a", "span":
				if e.Title == "" {
					e = b.entry(x.text, x.attr["href"])
				}
			case "ol":
				e.Children = b.navList(x, depth+1, left)
			}
		}
		if e.Title != "" {
			out = append(out, e)
		}
	}
	return out
}
