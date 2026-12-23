package pdfinfo

import (
	"bytes"
	"math"
	"strings"
)

/* What a page draws: its letters, each with its place, and its photographs. */

type matrix [6]float64

var identity = matrix{1, 0, 0, 1, 0, 0}

// mul applies a, then b.
func (a matrix) mul(b matrix) matrix {
	return matrix{a[0]*b[0] + a[1]*b[2], a[0]*b[1] + a[1]*b[3], a[2]*b[0] + a[3]*b[2], a[2]*b[1] + a[3]*b[3],
		a[4]*b[0] + a[5]*b[2] + b[4], a[4]*b[1] + a[5]*b[3] + b[5]}
}

// letter is a glyph on the page; its baseline runs from (x, y) to (x2, y2).
type letter struct {
	text         string
	x, y, x2, y2 float64
	size         float64
	bold         bool
}

// photo is a picture on the page: its box, and where to read it.
type photo struct {
	num          int // the object, 0 when it has no number
	s            stream
	x, y, x2, y2 float64
	m            matrix // from its own square
}

type state struct {
	ctm                           matrix
	font                          *font
	size, spacing, words, leading float64
	scale, rise                   float64
}

const (
	maxLetters = 60000 // of a page
	maxOps     = 4_000_000
	maxPhotos  = 200 // of a page
)

type painter struct {
	f       *file
	fonts   map[int]*font // by object
	letters []letter
	photos  []photo
	unknown int // glyphs nobody can tell
	ops     *int
}

func (p *painter) fontOf(res dict, n name) *font {
	v := p.f.fonts(res)[n]
	r, numbered := v.(ref)
	if numbered {
		if ft := p.fonts[r.num]; ft != nil {
			return ft
		}
	}
	ft := p.f.font(v)
	if numbered {
		p.fonts[r.num] = ft
	}
	return ft
}

// run follows a content stream.
func (p *painter) run(data []byte, res dict, ctm matrix, depth int) {
	lx := &lexer{b: data, end: true}
	st := state{ctm: ctm, scale: 1}
	var saved []state
	tm, line := identity, identity
	var args []any
	var marked []bool // open marked contents: true for what is no part of the text
	hidden := 0
	num := func(i int) float64 {
		if i < len(args) {
			return number(args[i])
		}
		return 0
	}
	six := func() matrix { return matrix{num(0), num(1), num(2), num(3), num(4), num(5)} }
	move := func(x, y float64) { line = matrix{1, 0, 0, 1, x, y}.mul(line); tm = line }
	show := func(b []byte) {
		if st.font == nil {
			return
		}
		for _, g := range st.font.decode(b) {
			adv := g.width/1000*st.size + st.spacing
			if g.blank {
				adv += st.words
			}
			adv *= st.scale
			m := tm.mul(st.ctm)
			w := g.width / 1000 * st.size * st.scale
			size := math.Abs(st.size) * math.Hypot(m[2], m[3])
			tm = matrix{1, 0, 0, 1, adv, 0}.mul(tm)
			if hidden > 0 || len(p.letters) >= maxLetters {
				continue
			}
			if g.text == "" {
				p.unknown++
				continue
			}
			l := letter{text: g.text, size: size, bold: st.font.bold}
			l.x, l.y = m[4]+st.rise*m[2], m[5]+st.rise*m[3]
			l.x2, l.y2 = l.x+w*m[0], l.y+w*m[1]
			if size > 0.5 && !math.IsNaN(l.x+l.y+l.x2+l.y2) && math.Abs(l.x)+math.Abs(l.y) < 1e6 {
				p.letters = append(p.letters, l)
			}
		}
	}
	for {
		if *p.ops++; *p.ops > maxOps {
			return
		}
		v, err := lx.value(0)
		if err != nil {
			if lx.i >= len(lx.b) {
				return
			}
			lx.i++
			args = args[:0]
			continue
		}
		op, ok := v.(keyword)
		if !ok {
			if len(args) < 64 {
				args = append(args, v)
			}
			continue
		}
		switch op {
		case "q":
			if len(saved) < 256 {
				saved = append(saved, st)
			}
		case "Q":
			if n := len(saved); n > 0 {
				st, saved = saved[n-1], saved[:n-1]
			}
		case "cm":
			st.ctm = six().mul(st.ctm)
		case "BT":
			tm, line = identity, identity
		case "Tf":
			if len(args) == 2 {
				if n, ok := args[0].(name); ok {
					st.font, st.size = p.fontOf(res, n), num(1)
				}
			}
		case "Tc":
			st.spacing = num(0)
		case "Tw":
			st.words = num(0)
		case "Tz":
			st.scale = num(0) / 100
		case "TL":
			st.leading = num(0)
		case "Ts":
			st.rise = num(0)
		case "Td":
			move(num(0), num(1))
		case "TD":
			st.leading = -num(1)
			move(num(0), num(1))
		case "Tm":
			tm = six()
			line = tm
		case "T*":
			move(0, -st.leading)
		case "Tj", "'", `"`:
			if op != "Tj" {
				move(0, -st.leading)
			}
			if op == `"` && len(args) == 3 {
				st.words, st.spacing = num(0), num(1)
			}
			if n := len(args); n > 0 {
				if b, ok := args[n-1].([]byte); ok {
					show(b)
				}
			}
		case "TJ":
			if len(args) > 0 {
				l, _ := args[0].([]any)
				for _, x := range l {
					if b, ok := x.([]byte); ok {
						show(b)
					} else {
						tm = matrix{1, 0, 0, 1, -number(x) / 1000 * st.size * st.scale, 0}.mul(tm)
					}
				}
			}
		case "BMC", "BDC":
			off := len(args) > 0 && args[0] == name("Artifact")
			marked = append(marked, off)
			if off {
				hidden++
			}
		case "EMC":
			if n := len(marked); n > 0 {
				if marked[n-1] {
					hidden--
				}
				marked = marked[:n-1]
			}
		case "BI": // a small picture written in the page itself
			if i := bytes.Index(lx.b[lx.i:], []byte("ID")); i >= 0 {
				lx.i += i + 2
				for {
					j := bytes.Index(lx.b[lx.i:], []byte("EI"))
					if j < 0 {
						return
					}
					at := lx.i + j
					lx.i = at + 2
					if at > 0 && isSpace(lx.b[at-1]) && (lx.i >= len(lx.b) || isSpace(lx.b[lx.i])) {
						break
					}
				}
			}
		case "Do":
			if len(args) == 1 {
				if n, ok := args[0].(name); ok {
					p.object(res, n, st.ctm, depth)
				}
			}
		}
		args = args[:0]
	}
}

func (p *painter) object(res dict, n name, ctm matrix, depth int) {
	xo, _ := p.f.get(res["XObject"]).(dict)
	s, ok := p.f.get(xo[n]).(stream)
	if !ok {
		return
	}
	switch p.f.get(s.dict["Subtype"]) {
	case name("Form"):
		if depth > 8 {
			return
		}
		data, err := p.f.decoded(s)
		if err != nil {
			return
		}
		if l, _ := p.f.get(s.dict["Matrix"]).([]any); len(l) == 6 {
			var m matrix
			for i := range m {
				m[i] = number(p.f.get(l[i]))
			}
			ctm = m.mul(ctm)
		}
		if own, ok := p.f.get(s.dict["Resources"]).(dict); ok {
			res = own
		}
		p.run(data, res, ctm, depth+1)
	case name("Image"):
		if len(p.photos) >= maxPhotos {
			return
		}
		ph := photo{s: s, m: ctm}
		if r, ok := xo[n].(ref); ok {
			ph.num = r.num
		}
		xs, ys := []float64{ctm[4], ctm[4] + ctm[0], ctm[4] + ctm[2], ctm[4] + ctm[0] + ctm[2]}, []float64{ctm[5], ctm[5] + ctm[1], ctm[5] + ctm[3], ctm[5] + ctm[1] + ctm[3]}
		ph.x, ph.x2 = min(xs[0], xs[1], xs[2], xs[3]), max(xs[0], xs[1], xs[2], xs[3])
		ph.y, ph.y2 = min(ys[0], ys[1], ys[2], ys[3]), max(ys[0], ys[1], ys[2], ys[3])
		p.photos = append(p.photos, ph)
	}
}

// contents of a page, which may be in several streams.
func (f *file) contents(page dict) []byte {
	v := f.get(page["Contents"])
	if s, ok := v.(stream); ok {
		data, _ := f.decoded(s)
		return data
	}
	l, _ := v.([]any)
	var out bytes.Buffer
	for _, x := range l {
		if s, ok := f.get(x).(stream); ok && out.Len() < maxStream {
			data, _ := f.decoded(s)
			out.Write(data)
			out.WriteByte('\n')
		}
	}
	return out.Bytes()
}

// upright turns the letters so that most lines run from left to right, whichever way the
// page was laid, and leaves out those written across. It gives the turn, for the pictures.
func upright(l []letter) ([]letter, int) {
	var count [4]int
	way := func(a letter) int {
		dx, dy := a.x2-a.x, a.y2-a.y
		switch {
		case math.Abs(dy) <= 0.1*math.Abs(dx) && dx > 0:
			return 0
		case math.Abs(dx) <= 0.1*math.Abs(dy) && dy > 0:
			return 1
		case math.Abs(dy) <= 0.1*math.Abs(dx) && dx < 0:
			return 2
		case math.Abs(dx) <= 0.1*math.Abs(dy) && dy < 0:
			return 3
		}
		return -1
	}
	for _, a := range l {
		if w := way(a); w >= 0 && strings.TrimSpace(a.text) != "" {
			count[w]++
		}
	}
	best := 0
	for w := range count {
		if count[w] > count[best] {
			best = w
		}
	}
	out := l[:0]
	for _, a := range l {
		if way(a) != best {
			continue
		}
		a.x, a.y = turn(a.x, a.y, best)
		a.x2, a.y2 = turn(a.x2, a.y2, best)
		out = append(out, a)
	}
	return out, best
}

func turn(x, y float64, w int) (float64, float64) {
	switch w {
	case 1:
		return y, -x
	case 2:
		return -x, -y
	case 3:
		return -y, x
	}
	return x, y
}
