package pdfinfo

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"
)

/* What the bytes a page shows say, and how wide they are. */

// font of a page.
type font struct {
	bold   bool
	two    bool              // codes of two bytes
	utf16  bool              // the codes are UTF-16 themselves
	text   map[uint32]string // from its ToUnicode table
	simple [256]string       // of a one-byte font without one
	widths map[uint32]float64
	width  float64 // of the others, in thousandths; 0: guessed by the letter
}

type glyph struct {
	text  string // "" when nobody can tell
	width float64
	blank bool // the byte 32, which word spacing widens
}

const maxCodes = 1 << 17

func (ft *font) decode(b []byte) []glyph {
	out := make([]glyph, 0, len(b))
	step := 1
	if ft.two {
		step = 2
	}
	for i := 0; i+step <= len(b); i += step {
		var code uint32
		var g glyph
		if ft.two {
			code = uint32(b[i])<<8 | uint32(b[i+1])
			if ft.utf16 {
				g.text = string(utf16.Decode([]uint16{uint16(code)}))
			}
		} else {
			code = uint32(b[i])
			g.text, g.blank = ft.simple[code], code == 32
		}
		if t, ok := ft.text[code]; ok {
			g.text = t
		}
		g.text = letters(g.text)
		if w, ok := ft.widths[code]; ok {
			g.width = w
		} else if ft.width > 0 {
			g.width = ft.width
		} else {
			g.width = usual(g.text)
		}
		out = append(out, g)
	}
	return out
}

// letters undoes what is drawn as one: ﬁ is f and i. What is private or broken says nothing.
func letters(s string) string {
	plain := true
	for _, r := range s {
		if r >= 0xE000 && r <= 0xF8FF || r == utf8.RuneError {
			return ""
		}
		if r >= 0x7F || r < ' ' {
			plain = false
		}
	}
	if plain {
		return s
	}
	var out strings.Builder
	for _, r := range s {
		switch {
		case r >= 0xFB00 && r <= 0xFB06 || r >= 0xFB13 && r <= 0xFB17:
			out.WriteString(norm.NFKC.String(string(r)))
		case r == '\t' || r == '\n' || r == '\r':
			out.WriteByte(' ')
		case unicode.IsControl(r):
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

// usual is about the width of a letter in the fonts a file may leave out.
func usual(s string) float64 {
	r, _ := utf8.DecodeRuneInString(s)
	switch {
	case strings.ContainsRune(" ijlI.,;:'!|‘’", r):
		return 270
	case strings.ContainsRune("ftr()[]-“”", r):
		return 340
	case strings.ContainsRune("mwMW—", r):
		return 830
	case unicode.IsUpper(r):
		return 690
	}
	return 540
}

func (f *file) font(v any) *font {
	d, _ := f.get(v).(dict)
	ft := &font{widths: map[uint32]float64{}}
	if d == nil {
		return ft
	}
	base, _ := f.get(d["BaseFont"]).(name)
	kind, _ := f.get(d["Subtype"]).(name)
	desc, _ := f.get(d["FontDescriptor"]).(dict)
	if s, ok := f.get(d["ToUnicode"]).(stream); ok {
		if data, err := f.decoded(s); err == nil {
			ft.text = toUnicode(data)
		}
	}
	if kind == "Type0" {
		ft.two = true
		enc, _ := f.get(d["Encoding"]).(name)
		ft.utf16 = strings.Contains(string(enc), "UCS2") || strings.Contains(string(enc), "UTF16")
		ft.width = 1000
		if l, _ := f.get(d["DescendantFonts"]).([]any); len(l) > 0 {
			cid, _ := f.get(l[0]).(dict)
			desc, _ = f.get(cid["FontDescriptor"]).(dict)
			if w := number(f.get(cid["DW"])); w > 0 {
				ft.width = w
			}
			if strings.HasPrefix(string(enc), "Identity") { // the code is the glyph's number
				f.cidWidths(ft, cid["W"])
			}
		}
	} else {
		f.encoding(ft, d, base)
		scale := 1.0
		if m, _ := f.get(d["FontMatrix"]).([]any); kind == "Type3" && len(m) == 6 {
			scale = number(f.get(m[0])) * 1000
		}
		first, _ := f.get(d["FirstChar"]).(int)
		l, _ := f.get(d["Widths"]).([]any)
		for i, w := range l {
			if c := first + i; c >= 0 && c < 256 {
				ft.widths[uint32(c)] = number(f.get(w)) * scale
			}
		}
		if len(l) > 0 {
			ft.width = number(f.get(desc["MissingWidth"]))
		} else if strings.Contains(string(base), "Courier") {
			ft.width = 600
		}
	}
	flags, _ := f.get(desc["Flags"]).(int)
	low := strings.ToLower(string(base))
	ft.bold = flags&(1<<18) != 0 || strings.Contains(low, "bold") || strings.Contains(low, "black") || strings.Contains(low, "heavy") || strings.Contains(low, "cmbx")
	return ft
}

func (f *file) cidWidths(ft *font, v any) {
	l, _ := f.get(v).([]any)
	for i := 0; i+1 < len(l) && len(ft.widths) < maxCodes; {
		from, _ := f.get(l[i]).(int)
		if each, ok := f.get(l[i+1]).([]any); ok {
			for k, w := range each {
				ft.widths[uint32(from+k)] = number(f.get(w))
			}
			i += 2
			continue
		}
		if i+2 >= len(l) {
			return
		}
		to, _ := f.get(l[i+1]).(int)
		w := number(f.get(l[i+2]))
		for c := from; c <= to && c < 1<<16 && c >= 0; c++ {
			ft.widths[uint32(c)] = w
		}
		i += 3
	}
}

// encoding of a one-byte font: a known table, and what the font changes in it.
func (f *file) encoding(ft *font, d dict, base name) {
	enc := f.get(d["Encoding"])
	table, _ := enc.(name)
	var changes []any
	if e, ok := enc.(dict); ok {
		table, _ = f.get(e["BaseEncoding"]).(name)
		changes, _ = f.get(e["Differences"]).([]any)
	}
	if strings.Contains(string(base), "Symbol") || strings.Contains(string(base), "Dingbats") {
		table = "none" // signs, not letters
	}
	for c := range 256 {
		switch table {
		case "none":
		case "MacRomanEncoding":
			ft.simple[c] = string(charmap.Macintosh.DecodeByte(byte(c)))
		case "WinAnsiEncoding":
			ft.simple[c] = string(charmap.Windows1252.DecodeByte(byte(c)))
		default:
			ft.simple[c] = standard(byte(c))
		}
	}
	ft.simple[32] = " "
	at := 0
	for _, x := range changes {
		switch v := f.get(x).(type) {
		case int:
			at = v
		case name:
			if at >= 0 && at < 256 {
				ft.simple[at] = glyphText(string(v))
			}
			at++
		}
	}
}

// standard is Adobe's own encoding, where files name none.
func standard(c byte) string {
	switch {
	case c == '\'':
		return "’"
	case c == '`':
		return "‘"
	case c >= 0x20 && c < 0x7F:
		return string(rune(c))
	}
	i := strings.IndexByte("\xA1\xA2\xA3\xA4\xA5\xA6\xA7\xA8\xA9\xAA\xAB\xAC\xAD\xAE\xAF\xB1\xB2\xB3\xB4\xB6\xB7\xB8\xB9\xBA\xBB\xBC\xBD\xBF\xD0\xE1\xE3\xE8\xE9\xEA\xEB\xF1\xF5\xF8\xF9\xFA\xFB", c)
	if i < 0 {
		return ""
	}
	return string([]rune("¡¢£⁄¥ƒ§¤'“«‹›ﬁﬂ–†‡·¶•‚„”»…‰¿—ÆªŁØŒºæıłøœß")[i])
}

var accents = []struct{ name, mark string }{{"acute", "\u0301"}, {"grave", "\u0300"}, {"circumflex", "\u0302"}, {"dieresis", "\u0308"},
	{"tilde", "\u0303"}, {"cedilla", "\u0327"}, {"caron", "\u030C"}, {"ring", "\u030A"}, {"macron", "\u0304"}, {"breve", "\u0306"},
	{"ogonek", "\u0328"}, {"dotaccent", "\u0307"}, {"hungarumlaut", "\u030B"}, {"commaaccent", "\u0327"}}

var glyphNames = func() map[string]string {
	m := map[string]string{}
	for _, w := range strings.Fields(`space=\u0020 nbspace=\u00a0 exclam=! quotedbl=" numbersign=# dollar=$ percent=% ampersand=& quotesingle=' quoteright=’
quoteleft=‘ parenleft=( parenright=) asterisk=* plus=+ comma=, hyphen=- minus=− period=. slash=/ zero=0 one=1 two=2 three=3 four=4 five=5
six=6 seven=7 eight=8 nine=9 colon=: semicolon=; less=< equal== greater=> question=? at=@ bracketleft=[ backslash=\ bracketright=]
asciicircum=^ underscore=_ grave=\u0060 braceleft={ bar=| braceright=} asciitilde=~ exclamdown=¡ cent=¢ sterling=£ currency=¤ yen=¥
brokenbar=¦ section=§ dieresis=¨ copyright=© ordfeminine=ª guillemotleft=« logicalnot=¬ registered=® macron=¯ degree=° plusminus=±
acute=´ mu=µ paragraph=¶ periodcentered=· middot=· cedilla=¸ ordmasculine=º guillemotright=» onequarter=¼ onehalf=½ threequarters=¾
questiondown=¿ multiply=× divide=÷ AE=Æ ae=æ OE=Œ oe=œ Oslash=Ø oslash=ø Eth=Ð eth=ð Thorn=Þ thorn=þ germandbls=ß Lslash=Ł lslash=ł
Dcroat=Đ dcroat=đ dotlessi=ı endash=– emdash=— quotesinglbase=‚ quotedblbase=„ quotedblleft=“ quotedblright=” guilsinglleft=‹
guilsinglright=› bullet=• ellipsis=… dagger=† daggerdbl=‡ perthousand=‰ trademark=™ Euro=€ florin=ƒ fraction=⁄ fi=fi fl=fl ff=ff ffi=ffi
ffl=ffl sfthyphen=\u00ad onesuperior=¹ twosuperior=² threesuperior=³ circumflex=ˆ tilde=˜ infinity=∞ notequal=≠ lessequal=≤
greaterequal=≥ alpha=α beta=β gamma=γ delta=δ epsilon=ε lambda=λ pi=π sigma=σ tau=τ phi=φ omega=ω arrowright=→ arrowleft=←`) {
		k, v, _ := strings.Cut(w, "=")
		if hex, ok := strings.CutPrefix(v, `\u`); ok {
			n, _ := strconv.ParseUint(hex, 16, 32)
			v = string(rune(n))
		}
		m[k] = v
	}
	return m
}()

// glyphText reads the name a font gives a sign.
func glyphText(n string) string {
	n, _, _ = strings.Cut(n, ".")
	if strings.Contains(n, "_") {
		var out string
		for _, p := range strings.Split(n, "_") {
			out += glyphText(p)
		}
		return out
	}
	if t, ok := glyphNames[n]; ok {
		return t
	}
	if len(n) == 1 && (n[0]|32 >= 'a' && n[0]|32 <= 'z') {
		return n
	}
	for _, a := range accents {
		if l, ok := strings.CutSuffix(n, a.name); ok && (len(l) == 1 || l == "dotlessi") {
			if l == "dotlessi" {
				l = "i"
			}
			return norm.NFC.String(l + a.mark)
		}
	}
	for _, prefix := range []string{"uni", "u"} {
		if hex, ok := strings.CutPrefix(n, prefix); ok && len(hex) >= 4 {
			if prefix == "uni" {
				hex = hex[:4]
			}
			if c, err := strconv.ParseUint(hex, 16, 32); err == nil && c <= unicode.MaxRune {
				return string(rune(c))
			}
		}
	}
	return ""
}

// toUnicode reads the table that says which text each code stands for.
func toUnicode(data []byte) map[uint32]string {
	out := map[uint32]string{}
	lx := &lexer{b: data, end: true}
	var args []any
	code := func(v any) (uint32, bool) {
		b, ok := v.([]byte)
		if !ok || len(b) == 0 || len(b) > 4 {
			return 0, false
		}
		var n uint32
		for _, c := range b {
			n = n<<8 | uint32(c)
		}
		return n, true
	}
	text := func(v any) []uint16 {
		b, _ := v.([]byte)
		var u []uint16
		if len(b) == 1 {
			return []uint16{uint16(b[0])}
		}
		for i := 0; i+1 < len(b) && i < 32; i += 2 {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		}
		return u
	}
	for {
		v, err := lx.value(0)
		if err != nil {
			if lx.i >= len(lx.b) {
				return out
			}
			lx.i++ // a stray sign
			continue
		}
		k, ok := v.(keyword)
		if !ok {
			if len(args) < 1<<16 {
				args = append(args, v)
			}
			continue
		}
		switch k {
		case "endbfchar":
			for ; len(args) >= 2; args = args[2:] {
				if c, ok := code(args[0]); ok && len(out) < maxCodes {
					out[c] = string(utf16.Decode(text(args[1])))
				}
			}
		case "endbfrange":
			for ; len(args) >= 3; args = args[3:] {
				from, ok1 := code(args[0])
				to, ok2 := code(args[1])
				if !ok1 || !ok2 || to-from > 0xFFFF {
					continue
				}
				if l, ok := args[2].([]any); ok {
					for i, x := range l {
						out[from+uint32(i)] = string(utf16.Decode(text(x)))
					}
					continue
				}
				u := text(args[2])
				for c := from; len(u) > 0 && c <= to && len(out) < maxCodes; c++ {
					out[c] = string(utf16.Decode(u))
					u[len(u)-1]++
				}
			}
		}
		args = args[:0]
	}
}
