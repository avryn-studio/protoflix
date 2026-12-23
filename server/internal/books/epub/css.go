package epub

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The book's style sheets are kept: they make its look. What they could load or run is
// taken out: every url() becomes the number of a picture or font of the book, or
// nothing; imports of the book's own sheets are read in place. The page that shows the
// chapter refuses any address too (its content policy): this is the first of two walls.

const maxSheet = 2 << 20

func (c *cleaner) sheet(p string, depth int) {
	if c.loads++; c.bare || depth > 3 || c.loads > 32 {
		return
	}
	data, err := c.b.read(p, maxSheet)
	if err != nil {
		return
	}
	text := string(toUTF8(data))
	for _, ref := range imports(text) {
		if q, _, ok := c.b.resolve(p, ref); ok && q != p {
			c.sheet(q, depth+1)
		}
	}
	c.sheets = append(c.sheets, c.css(p, text))
}

func (c *cleaner) css(base, text string) string {
	return rewriteCSS(text, func(ref string) string {
		if p, _, ok := c.b.resolve(base, ref); ok {
			if n := c.b.resourceAt(p); n >= 0 {
				c.res[n] = true
				return "pf-res:" + strconv.Itoa(n)
			}
		}
		return ""
	})
}

// cleanStyle is a style attribute: no address at all.
func cleanStyle(s string) string {
	if s == "" || len(s) > 4000 {
		return ""
	}
	s = rewriteCSS(s, func(string) string { return "" })
	if strings.ContainsAny(s, "{}<") {
		return ""
	}
	return strings.TrimSpace(s)
}

// Functions that load something or run something under another name than url().
var cssRefused = map[string]bool{"image-set": true, "-webkit-image-set": true, "image": true, "src": true, "expression": true,
	"cross-fade": true, "-webkit-cross-fade": true, "element": true, "paint": true, "attr": true}

func nameByte(r rune) bool {
	return r == '-' || r == '_' || r >= 0x80 || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// cssName reads a name, its escapes decoded: « u\72l » is url.
func cssName(s string) (name string, n int) {
	var out strings.Builder
	for n < len(s) {
		if s[n] == '\\' {
			r, w := cssEscape(s[n:])
			if w == 0 {
				break
			}
			out.WriteRune(r)
			n += w
			continue
		}
		r, w := utf8.DecodeRuneInString(s[n:])
		if !nameByte(r) {
			break
		}
		out.WriteString(s[n : n+w])
		n += w
	}
	return out.String(), n
}

func cssEscape(s string) (rune, int) {
	if len(s) < 2 || s[1] == '\n' {
		return 0, 0
	}
	n := 1
	for n < len(s) && n < 7 && strings.IndexByte("0123456789abcdefABCDEF", s[n]) >= 0 {
		n++
	}
	if n == 1 {
		r, w := utf8.DecodeRuneInString(s[1:])
		return r, 1 + w
	}
	v, _ := strconv.ParseUint(s[1:n], 16, 32)
	if n < len(s) && strings.IndexByte(" \t\n\r\f", s[n]) >= 0 {
		n++
	}
	if v == 0 || v > unicode.MaxRune || !utf8.ValidRune(rune(v)) {
		return utf8.RuneError, n
	}
	return rune(v), n
}

func cssString(s string) (value string, n int) {
	q := s[0]
	var out strings.Builder
	for n = 1; n < len(s); {
		switch s[n] {
		case q:
			return out.String(), n + 1
		case '\n':
			return out.String(), n
		case '\\':
			if n+1 < len(s) && s[n+1] == '\n' {
				n += 2
				continue
			}
			r, w := cssEscape(s[n:])
			if w == 0 {
				return out.String(), len(s)
			}
			out.WriteRune(r)
			n += w
		default:
			out.WriteByte(s[n])
			n++
		}
	}
	return out.String(), len(s)
}

func quoted(s string) string {
	var out strings.Builder
	out.WriteByte('"')
	for _, r := range s {
		if r == '"' || r == '\\' || r == '<' || r == '>' || r < 32 {
			out.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
		} else {
			out.WriteRune(r)
		}
	}
	out.WriteByte('"')
	return out.String()
}

func skipComment(s string) int {
	if i := strings.Index(s[2:], "*/"); i >= 0 {
		return i + 4
	}
	return len(s)
}

// skipParens passes a function's arguments, from « ( » to the « ) » that closes it.
func skipParens(s string) int {
	depth := 0
	for i := 0; i < len(s); {
		switch s[i] {
		case '"', '\'':
			_, w := cssString(s[i:])
			i += w
			continue
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return i + 1
			}
		}
		i++
	}
	return len(s)
}

// urlToken reads what follows « url( ».
func urlToken(s string) (ref string, n int) {
	for n < len(s) && strings.IndexByte(" \t\r\n\f", s[n]) >= 0 {
		n++
	}
	if n < len(s) && (s[n] == '"' || s[n] == '\'') {
		v, w := cssString(s[n:])
		n += w
		if i := strings.IndexByte(s[n:], ')'); i >= 0 {
			return v, n + i + 1
		}
		return v, len(s)
	}
	var out strings.Builder
	for n < len(s) && s[n] != ')' {
		if s[n] == '\\' {
			if r, w := cssEscape(s[n:]); w > 0 {
				out.WriteRune(r)
				n += w
				continue
			}
		}
		out.WriteByte(s[n])
		n++
	}
	return strings.TrimSpace(out.String()), min(n+1, len(s))
}

// skipRule passes an at-rule that ends at « ; ».
func skipRule(s string) int {
	for i := 0; i < len(s); {
		switch s[i] {
		case '"', '\'':
			_, w := cssString(s[i:])
			i += w
		case ';':
			return i + 1
		case '{', '}':
			return i
		default:
			i++
		}
	}
	return len(s)
}

// imports lists the sheets an @import names.
func imports(s string) []string {
	var out []string
	rewrite(s, func(string) string { return "" }, func(ref string) { out = append(out, ref) })
	return out
}

func rewriteCSS(s string, ref func(string) string) string { return rewrite(s, ref, nil) }

// rewrite leaves a blank where it takes something out: what stood on both sides would
// otherwise join, « ur<l( » giving a url() nobody checked (audit 2026-12).
func rewrite(s string, ref func(string) string, onImport func(string)) string {
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); {
		ch := s[i]
		switch {
		case ch == '/' && i+1 < len(s) && s[i+1] == '*':
			i += skipComment(s[i:])
			out.WriteByte(' ')
		case ch == '"' || ch == '\'':
			v, w := cssString(s[i:])
			i += w
			out.WriteString(quoted(v))
		case ch == '<': // <!-- , or an end tag hidden in a sheet
			out.WriteByte(' ')
			i++
		case ch == '@':
			name, w := cssName(s[i+1:])
			switch strings.ToLower(name) {
			case "import", "charset", "namespace":
				rest := s[i+1+w:]
				n := skipRule(rest)
				if strings.EqualFold(name, "import") && onImport != nil {
					onImport(importRef(rest[:n]))
				}
				out.WriteByte(' ')
				i += 1 + w + n
			default:
				out.WriteString("@" + escapeName(name))
				i += 1 + w
			}
		case ch == '\\' || nameByte(firstRune(s[i:])):
			name, w := cssName(s[i:])
			if w == 0 { // a lone backslash
				out.WriteByte(' ')
				i++
				continue
			}
			i += w
			if i < len(s) && s[i] == '(' {
				low := strings.ToLower(name)
				if low == "url" || low == "url-prefix" {
					v, n := urlToken(s[i+1:])
					i += 1 + n
					if r := ref(v); r != "" {
						out.WriteString(`url("` + r + `")`)
					} else {
						out.WriteString("none")
					}
					continue
				}
				if cssRefused[low] {
					i += skipParens(s[i:])
					out.WriteString("none")
					continue
				}
			}
			switch strings.ToLower(name) {
			case "behavior", "-moz-binding":
				name = "pf-refused"
			}
			out.WriteString(escapeName(name))
		default:
			out.WriteByte(ch)
			i++
		}
	}
	return out.String()
}

func importRef(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if s[0] == '"' || s[0] == '\'' {
		v, _ := cssString(s)
		return v
	}
	if name, n := cssName(s); strings.EqualFold(name, "url") && n < len(s) && s[n] == '(' {
		v, _ := urlToken(s[n+1:])
		return v
	}
	return ""
}

func firstRune(s string) rune { r, _ := utf8.DecodeRuneInString(s); return r }

// escapeName writes a decoded name back, what is not a plain character escaped again.
func escapeName(s string) string {
	plain := true
	for _, r := range s {
		plain = plain && nameByte(r)
	}
	if plain {
		return s
	}
	var out strings.Builder
	for _, r := range s {
		if nameByte(r) {
			out.WriteRune(r)
		} else {
			out.WriteString("\\" + strconv.FormatInt(int64(r), 16) + " ")
		}
	}
	return out.String()
}
