package epub

import (
	"bytes"
	"encoding/xml"
	"errors"
	"html"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"
)

// SanitizerVersion changes when the text of a chapter could come out differently:
// places in a book count its characters.
const SanitizerVersion = 1

// Chapter is a document of the book, safe to show: only known elements and
// attributes, no script, no form, no address. Pictures are numbers to ask Resource
// for (data-res), links are places in the book (data-chapter, data-anchor) or an
// address to confirm (data-external).
type Chapter struct {
	HTML   string   `json:"html"`
	Styles []string `json:"styles"`
	// Resources are the pictures and fonts it uses; Pictures, those of its text.
	Resources []int  `json:"resources"`
	Pictures  []int  `json:"-"`
	BodyClass string `json:"body_class,omitempty"`
	Language  string `json:"language,omitempty"`
	Direction string `json:"direction,omitempty"`
	// Width and Height of a page laid out by the publisher.
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
	// Length of its text in UTF-16 units, as a browser counts.
	Length int `json:"length"`
	// Text, for the search, and where each identifier stands in it.
	Text    string         `json:"-"`
	Anchors map[string]int `json:"-"`
}

// AnchorPrefix keeps the book's identifiers apart from those of the page showing it.
const AnchorPrefix = "b-"

var allowed = set(`a abbr address article aside b bdi bdo blockquote br caption center cite code col colgroup dd del details dfn div dl dt em
figcaption figure footer h1 h2 h3 h4 h5 h6 header hgroup hr i img ins kbd li main mark nav ol p pre q rp rt ruby s samp section small span
strong sub summary sup table tbody td tfoot th thead time tr tt u ul var wbr big font`)

// Dropped with all they hold.
var dropped = set(`script style template iframe frame frameset noframes embed applet audio video source track canvas noscript head title base link
meta input button select textarea option optgroup datalist keygen param dialog slot portal foreignobject annotation annotation-xml
animate animatemotion animatetransform set mpath use handler listener`)

var void = set(`br hr img col wbr`)

var svgAllowed = set(`svg g path rect circle ellipse line polyline polygon text tspan defs lineargradient radialgradient stop clippath desc`)

var svgCase = map[string]string{"lineargradient": "linearGradient", "radialgradient": "radialGradient", "clippath": "clipPath"}

var svgAttr = map[string]string{"viewbox": "viewBox", "preserveaspectratio": "preserveAspectRatio", "gradientunits": "gradientUnits",
	"gradienttransform": "gradientTransform"}

var svgPlain = set(`x y x1 y1 x2 y2 cx cy r rx ry fx fy d points width height transform fill stroke stroke-width stroke-linecap stroke-linejoin
stroke-dasharray stroke-miterlimit fill-rule fill-opacity stroke-opacity opacity offset stop-color stop-opacity font-size font-family font-weight
font-style text-anchor dx dy rotate clip-rule`)

var mathAllowed = set(`math mrow mi mo mn ms mtext mspace msup msub msubsup mfrac msqrt mroot munder mover munderover mtable mtr mtd mstyle
mpadded mphantom mmultiscripts mprescripts none semantics menclose mfenced`)

var mathPlain = set(`display mathvariant stretchy fence separator lspace rspace accent accentunder linethickness columnalign rowalign open close
separators notation width height depth displaystyle scriptlevel movablelimits largeop symmetric columnspan rowspan`)

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

type attr struct{ name, value string }

type frame struct {
	end  string // what closes it, "" when nothing was written
	name string
	kind byte // 'h' HTML, 's' SVG, 'm' MathML
}

type cleaner struct {
	b      *Book
	path   string
	depth  int
	out    strings.Builder
	text   strings.Builder
	length int
	stack  []frame
	skip   int // inside a dropped element: how deep
	inHead int
	c      Chapter
	res    map[int]bool
	sheets []string
	style  *strings.Builder
	fresh  bool // right after <pre>: a browser drops the first line break
	size   int
	body   bool // the document has one
	bare   bool // the text alone is wanted: no style sheet read
	loads  int
}

// Chapter returns a document of the reading order, cleaned.
func (b *Book) Chapter(n int) (Chapter, error) { return b.clean(n, false) }

func (b *Book) clean(n int, bare bool) (Chapter, error) {
	if n < 0 || n >= len(b.spine) {
		return Chapter{}, ErrNotFound
	}
	it := b.items[b.spine[n]]
	data, err := b.read(it.path, maxDocument)
	if err != nil {
		return Chapter{}, err
	}
	data = toUTF8(data)
	c := newCleaner(b, it.path, bare)
	if !c.xml(data) {
		// Not well formed: read as a browser would.
		c = newCleaner(b, it.path, bare)
		if err := c.html(data); err != nil {
			return Chapter{}, err
		}
	}
	if c.size > maxDocument*2 {
		return Chapter{}, ErrTooLarge
	}
	c.finish()
	return c.c, nil
}

func newCleaner(b *Book, p string, bare bool) *cleaner {
	return &cleaner{b: b, path: p, bare: bare, res: map[int]bool{}, c: Chapter{Anchors: map[string]int{}}}
}

func (c *cleaner) finish() {
	for len(c.stack) > 0 {
		c.close()
	}
	c.c.HTML, c.c.Text, c.c.Length = c.out.String(), c.text.String(), c.length
	c.c.Styles = []string{}
	budget := 4 << 20
	for _, s := range c.sheets {
		if budget -= len(s); budget < 0 {
			break
		}
		c.c.Styles = append(c.c.Styles, s)
	}
	c.c.Resources = make([]int, 0, len(c.res))
	for r := range c.res {
		c.c.Resources = append(c.c.Resources, r)
	}
	slices.Sort(c.c.Resources)
}

func (c *cleaner) xml(data []byte) bool {
	d := decoder(data)
	d.Strict = true // else an unclosed <br> would swallow the rest
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return c.body
		}
		if err != nil || c.size > maxDocument*2 {
			return c.size > maxDocument*2
		}
		switch t := tok.(type) {
		case xml.StartElement:
			as := make([]attr, 0, len(t.Attr))
			for _, a := range t.Attr {
				as = append(as, attr{strings.ToLower(a.Name.Local), a.Value})
			}
			if len(c.stack)+c.skip > maxDepth {
				return false
			}
			c.open(strings.ToLower(t.Name.Local), as)
		case xml.EndElement:
			c.close()
		case xml.CharData:
			c.chars(string(t))
		}
	}
}

func (c *cleaner) html(data []byte) error {
	doc, err := xhtml.Parse(bytes.NewReader(data)) // bounds its own depth
	if err != nil {
		return ErrInvalid
	}
	var walk func(n *xhtml.Node, depth int) error
	walk = func(n *xhtml.Node, depth int) error {
		if depth > maxDepth || c.size > maxDocument*2 {
			return ErrTooLarge
		}
		switch n.Type {
		case xhtml.TextNode:
			c.chars(n.Data)
			return nil
		case xhtml.ElementNode:
			as := make([]attr, 0, len(n.Attr))
			for _, a := range n.Attr {
				k := a.Key
				if i := strings.LastIndexByte(k, ':'); i >= 0 {
					k = k[i+1:]
				}
				as = append(as, attr{strings.ToLower(k), a.Val})
			}
			c.open(strings.ToLower(n.Data), as)
			defer c.close()
		case xhtml.DocumentNode:
		default:
			return nil // comments, doctype
		}
		for x := n.FirstChild; x != nil; x = x.NextSibling {
			if err := walk(x, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(doc, 0)
}

func get(as []attr, name string) string {
	for _, a := range as {
		if a.name == name {
			return a.value
		}
	}
	return ""
}

func (c *cleaner) kind() byte {
	if len(c.stack) == 0 {
		return 'h'
	}
	return c.stack[len(c.stack)-1].kind
}

func (c *cleaner) push(end, name string, kind byte) {
	c.stack = append(c.stack, frame{end, name, kind})
}

func (c *cleaner) open(name string, as []attr) {
	if c.skip > 0 {
		c.skip++
		return
	}
	c.fresh = false
	switch name {
	case "html":
		c.language(as)
		c.push("", name, 'h')
		return
	case "head":
		c.inHead++
		c.push("", name, 'h')
		return
	case "body":
		c.body = true
		c.language(as)
		c.c.BodyClass = classes(get(as, "class"))
		if s := cleanStyle(get(as, "style")); s != "" {
			c.sheets = append(c.sheets, "body{"+s+"}")
		}
		c.anchor(as)
		c.push("", name, 'h')
		return
	case "link":
		if strings.Contains(" "+strings.ToLower(get(as, "rel"))+" ", " stylesheet ") && !strings.Contains(strings.ToLower(get(as, "rel")), "alternate") {
			if p, _, ok := c.b.resolve(c.path, get(as, "href")); ok {
				c.sheet(p, 0)
			}
		}
		c.skip = 1
		return
	case "style":
		c.style = &strings.Builder{}
		c.skip = 1
		return
	case "meta":
		if strings.EqualFold(get(as, "name"), "viewport") {
			c.c.Width, c.c.Height = viewport(get(as, "content"))
		}
		c.skip = 1
		return
	}
	if dropped[name] || c.inHead > 0 {
		c.skip = 1
		return
	}
	switch k := c.kind(); {
	case k == 's' || name == "svg":
		c.svg(name, as)
		return
	case k == 'm' || name == "math":
		if !mathAllowed[name] {
			c.skip = 1
			return
		}
		c.write("<" + name)
		for _, a := range as {
			if mathPlain[a.name] && len(a.value) < 100 {
				c.attr(a.name, a.value)
			}
		}
		c.write(">")
		c.push("</"+name+">", name, 'm')
		return
	}
	if !allowed[name] {
		c.anchor(as)
		c.push("", name, 'h') // an unknown element: what it holds stays
		return
	}
	if name == "img" {
		c.picture(get(as, "src"), get(as, "alt"), as)
		c.push("", name, 'h')
		return
	}
	c.write("<" + name)
	c.common(as)
	switch name {
	case "a":
		c.link(get(as, "href"))
	case "ol":
		for _, a := range as {
			if a.name == "start" && number(a.value) || a.name == "type" && len(a.value) == 1 && strings.Contains("1aAiI", a.value) {
				c.attr(a.name, a.value)
			}
		}
	case "li":
		if v := get(as, "value"); number(v) {
			c.attr("value", v)
		}
	case "td", "th", "col", "colgroup":
		for _, k := range []string{"colspan", "rowspan", "span"} {
			if v := get(as, k); number(v) && len(v) < 5 {
				c.attr(k, v)
			}
		}
	}
	c.write(">")
	if void[name] {
		c.push("", name, 'h')
		return
	}
	c.fresh = name == "pre"
	c.push("</"+name+">", name, 'h')
}

func (c *cleaner) close() {
	if c.skip > 0 {
		if c.skip--; c.skip == 0 && c.style != nil {
			if !c.bare {
				c.sheets = append(c.sheets, c.css(c.path, c.style.String()))
			}
			c.style = nil
		}
		return
	}
	if len(c.stack) == 0 {
		return
	}
	f := c.stack[len(c.stack)-1]
	c.stack = c.stack[:len(c.stack)-1]
	if f.name == "head" {
		c.inHead--
	}
	c.write(f.end)
}

func (c *cleaner) write(s string) { c.size += len(s); c.out.WriteString(s) }

func (c *cleaner) attr(name, value string) {
	c.write(" " + name + `="` + html.EscapeString(value) + `"`)
}

func (c *cleaner) chars(s string) {
	if c.style != nil {
		if c.style.Len() < 2<<20 {
			c.style.WriteString(s)
		}
		return
	}
	if c.skip > 0 || c.inHead > 0 || s == "" || !c.inBody() {
		return
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	s = strings.Map(func(r rune) rune {
		if r == 0 || (r < 32 && r != '\n' && r != '\t') || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	if c.fresh && strings.HasPrefix(s, "\n") {
		c.write("\n") // the one a browser drops
	}
	c.fresh = false
	c.write(html.EscapeString(s))
	c.text.WriteString(s)
	c.length += UTF16Len(s)
}

// inBody: the text between <html> and <body> is only layout.
func (c *cleaner) inBody() bool {
	for _, f := range c.stack {
		if f.name == "body" {
			return true
		}
	}
	return false
}

// UTF16Len counts a text as browsers do.
func UTF16Len(s string) int {
	n := 0
	for _, r := range s {
		if n++; r > 0xFFFF {
			n++
		}
	}
	return n
}

func (c *cleaner) language(as []attr) {
	if l := get(as, "lang"); l != "" && c.c.Language == "" && langRe.MatchString(l) {
		c.c.Language = l
	}
	if d := strings.ToLower(get(as, "dir")); d == "rtl" || d == "ltr" {
		c.c.Direction = d
	}
}

var (
	langRe  = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8}){0,4}$`)
	numRe   = regexp.MustCompile(`^\d{1,6}$`)
	sizeRe  = regexp.MustCompile(`^\d{1,5}(px|%)?$`)
	viewRe  = regexp.MustCompile(`(width|height)\s*=\s*(\d{2,5})`)
	classRe = regexp.MustCompile(`^[\p{L}\p{N}_-]{1,100}$`)
)

func number(s string) bool { return numRe.MatchString(s) }

func viewport(s string) (w, h int) {
	for _, m := range viewRe.FindAllStringSubmatch(strings.ToLower(s), 4) {
		n, _ := strconv.Atoi(m[2])
		if m[1] == "width" {
			w = n
		} else {
			h = n
		}
	}
	return w, h
}

func classes(s string) string {
	var out []string
	for _, f := range strings.Fields(s) {
		if classRe.MatchString(f) && len(out) < 20 {
			out = append(out, f)
		}
	}
	return strings.Join(out, " ")
}

// anchor remembers where an identifier stands, and gives it back prefixed.
func (c *cleaner) anchor(as []attr) string {
	v := get(as, "id")
	if v == "" {
		v = get(as, "name")
	}
	if v == "" || len(v) > 300 || strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return ""
	}
	if _, dup := c.c.Anchors[v]; dup {
		return ""
	}
	c.c.Anchors[v] = c.length
	return v
}

func (c *cleaner) common(as []attr) {
	if v := c.anchor(as); v != "" {
		c.attr("id", AnchorPrefix+v)
	}
	if v := classes(get(as, "class")); v != "" {
		c.attr("class", v)
	}
	if v := get(as, "lang"); langRe.MatchString(v) {
		c.attr("lang", v)
	}
	if v := strings.ToLower(get(as, "dir")); v == "rtl" || v == "ltr" || v == "auto" {
		c.attr("dir", v)
	}
	if v := get(as, "title"); v != "" && len(v) < 1000 {
		c.attr("title", v)
	}
	if v := cleanStyle(get(as, "style")); v != "" {
		c.attr("style", v)
	}
	for _, a := range as { // epub:type, for the notes
		if a.name == "type" && (strings.Contains(a.value, "noteref") || strings.Contains(a.value, "footnote") || strings.Contains(a.value, "endnote")) {
			c.attr("data-type", oneLine(a.value, 60))
			break
		}
	}
}

func (c *cleaner) link(ref string) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return
	}
	if p, frag, ok := c.b.resolve(c.path, ref); ok {
		if n, in := c.b.chapter[p]; in {
			c.attr("href", "#")
			c.attr("data-chapter", strconv.Itoa(n))
			if frag != "" {
				c.attr("data-anchor", frag)
			}
		}
		return
	}
	low := strings.ToLower(ref)
	if (strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://")) && len(ref) < 2000 {
		c.attr("href", "#")
		c.attr("data-external", ref)
	}
}

func (c *cleaner) picture(src, alt string, as []attr) {
	n := -1
	if p, _, ok := c.b.resolve(c.path, src); ok {
		n = c.b.resourceAt(p)
	}
	alt = oneLine(alt, 1000)
	if n < 0 {
		if alt != "" { // its description stands for it; not counted in the text
			c.write(`<span class="pf-missing" role="img"`)
			c.attr("aria-label", alt)
			c.write("></span>")
		}
		return
	}
	c.res[n] = true
	c.c.Pictures = append(c.c.Pictures, n)
	c.write("<img")
	c.common(as)
	c.attr("data-res", strconv.Itoa(n))
	c.attr("alt", alt)
	for _, k := range []string{"width", "height"} {
		if v := get(as, k); sizeRe.MatchString(v) {
			c.attr(k, strings.TrimSuffix(v, "px"))
		}
	}
	c.write(">")
}

// svg keeps the shapes. A picture inside is shown as a plain picture: most covers are
// one image wrapped in an SVG.
func (c *cleaner) svg(name string, as []attr) {
	if name == "image" {
		// Out of the drawing: closed before the picture, never reopened.
		for i := len(c.stack) - 1; i >= 0 && c.stack[i].kind == 's'; i-- {
			c.write(c.stack[i].end)
			c.stack[i].end = ""
		}
		c.picture(get(as, "href"), "", nil)
		c.push("", name, 's')
		return
	}
	if !svgAllowed[name] || (name != "svg" && c.closedSVG()) {
		c.skip = 1
		return
	}
	tag := name
	if t := svgCase[name]; t != "" {
		tag = t
	}
	c.write("<" + tag)
	if name == "svg" {
		if v := classes(get(as, "class")); v != "" {
			c.attr("class", v)
		}
	}
	for _, a := range as {
		n := a.name
		if v := svgAttr[n]; v != "" {
			n = v
		} else if !svgPlain[n] {
			if n != "id" || !classRe.MatchString(a.value) {
				continue
			}
			c.attr("id", AnchorPrefix+a.value) // gradients
			continue
		}
		if len(a.value) > 200000 {
			continue
		}
		low := strings.ToLower(a.value)
		if m := localPaint.FindStringSubmatch(a.value); m != nil {
			c.attr(n, "url(#"+AnchorPrefix+m[1]+")")
		} else if !strings.Contains(low, "url") && !strings.ContainsAny(a.value, `\<>`) {
			c.attr(n, a.value)
		}
	}
	c.write(">")
	c.push("</"+tag+">", name, 's')
}

var localPaint = regexp.MustCompile(`^url\(['"]?#([\p{L}\p{N}_-]{1,100})['"]?\)$`)

func (c *cleaner) closedSVG() bool {
	for i := len(c.stack) - 1; i >= 0 && c.stack[i].kind == 's'; i-- {
		if c.stack[i].end != "" {
			return false
		}
	}
	return true
}
