// Package brandart draws ProtoFlix's own pictures without any library: its mark,
// its icon for Windows, and the landscape of the setup program (ADR 0075). The
// colours are those of web/src/styles/tokens.css, the landscape a cousin of the
// site's drawn scenes (site/src/art/Scene.tsx).
package brandart

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
)

// Color is a colour and how much of it covers what is below.
type Color struct {
	R, G, B uint8
	A       float64
}

// Hex is an opaque colour, 0xrrggbb.
func Hex(v uint32) Color { return Color{uint8(v >> 16), uint8(v >> 8), uint8(v), 1} }

// Alpha is the colour at this opacity.
func (c Color) Alpha(a float64) Color { c.A = a; return c }

// Accent is the red of the mark, kept for it.
var Accent = Hex(0xe8142c)

// Point is a place on a canvas, in pixels.
type Point struct{ X, Y float64 }

// Canvas is an opaque picture, four bytes a pixel in Windows' order: B, G, R, 0.
type Canvas struct {
	W, H int
	Pix  []byte
}

// NewCanvas makes a black one.
func NewCanvas(w, h int) *Canvas { return &Canvas{w, h, make([]byte, w*h*4)} }

func (c *Canvas) blend(i int, k Color, a float64) {
	if a <= 0 {
		return
	}
	mix := func(old, now uint8) uint8 { return uint8(float64(old) + (float64(now)-float64(old))*a + 0.5) }
	p := c.Pix[i : i+3 : i+3]
	p[0], p[1], p[2] = mix(p[0], k.B), mix(p[1], k.G), mix(p[2], k.R)
}

const rows = 5 // each line of pixels is cut in so many, for smooth edges

// Fill paints a closed shape.
func (c *Canvas) Fill(shape []Point, k Color) {
	coverage(shape, c.W, c.H, func(x, y int, a float64) { c.blend((y*c.W+x)*4, k, a*k.A) })
}

// coverage says how much of each pixel a shape covers.
func coverage(shape []Point, w, h int, put func(x, y int, a float64)) {
	if len(shape) < 3 {
		return
	}
	top, bottom := math.Inf(1), math.Inf(-1)
	for _, p := range shape {
		top, bottom = math.Min(top, p.Y), math.Max(bottom, p.Y)
	}
	line := make([]float64, w)
	var cuts []float64
	for y := max(int(top), 0); y < min(int(math.Ceil(bottom)), h); y++ {
		first, last := w, -1
		for r := range rows {
			at := float64(y) + (float64(r)+0.5)/rows
			cuts = cuts[:0]
			for i, a := range shape {
				b := shape[(i+1)%len(shape)]
				if (a.Y <= at) != (b.Y <= at) {
					cuts = append(cuts, a.X+(at-a.Y)/(b.Y-a.Y)*(b.X-a.X))
				}
			}
			slices.Sort(cuts)
			for i := 0; i+1 < len(cuts); i += 2 {
				from, to := math.Max(cuts[i], 0), math.Min(cuts[i+1], float64(w))
				if to <= from {
					continue
				}
				x0, x1 := int(from), min(int(to), w-1)
				first, last = min(first, x0), max(last, x1)
				for x := x0; x <= x1; x++ {
					line[x] += (math.Min(to, float64(x+1)) - math.Max(from, float64(x))) / rows
				}
			}
		}
		for x := first; x <= last; x++ {
			if line[x] > 0 {
				put(x, y, math.Min(line[x], 1))
			}
			line[x] = 0
		}
	}
}

// Arc is a part of a circle, in radians.
func Arc(cx, cy, r, from, to float64) []Point {
	n := max(int(r*math.Abs(to-from)/1.5), 4)
	out := make([]Point, 0, n+1)
	for i := range n + 1 {
		a := from + (to-from)*float64(i)/float64(n)
		out = append(out, Point{cx + r*math.Cos(a), cy + r*math.Sin(a)})
	}
	return out
}

// Circle is a disc's outline.
func Circle(cx, cy, r float64) []Point { return Arc(cx, cy, r, 0, 2*math.Pi) }

// RoundRect is a rectangle with round corners.
func RoundRect(x, y, w, h, r float64) []Point {
	r = math.Min(r, math.Min(w, h)/2)
	out := Arc(x+w-r, y+r, r, -math.Pi/2, 0)
	out = append(out, Arc(x+w-r, y+h-r, r, 0, math.Pi/2)...)
	out = append(out, Arc(x+r, y+h-r, r, math.Pi/2, math.Pi)...)
	return append(out, Arc(x+r, y+r, r, math.Pi, 3*math.Pi/2)...)
}

// Ring paints the edge of a round rectangle, t thick, inside it.
func (c *Canvas) Ring(x, y, w, h, r, t float64, k Color) {
	outer, inner := RoundRect(x, y, w, h, r), RoundRect(x+t, y+t, w-2*t, h-2*t, r-t)
	// One line there and back joins the two outlines: what is between them is in.
	shape := append(append(outer, outer[0]), inner...)
	c.Fill(append(shape, inner[0]), k)
}

// Line paints a stroke with round ends and corners, t thick.
func (c *Canvas) Line(t float64, k Color, pts ...Point) {
	cover := map[[2]int]float64{} // a corner is painted once, even half opaque
	put := func(x, y int, a float64) { cover[[2]int{x, y}] = math.Max(cover[[2]int{x, y}], a) }
	for i, p := range pts {
		coverage(Circle(p.X, p.Y, t/2), c.W, c.H, put)
		if i == 0 {
			continue
		}
		q := pts[i-1]
		d := math.Hypot(p.X-q.X, p.Y-q.Y)
		if d == 0 {
			continue
		}
		nx, ny := (p.Y-q.Y)/d*t/2, (q.X-p.X)/d*t/2
		coverage([]Point{{q.X + nx, q.Y + ny}, {p.X + nx, p.Y + ny}, {p.X - nx, p.Y - ny}, {q.X - nx, q.Y - ny}}, c.W, c.H, put)
	}
	for at, a := range cover {
		c.blend((at[1]*c.W+at[0])*4, k, a*k.A)
	}
}

// Mark is the play mark of the logo (web/public/favicon.svg) in a square.
func Mark(x, y, size float64) []Point {
	s := size / 32
	cur := Point{7, 4.5}
	out := []Point{cur}
	curve := func(ax, ay, bx, by, ex, ey float64) {
		from := cur
		for i := 1; i <= 12; i++ {
			t := float64(i) / 12
			u := 1 - t
			f := func(a, b, c float64) float64 { return 3*u*u*t*a + 3*u*t*t*b + t*t*t*c }
			out = append(out, Point{from.X + f(ax, bx, ex), from.Y + f(ay, by, ey)})
		}
		cur = Point{from.X + ex, from.Y + ey}
	}
	line := func(x, y float64) { cur = Point{x, y}; out = append(out, cur) }
	curve(0, -1.6, 1.7, -2.5, 3, -1.7)
	line(27, 13.4)
	curve(1.3, .8, 1.3, 2.6, 0, 3.4)
	line(10, 27.4)
	curve(-1.3, .8, -3, -.1, -3, -1.7)
	for i := range out {
		out[i] = Point{x + out[i].X*s, y + out[i].Y*s}
	}
	return out
}

// iconSizes: all that Windows asks for, from the title bar to large tiles.
var iconSizes = []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256}

// IconImages are the mark at each size, as PNG files.
func IconImages() (sizes []int, pngs [][]byte) {
	for _, n := range iconSizes {
		pngs = append(pngs, IconImage(n, Accent))
	}
	return iconSizes, pngs
}

// IconImage is the mark at one size and in one colour, as a PNG file.
func IconImage(n int, c Color) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	// The mark alone leaves wide margins: a little larger than its square.
	big := float64(n) * 1.12
	off := (float64(n) - big) / 2
	coverage(Mark(off, off, big), n, n, func(x, y int, a float64) {
		img.SetNRGBA(x, y, color.NRGBA{c.R, c.G, c.B, uint8(a*255 + 0.5)})
	})
	var b bytes.Buffer
	_ = png.Encode(&b, img) // in memory: cannot fail
	return b.Bytes()
}

// Icon is the .ico file.
func Icon() []byte {
	sizes, pngs := IconImages()
	out := binary.LittleEndian.AppendUint16([]byte{0, 0, 1, 0}, uint16(len(sizes)))
	at := 6 + 16*len(sizes)
	for i, n := range sizes {
		out = append(out, IconEntry(n, len(pngs[i]))...)
		out = binary.LittleEndian.AppendUint32(out, uint32(at))
		at += len(pngs[i])
	}
	return append(out, bytes.Join(pngs, nil)...)
}

// IconEntry describes one image: what the .ico file and the resources of a program
// have in common.
func IconEntry(size, length int) []byte {
	b := []byte{byte(size), byte(size), 0, 0, 1, 0, 32, 0} // 256 is written 0
	return binary.LittleEndian.AppendUint32(b, uint32(length))
}
