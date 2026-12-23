package epub

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

/*
 A book in another language (ADR 0076).

 Passages lists its texts, Rewrite writes the same book with other texts in their place.
 Both walk the documents the same way, by byte offsets in the original: whatever is not
 a passage (tags, classes, pictures, links, style sheets) is copied as it is.

 A passage is the text between two blocks. What it holds inside (emphasis, a link, a note
 call, a picture) is written <1>…</1> or <2/>, the same marks being expected in return.
*/

// Kinds of passages.
const (
	KindText    = "text"
	KindHeading = "heading"
	KindTitle   = "title" // the book's own
	KindTOC     = "toc"
)

// Passage is a text to translate.
type Passage struct {
	Kind    string
	Chapter int // in the reading order, -1 outside it
	Text    string
}

// piece is a passage with its place in a document.
type piece struct {
	Passage
	from, to int
	marks    []mark
	pre      bool
}

// mark is what <n>, </n> and <n/> stand for: tags as the book writes them.
type mark struct{ open, close string }

// Elements that live inside a sentence; any other one starts a new passage.
var inline = set(`a abbr acronym b bdi bdo big cite del dfn em font i ins mark q rb ruby s small span strike strong sub sup time u
img br wbr`)

// Kept whole, never read: what a program or a formula says has no language.
var whole = set(`code kbd samp var tt svg math rt rp audio video canvas object`)

// Blocks left alone with all they hold.
var untouched = set(`head script style template iframe noscript textarea select`)

const (
	tokText = iota
	tokOpen
	tokClose
	tokVoid
)

type token struct {
	kind     int
	name     string
	from, to int
}

// textOf reads a text of the source: entities resolved, runs of blanks made one.
func textOf(raw string, pre bool) string {
	s := strings.ReplaceAll(html.UnescapeString(raw), "\u00ad", "")
	if pre {
		return strings.ReplaceAll(s, "\r\n", "\n")
	}
	var out strings.Builder
	gap := false
	for _, r := range s {
		if r == ' ' || r == '\n' || r == '\t' || r == '\r' || r == '\f' {
			gap = true
			continue
		}
		if gap {
			out.WriteByte(' ')
			gap = false
		}
		out.WriteRune(r)
	}
	if gap {
		out.WriteByte(' ')
	}
	return out.String()
}

func hasLetter(s string) bool { return strings.IndexFunc(s, unicode.IsLetter) >= 0 }

var markRe = regexp.MustCompile(`<(/?)(\d{1,4})(/?)>`)

// pieces finds the passages of a document. only, when set, is the one element whose text
// counts (the labels of an NCX).
func pieces(doc []byte, kind string, only string) []piece {
	var out []piece
	var run []token
	heading, inOnly, pre := 0, 0, 0
	flush := func() {
		if len(run) > 0 {
			k := kind
			if heading > 0 && k == KindText {
				k = KindHeading
			}
			cut(doc, run, k, pre > 0, &out)
			run = run[:0]
		}
	}
	z := html.NewTokenizer(bytes.NewReader(doc))
	pos := 0
	// skipTo passes the end of an element left alone; false when it never ends.
	skipTo := func(name string) bool {
		for depth := 1; depth > 0; {
			t := z.Next()
			if t == html.ErrorToken {
				return false
			}
			pos += len(z.Raw())
			tag, _ := z.TagName()
			switch {
			case t == html.SelfClosingTagToken:
				z.NextIsNotRawText()
			case string(tag) != name:
			case t == html.StartTagToken:
				depth++
			case t == html.EndTagToken:
				depth--
			}
		}
		return true
	}
	for {
		t := z.Next()
		if t == html.ErrorToken {
			break
		}
		from := pos
		pos += len(z.Raw())
		if t == html.TextToken {
			if only == "" || inOnly > 0 {
				run = append(run, token{tokText, "", from, pos})
			}
			continue
		}
		if t == html.CommentToken {
			continue
		}
		if t == html.DoctypeToken {
			flush()
			continue
		}
		b, _ := z.TagName()
		name := string(b)
		if t == html.SelfClosingTagToken {
			z.NextIsNotRawText()
		}
		if only != "" {
			if name == only {
				flush()
				switch t {
				case html.StartTagToken:
					inOnly++
				case html.EndTagToken:
					inOnly--
				}
			} else if inOnly > 0 {
				flush()
			}
			continue
		}
		switch {
		case whole[name]:
			if t == html.EndTagToken {
				flush()
				continue
			}
			if t == html.StartTagToken && !skipTo(name) {
				return out
			}
			run = append(run, token{tokVoid, name, from, pos})
		case void[name] && inline[name]:
			if t == html.EndTagToken { // <br></br>
				if n := len(run); n > 0 && run[n-1].name == name && run[n-1].to == from {
					run[n-1].to = pos
				}
				continue
			}
			run = append(run, token{tokVoid, name, from, pos})
		case inline[name]:
			k := tokOpen
			switch t {
			case html.SelfClosingTagToken:
				k = tokVoid
			case html.EndTagToken:
				k = tokClose
			}
			run = append(run, token{k, name, from, pos})
		default:
			flush()
			if t != html.StartTagToken {
				if t == html.EndTagToken {
					switch {
					case len(name) == 2 && name[0] == 'h' && name[1] >= '1' && name[1] <= '6':
						heading = max(0, heading-1)
					case name == "pre":
						pre = max(0, pre-1)
					}
				}
				continue
			}
			if untouched[name] || name == "pre" && listing(doc[pos:]) {
				if !skipTo(name) {
					return out
				}
				continue
			}
			switch {
			case len(name) == 2 && name[0] == 'h' && name[1] >= '1' && name[1] <= '6':
				heading++
			case name == "pre":
				pre++
			}
		}
	}
	flush()
	return out
}

// listing says a <pre> shows a program.
func listing(rest []byte) bool {
	end := bytes.Index(rest, []byte("</pre"))
	if end < 0 {
		end = len(rest)
	}
	return bytes.Contains(rest[:end], []byte("<code")) || bytes.Contains(rest[:end], []byte("<samp"))
}

// cut makes a passage of a run of text and inline tags. A tag whose other half is out of
// the run (a <span> around two paragraphs) cuts it.
func cut(doc []byte, run []token, kind string, pre bool, out *[]piece) {
	words := false
	for _, t := range run {
		if t.kind == tokText && hasLetter(textOf(string(doc[t.from:t.to]), true)) {
			words = true
			break
		}
	}
	if !words {
		return
	}
	other := make([]int, len(run))
	var stack []int
	for i, t := range run {
		other[i] = -1
		switch t.kind {
		case tokOpen:
			stack = append(stack, i)
		case tokClose:
			for j := len(stack) - 1; j >= 0; j-- {
				if run[stack[j]].name == t.name {
					other[i], other[stack[j]] = stack[j], i
					stack = stack[:j]
					break
				}
			}
		}
	}
	last := 0
	cutAny := false
	for i, t := range run {
		if (t.kind == tokOpen || t.kind == tokClose) && other[i] < 0 {
			cutAny = true
			cut(doc, run[last:i], kind, pre, out)
			last = i + 1
		}
	}
	if cutAny {
		cut(doc, run[last:], kind, pre, out)
		return
	}
	// What surrounds the words stays out of the passage.
	blank := func(t token) bool {
		return t.kind == tokVoid || t.kind == tokText && strings.TrimSpace(textOf(string(doc[t.from:t.to]), true)) == ""
	}
	base := 0
	for {
		for len(run) > 0 && blank(run[0]) {
			run, base = run[1:], base+1
		}
		for len(run) > 0 && blank(run[len(run)-1]) {
			run = run[:len(run)-1]
		}
		if n := len(run); n > 1 && run[0].kind == tokOpen && other[base]-base == n-1 {
			run, base = run[1:n-1], base+1
			continue
		}
		break
	}
	p := piece{Passage: Passage{Kind: kind}, from: run[0].from, to: run[len(run)-1].to, pre: pre}
	var text strings.Builder
	number := map[int]int{} // of an opening tag, by its place
	raw := func(t token) string { return string(doc[t.from:t.to]) }
	for i := 0; i < len(run); i++ {
		t := run[i]
		switch t.kind {
		case tokText:
			s := raw(t)
			if markRe.MatchString(html.UnescapeString(s)) {
				return // it would be taken for ours: left as it is
			}
			if i == 0 {
				cutLeft := len(s) - len(strings.TrimLeft(s, " \t\r\n\f"))
				p.from += cutLeft
				s = s[cutLeft:]
			}
			if i == len(run)-1 {
				cutRight := len(s) - len(strings.TrimRight(s, " \t\r\n\f"))
				p.to -= cutRight
				s = s[:len(s)-cutRight]
			}
			s = textOf(s, pre)
			if !pre && strings.HasSuffix(text.String(), " ") {
				s = strings.TrimPrefix(s, " ")
			}
			text.WriteString(s)
		case tokOpen:
			if j := other[base+i] - base; j == i+1 { // nothing inside: an anchor
				p.marks = append(p.marks, mark{open: raw(t) + raw(run[j])})
				text.WriteString("<" + strconv.Itoa(len(p.marks)) + "/>")
				i = j
				continue
			}
			p.marks = append(p.marks, mark{open: raw(t), close: raw(run[other[base+i]-base])})
			number[base+i] = len(p.marks)
			text.WriteString("<" + strconv.Itoa(len(p.marks)) + ">")
		case tokClose:
			text.WriteString("</" + strconv.Itoa(number[other[base+i]]) + ">")
		case tokVoid:
			p.marks = append(p.marks, mark{open: raw(t)})
			text.WriteString("<" + strconv.Itoa(len(p.marks)) + "/>")
		}
	}
	if len(p.marks) > 9999 {
		return
	}
	p.Text = strings.TrimSpace(text.String())
	*out = append(*out, p)
}

// Plain is a passage without its marks.
func Plain(text string) string { return markRe.ReplaceAllString(text, "") }

// Fits says a translation holds the marks of its source, each once and well nested.
func Fits(source, out string) bool {
	want := map[string]int{}
	for _, m := range markRe.FindAllString(source, -1) {
		want[m]++
	}
	var stack []string
	for _, m := range markRe.FindAllStringSubmatch(out, -1) {
		if want[m[0]]--; want[m[0]] < 0 {
			return false
		}
		switch {
		case m[1] != "":
			if len(stack) == 0 || stack[len(stack)-1] != m[2] {
				return false
			}
			stack = stack[:len(stack)-1]
		case m[3] == "":
			stack = append(stack, m[2])
		}
	}
	for _, n := range want {
		if n != 0 {
			return false
		}
	}
	return true
}

// Mend gives a translation whose marks are wrong the ones it must hold: its words
// lose their emphasis, but no picture, anchor or note call is lost.
func Mend(source, out string) string {
	kept := strings.TrimSpace(Plain(out))
	at := markRe.FindAllStringSubmatchIndex(source, -1)
	for i := 0; i < len(at); i++ {
		m := at[i]
		if m[6] != m[7] { // <n/>
			kept += source[m[0]:m[1]]
			continue
		}
		if m[2] != m[3] {
			continue
		}
		for j := i + 1; j < len(at); j++ {
			if e := at[j]; e[2] != e[3] && source[e[4]:e[5]] == source[m[4]:m[5]] {
				if in := source[m[1]:e[0]]; !hasLetter(Plain(in)) {
					kept += source[m[0]:e[1]]
					i = j
				}
				break
			}
		}
	}
	// Pairs around words are gone: Splice does without them.
	return kept
}

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// splice writes a translation in the terms of the document.
func (p piece) splice(out string) string {
	var b strings.Builder
	last := 0
	for _, m := range markRe.FindAllStringSubmatchIndex(out, -1) {
		b.WriteString(escaper.Replace(out[last:m[0]]))
		last = m[1]
		n, _ := strconv.Atoi(out[m[4]:m[5]])
		if n < 1 || n > len(p.marks) {
			continue
		}
		if m[2] != m[3] {
			b.WriteString(p.marks[n-1].close)
		} else {
			b.WriteString(p.marks[n-1].open)
		}
	}
	b.WriteString(escaper.Replace(out[last:]))
	return b.String()
}

/* ---------- the documents ---------- */

// part is a document that holds passages.
type part struct {
	path, kind, only string
	chapter          int
}

func (b *Book) parts() []part {
	out := []part{{path: b.opf, kind: KindTitle, only: "title", chapter: -1}}
	seen := map[string]bool{b.opf: true}
	add := func(p part) {
		if !seen[p.path] && b.files[p.path] != nil {
			seen[p.path] = true
			out = append(out, p)
		}
	}
	for n, i := range b.spine {
		add(part{path: b.items[i].path, kind: KindText, chapter: n})
	}
	for _, it := range b.items {
		switch {
		case it.media == "application/x-dtbncx+xml":
			add(part{path: it.path, kind: KindTOC, only: "text", chapter: -1})
		case slices.Contains(it.properties, "nav"):
			add(part{path: it.path, kind: KindTOC, chapter: -1})
		}
	}
	return out
}

func (b *Book) piecesOf(p part) (doc []byte, converted bool, l []piece, err error) {
	raw, err := b.read(p.path, maxDocument)
	if err != nil {
		return nil, false, nil, err
	}
	doc = toUTF8(raw)
	if p.kind == KindTitle {
		l = titles(doc)
	} else {
		l = pieces(doc, p.kind, p.only)
	}
	for i := range l {
		l[i].Chapter = p.chapter
	}
	return doc, !bytes.Equal(raw, doc), l, nil
}

// titles finds the book's titles in its package.
func titles(doc []byte) []piece {
	var out []piece
	for _, m := range elementRe("title").FindAllSubmatchIndex(doc, -1) {
		in := string(doc[m[4]:m[5]])
		if text := strings.TrimSpace(textOf(in, false)); hasLetter(text) && !strings.Contains(in, "<") {
			out = append(out, piece{Passage: Passage{Kind: KindTitle, Text: text}, from: m[4], to: m[5]})
		}
	}
	return out
}

func elementRe(name string) *regexp.Regexp {
	return regexp.MustCompile(`(?s)<((?:[A-Za-z][\w.-]*:)?` + name + `)(?:\s[^>]*[^/>]|\s*)>([^<]*)</`)
}

var languageRe = elementRe("language")

// Passages lists the texts of the book, the chapters in reading order.
func (b *Book) Passages() ([]Passage, error) {
	if !b.bounded() {
		return nil, ErrTooLarge
	}
	var out []Passage
	for _, p := range b.parts() {
		_, _, l, err := b.piecesOf(p)
		if errors.Is(err, ErrTooLarge) || errors.Is(err, ErrInvalid) {
			continue // the reader does without it too
		}
		if err != nil {
			return nil, err
		}
		for _, x := range l {
			out = append(out, x.Passage)
		}
	}
	return out, nil
}

var (
	langAttr = regexp.MustCompile(`(?i)\s(?:xml:)?lang\s*=\s*(?:"[^"]*"|'[^']*')`)
	dirAttr  = regexp.MustCompile(`(?i)\sdir\s*=\s*(?:"[^"]*"|'[^']*')`)
	pageDir  = regexp.MustCompile(`(?i)\spage-progression-direction\s*=\s*(?:"[^"]*"|'[^']*')`)
	htmlTag  = regexp.MustCompile(`(?i)<html(?:\s[^>]*)?>`)
	bodyTag  = regexp.MustCompile(`(?i)<body(?:\s[^>]*)?>`)
	spineTag = regexp.MustCompile(`<(?:[A-Za-z][\w.-]*:)?spine(?:\s[^>]*)?>`)
	xmlDecl  = regexp.MustCompile(`^(<\?xml[^>]*encoding\s*=\s*["'])[A-Za-z0-9._-]+`)
	metaSet  = regexp.MustCompile(`(?i)(<meta\s[^>]{0,200}charset\s*=\s*["']?)[A-Za-z0-9._-]+`)
)

// attribute adds attributes to a tag.
func attribute(tag, attrs string) string {
	end := len(tag) - 1
	if strings.HasSuffix(tag, "/>") {
		end--
	}
	return strings.TrimRight(tag[:end], " ") + attrs + tag[end:]
}

func first(doc []byte, re *regexp.Regexp, change func(string) string) []byte {
	m := re.FindIndex(doc)
	if m == nil {
		return doc
	}
	return slices.Concat(doc[:m[0]], []byte(change(string(doc[m[0]:m[1]]))), doc[m[1]:])
}

// Rewrite writes the book in language (as BCP 47 says it), each passage being what
// translate gives for it; "" leaves it as it is. The original is only read.
func (b *Book) Rewrite(w io.Writer, language string, rtl bool, translate func(text string) string) error {
	changed := map[string][]byte{}
	var parts []part
	for _, p := range b.parts() {
		if b.files[p.path] != nil {
			parts = append(parts, p)
		}
	}
	zw := zip.NewWriter(w)
	mt, err := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	if err != nil {
		return err
	}
	if _, err := io.WriteString(mt, "application/epub+zip"); err != nil {
		return err
	}
	write := func(name string, doc []byte) error {
		changed[name] = nil
		f, err := zw.Create(name)
		if err == nil {
			_, err = f.Write(doc)
		}
		return err
	}
	for _, p := range parts {
		doc, converted, l, err := b.piecesOf(p)
		if errors.Is(err, ErrTooLarge) || errors.Is(err, ErrInvalid) {
			continue
		}
		if err != nil {
			return err
		}
		var out bytes.Buffer
		last := 0
		for _, x := range l {
			t := translate(x.Text)
			if t == "" {
				continue
			}
			out.Write(doc[last:x.from])
			out.WriteString(x.splice(t))
			last = x.to
		}
		out.Write(doc[last:])
		doc = out.Bytes()
		if converted {
			doc = xmlDecl.ReplaceAll(doc, []byte("${1}utf-8"))
			doc = first(doc, metaSet, func(s string) string { return metaSet.ReplaceAllString(s, "${1}utf-8") })
		}
		if err := write(p.path, dress(doc, p.kind == KindTitle, language, rtl)); err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(b.files)) {
		if _, done := changed[name]; done || name == "mimetype" || name == "META-INF/signatures.xml" {
			continue // a signature no longer holds
		}
		if err := zw.Copy(b.files[name]); err != nil {
			return err
		}
	}
	return zw.Close()
}

// dress says in a document which language it is in.
func dress(doc []byte, opf bool, language string, rtl bool) []byte {
	if opf {
		if m := languageRe.FindSubmatchIndex(doc); m != nil {
			doc = slices.Concat(doc[:m[4]], []byte(language), doc[m[5]:])
		}
		return first(doc, spineTag, func(s string) string {
			if s = pageDir.ReplaceAllString(s, ""); rtl {
				s = attribute(s, ` page-progression-direction="rtl"`)
			}
			return s
		})
	}
	doc = first(doc, htmlTag, func(s string) string {
		attrs := ` lang="` + language + `" xml:lang="` + language + `"`
		if rtl {
			attrs += ` dir="rtl"`
		}
		return attribute(dirAttr.ReplaceAllString(langAttr.ReplaceAllString(s, ""), ""), attrs)
	})
	return first(doc, bodyTag, func(s string) string {
		return dirAttr.ReplaceAllString(langAttr.ReplaceAllString(s, ""), "")
	})
}
