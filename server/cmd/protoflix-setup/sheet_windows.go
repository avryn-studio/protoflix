package main

import (
	"math"

	"protoflix/server/internal/platform/brandart"
)

// sheet is one page as it is laid out: from top to bottom, then a row of
// buttons at its foot.
type sheet struct {
	w        *window
	name     string // in the title bar, and read first by screen readers
	draws    []func()
	controls []*control
	first    *control // has the focus when the page opens
	back     func()   // Escape
	wheel    func(down bool)
	shade    float64 // darkens the scene under controls
	spins    bool

	top  float64 // where the text begins
	y    float64
	foot float64 // where the next button of the foot goes
	low  bool    // the text rests on the buttons
}

type icon int

const (
	noIcon icon = iota
	iconFolder
	iconShare
	iconCheck
	iconWarning
	iconPlus
	iconCopy
)

func (s *sheet) paint(f func()) { s.draws = append(s.draws, f) }

// anchor is where the text of a page that rests on its buttons begins.
func (s *sheet) anchor() float64 {
	if !s.low {
		return 0
	}
	return footY - 48 - 36 - s.y
}

func (s *sheet) icon(i icon, x, y, size float64, k brandart.Color) {
	z := s.w.scale
	p := func(a, b float64) brandart.Point {
		return brandart.Point{X: (x + a*size/24) * z, Y: (y + b*size/24) * z}
	}
	c, t := s.w.pic, 1.75*size/24*z
	switch i {
	case iconFolder:
		c.Line(t, k, p(3, 19), p(3, 5), p(9.5, 5), p(12, 8), p(21, 8), p(21, 19), p(3, 19))
	case iconShare:
		c.Line(t, k, p(4, 4), p(20, 4), p(20, 11), p(4, 11), p(4, 4))
		c.Line(t, k, p(12, 11), p(12, 16))
		c.Line(t, k, p(4, 19), p(20, 19))
		c.Fill(brandart.Circle((x+12*size/24)*z, (y+19*size/24)*z, 2.6*size/24*z), k)
	case iconCheck:
		c.Line(t*1.15, k, p(4.5, 12.5), p(10, 18), p(20, 6.5))
	case iconWarning:
		c.Line(t, k, p(12, 3.5), p(22, 20.5), p(2, 20.5), p(12, 3.5))
		c.Line(t, k, p(12, 10), p(12, 14.5))
		c.Line(t*1.2, k, p(12, 17.4), p(12, 17.5))
	case iconPlus:
		c.Line(t, k, p(12, 5), p(12, 19))
		c.Line(t, k, p(5, 12), p(19, 12))
	case iconCopy:
		c.Line(t, k, p(9, 9), p(20, 9), p(20, 20), p(9, 20), p(9, 9))
		c.Line(t, k, p(5, 15), p(4, 15), p(4, 4), p(15, 4), p(15, 5))
	}
}

// logo is the mark and the name, at the top of every page.
func (s *sheet) logo() {
	s.paint(func() {
		w := s.w
		const size, y = 28.0, 36.0
		w.pic.Fill(brandart.Mark((left-6)*w.scale, y*w.scale, size*w.scale), brandart.Accent)
		x := left - 6 + size + 7
		w.write(fWord, cText, x, y-1, "Proto")
		w.write(fWord, brandart.Accent, x+w.width(fWord, "Proto"), y-1, "Flix")
	})
}

// text writes lines, and gives them to screen readers.
func (s *sheet) text(f font, k brandart.Color, lead float64, wide float64, t string) {
	lines, y0 := s.w.lines(f, t, wide), s.y
	for _, l := range lines {
		y := s.y
		s.paint(func() { s.w.write(f, k, left, y, l) })
		s.y += lead
	}
	s.controls = append(s.controls, &control{style: spoken, label: t, box: box{left, y0, wide, s.y - y0}})
}

func (s *sheet) title(t string) {
	s.name = t
	s.text(fTitle, cText, 40, column+60, t)
	s.y += 12
}

func (s *sheet) heading(t string) {
	s.name = t
	s.text(fHead, cText, 32, 700, t)
	s.y += 8
}

func (s *sheet) para(t string) { s.text(fBody, cSecondary, 23, column, t); s.y += 12 }

func (s *sheet) small(t string) { s.text(fSmall, cMuted, 19, column, t); s.y += 10 }

// notice is a thing to know, with its mark.
func (s *sheet) notice(i icon, k brandart.Color, t string) {
	const in = 28.0
	lines, y0 := s.w.lines(fSmall, t, column-in), s.y
	s.paint(func() { s.icon(i, left, y0+1, 17, k) })
	for _, l := range lines {
		y := s.y
		s.paint(func() { s.w.write(fSmall, cSecondary, left+in, y, l) })
		s.y += 19
	}
	s.controls = append(s.controls, &control{style: spoken, label: t, box: box{left, y0, column, s.y - y0}})
	s.y += 10
}

func (s *sheet) add(c *control) *control { s.controls = append(s.controls, c); return c }

func (s *sheet) buttonWidth(st style, label string, i icon) float64 {
	w := s.w.width(fStrong, label) + 48
	if st == ghost {
		w -= 16
	}
	if i != noIcon {
		w += 25
	}
	return math.Ceil(w)
}

// action is a button of the foot: from the left, the first one white.
func (s *sheet) action(st style, label string, on func()) *control {
	if s.foot == 0 {
		s.foot = left
	}
	wide := s.buttonWidth(st, label, noIcon)
	c := s.add(&control{style: st, label: label, on: on, box: box{s.foot, footY - 48, wide, 48}})
	s.foot += wide + 10
	return c
}

// button goes where the text is, 40 high.
func (s *sheet) button(st style, i icon, label string, x, y float64, on func()) *control {
	return s.add(&control{style: st, label: label, icon: i, on: on, box: box{x, y, s.buttonWidth(st, label, i), 40}})
}

func (s *sheet) choice(at *int, index int, label, detail string) *control {
	lines := s.w.lines(fSmall, detail, column-34)
	c := s.add(&control{style: choice, label: label, detail: detail, pick: at, index: index, group: index == 0,
		box: box{left, s.y, column, 24 + 19*float64(len(lines))}})
	s.y += c.box.h + 16
	return c
}

func (s *sheet) tick(at *bool, label string) *control {
	c := s.add(&control{style: tick, label: label, checked: at, group: true, box: box{left, s.y, column, 24}})
	s.y += 36
	return c
}

// field is a line to type, under its name.
func (s *sheet) field(label, cue string, at *string, secret bool, wide float64) *control {
	y := s.y
	s.paint(func() { s.w.write(fLabel, cSecondary, left, y, label) })
	// Read as the name of the line that follows it.
	s.controls = append(s.controls, &control{style: spoken, label: label, box: box{left, y, wide, 19}})
	c := s.add(&control{style: input, label: label, cue: cue, value: at, secret: secret, group: true, box: box{left, y + 24, wide, 44}})
	s.paint(func() {
		w, b, z := s.w, c.box, s.w.scale
		w.pic.Fill(brandart.RoundRect(b.x*z, b.y*z, b.w*z, b.h*z, 10*z), cSurface)
		now, _, _ := getFocus.Call()
		k, t := cWhite.Alpha(0.14), 1.0
		if c.hwnd != 0 && uintptr(c.hwnd) == now {
			k, t = cMark, 2
		}
		w.pic.Ring(b.x*z, b.y*z, b.w*z, b.h*z, 10*z, math.Max(math.Round(t*z), 1), k)
	})
	s.y += 24 + 44 + 16
	return c
}

// drawControl paints one button over the page.
func (w *window) drawControl(c *control, state uint32, focus bool) {
	z, b := w.scale, c.box
	hot, down, off := state&stateHot != 0, state&stateSelected != 0, state&stateDisabled != 0
	ring := func(x, y, bw, bh, r float64) {
		if focus {
			w.pic.Ring(x*z, y*z, bw*z, bh*z, r*z, 2*z, cMark)
		}
	}
	if c.style == choice || c.style == tick {
		on := c.checked != nil && *c.checked || c.pick != nil && *c.pick == c.index
		edge := cWhite.Alpha(0.38)
		if hot {
			edge = cWhite.Alpha(0.7)
		}
		const d = 18.0
		x, y, r := b.x+3, b.y+2.5, 5.0
		if c.style == choice {
			r = d / 2
		}
		if on {
			w.pic.Fill(brandart.RoundRect(x*z, y*z, d*z, d*z, r*z), cText)
			if c.style == choice {
				w.pic.Fill(brandart.Circle((x+d/2)*z, (y+d/2)*z, 4*z), cBg)
			} else {
				(&sheet{w: w}).icon(iconCheck, x+2.5, y+2.5, 13, cBg)
			}
		} else {
			w.pic.Ring(x*z, y*z, d*z, d*z, r*z, math.Max(1.5*z, 1), edge)
		}
		ring(x-3, y-3, d+6, d+6, r+3)
		w.write(fStrong, cText, b.x+34, b.y+1, c.label)
		if c.detail != "" {
			for i, l := range w.lines(fSmall, c.detail, b.w-34) {
				w.write(fSmall, cMuted, b.x+34, b.y+24+19*float64(i), l)
			}
		}
		return
	}
	fill, ink := cText, cBg
	switch c.style {
	case secondary:
		fill, ink = cWhite.Alpha(0.12), cText
		if hot {
			fill = cWhite.Alpha(0.20)
		}
	case ghost:
		fill, ink = cWhite.Alpha(0), cSecondary
		if hot {
			fill, ink = cWhite.Alpha(0.08), cText
		}
	case danger:
		fill, ink = brandart.Hex(0xd22f40), cWhite
		if hot {
			fill = brandart.Hex(0xe03a4c)
		}
	default:
		if hot {
			fill = brandart.Hex(0xd6d6d9)
		}
	}
	if down {
		// Pressed: it gives way a little, as on the web.
		b = box{b.x + b.w*0.015, b.y + b.h*0.03, b.w * 0.97, b.h * 0.94}
	}
	if off {
		fill.A *= 0.35
		ink = cDim
	}
	w.pic.Fill(brandart.RoundRect(b.x*z, b.y*z, b.w*z, b.h*z, b.h/2*z), fill)
	ring(b.x-4, b.y-4, b.w+8, b.h+8, b.h/2+4)
	wide := w.width(fStrong, c.label)
	x := b.x + (b.w-wide)/2
	if c.icon != noIcon {
		x += 12
		(&sheet{w: w}).icon(c.icon, x-25, b.y+(b.h-17)/2, 17, ink)
	}
	w.write(fStrong, ink, x, b.y+(b.h-19.5)/2, c.label)
}
