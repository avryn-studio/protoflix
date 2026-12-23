package pdfinfo

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"math"
)

/* Pages that are pictures: a book put through a scanner (ADR 0076). */

// ErrPictures: too many pages are pictures of a kind this package does not open.
var ErrPictures = errors.New("pdfinfo: pages are pictures of an unknown kind")

// PageSide is the longer side of the picture given of a page, in points: small print stays
// legible, and a model is not sent what it would shrink.
const PageSide = 1800

const maxScan = 60_000_000 // points of a picture: a large page at 600 to the inch

// Scan is a page to look at.
type Scan struct {
	Page          int // from 0
	Width, Height int // of its picture
	// Letters of the text hidden under it, which tells how much there is to read.
	Letters int
}

// Look reads a PDF of which some pages are pictures. The Doc holds what the other pages
// say, in order; those to look at are apart, even where a text is hidden under them.
func Look(ctx context.Context, r io.ReaderAt, size int64) (Doc, []Scan, error) {
	b, err := openBook(ctx, r, size)
	if err != nil {
		return Doc{}, nil, err
	}
	var scans []Scan
	var typed []sheet
	blind := 0
	for i, s := range b.sheets {
		w, h, ok := b.f.visible(b.pages[i], b.photos[i])
		switch {
		case ok:
			n := 0
			for _, x := range s.rows {
				n += x.n
			}
			scans = append(scans, Scan{Page: i, Width: w, Height: h, Letters: n})
			continue
		case s.scan:
			blind++
		}
		typed = append(typed, s)
	}
	if blind*4 > len(b.sheets) {
		return Doc{}, nil, ErrPictures
	}
	// What is typed has the same reasons not to be read; a few pages of it are let go.
	if len(typed)*4 > len(b.sheets) || len(scans) == 0 {
		if err := b.judge(); err != nil && !errors.Is(err, ErrScanned) {
			return Doc{}, nil, err
		}
	}
	b.doc.Blocks = compose(typed)
	b.f.pictures(typed, &b.doc)
	b.doc.Marks = b.f.marks(b.root, b.pages)
	return b.doc, scans, nil
}

// Picture draws pages, in JPEG.
func Picture(ctx context.Context, r io.ReaderAt, size int64, page int) ([]byte, error) {
	f, pages, _, err := openPages(r, size)
	if err != nil {
		return nil, err
	}
	if page < 0 || page >= len(pages) {
		return nil, ErrInvalid
	}
	ops := 0
	p := &painter{f: f, fonts: map[int]*font{}, ops: &ops}
	p.run(f.contents(pages[page].dict), pages[page].res, identity, 0)
	img := f.draw(ctx, pages[page], p.photos)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if img == nil {
		return nil, ErrPictures
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// box of a page as it is shown, and its quarter turns.
func (f *file) box(p page) (x, y, x2, y2 float64, turns int) {
	x2, y2 = 612, 792
	for _, k := range []name{"CropBox", "MediaBox"} {
		l, _ := f.get(p.box[k]).([]any)
		if len(l) != 4 {
			continue
		}
		var v [4]float64
		for i := range v {
			v[i] = number(f.get(l[i]))
		}
		if a, b, c, d := min(v[0], v[2]), min(v[1], v[3]), max(v[0], v[2]), max(v[1], v[3]); c-a >= 10 && d-b >= 10 && c-a < 50000 && d-b < 50000 {
			x, y, x2, y2 = a, b, c, d
			break
		}
	}
	turns = int(math.Round(number(f.get(p.box["Rotate"]))/90)) % 4
	return x, y, x2, y2, (turns + 4) % 4
}

func side(w, h float64, turns int) (int, int) {
	k := PageSide / max(w, h)
	a, b := max(1, int(math.Round(w*k))), max(1, int(math.Round(h*k)))
	if turns%2 == 1 {
		return b, a
	}
	return a, b
}

// visible tells whether pictures cover the page, and all can be opened; and the size its
// picture will have.
func (f *file) visible(p page, photos []photo) (w, h int, ok bool) {
	x, y, x2, y2, turns := f.box(p)
	area := 0.0
	for _, ph := range photos {
		a := max(0, min(ph.x2, x2)-max(ph.x, x)) * max(0, min(ph.y2, y2)-max(ph.y, y))
		if a == 0 {
			continue
		}
		if !f.opens(ph.s) {
			if a > 0.02*(x2-x)*(y2-y) {
				return 0, 0, false
			}
			continue
		}
		area += a
	}
	w, h = side(x2-x, y2-y, turns)
	return w, h, area >= 0.6*(x2-x)*(y2-y)
}

// last filter of a picture, and its parameters.
func (f *file) lastFilter(d dict) (name, dict) {
	filter, parms := f.get(d["Filter"]), f.get(d["DecodeParms"])
	if l, ok := filter.([]any); ok {
		if len(l) == 0 {
			return "", nil
		}
		each, _ := parms.([]any)
		filter, parms = f.get(l[len(l)-1]), nil
		if len(each) == len(l) {
			parms = f.get(each[len(each)-1])
		}
	}
	n, _ := filter.(name)
	p, _ := parms.(dict)
	return n, p
}

type shape struct {
	w, h, bits, parts int
	palette           []byte // of three colours each
	inverted, mask    bool
}

func (f *file) shape(s stream) (shape, bool) {
	var o shape
	o.w, _ = f.get(s.dict["Width"]).(int)
	o.h, _ = f.get(s.dict["Height"]).(int)
	o.bits, _ = f.get(s.dict["BitsPerComponent"]).(int)
	o.mask = f.get(s.dict["ImageMask"]) == true
	if o.mask {
		o.bits, o.parts = 1, 1
	}
	if l, _ := f.get(s.dict["Decode"]).([]any); len(l) >= 2 {
		o.inverted = number(f.get(l[0])) > number(f.get(l[1]))
	}
	if o.w < 1 || o.h < 1 || o.w > 1<<16 || o.h > 1<<16 || o.w*o.h > maxScan {
		return o, false
	}
	var parts func(v any) int
	parts = func(v any) int {
		switch cs := f.get(v).(type) {
		case name:
			return map[name]int{"DeviceRGB": 3, "DeviceGray": 1, "RGB": 3, "G": 1}[cs]
		case []any:
			if len(cs) == 0 {
				return 0
			}
			switch f.get(cs[0]) {
			case name("CalRGB"):
				return 3
			case name("CalGray"):
				return 1
			case name("ICCBased"):
				if len(cs) > 1 {
					if p, ok := f.get(cs[1]).(stream); ok {
						n, _ := f.get(p.dict["N"]).(int)
						return n
					}
				}
			}
		}
		return 0
	}
	if o.parts == 0 {
		o.parts = parts(s.dict["ColorSpace"])
	}
	if cs, ok := f.get(s.dict["ColorSpace"]).([]any); ok && len(cs) == 4 && f.get(cs[0]) == name("Indexed") {
		base := parts(cs[1])
		var table []byte
		switch v := f.get(cs[3]).(type) {
		case []byte:
			table = v
		case stream:
			table, _ = f.decoded(v)
		}
		if base != 1 && base != 3 {
			return o, false
		}
		for i := 0; i+base <= len(table); i += base {
			c := table[i : i+base]
			o.palette = append(o.palette, c[0], c[base/2], c[base-1])
		}
		o.parts = 1
		if len(o.palette) == 0 {
			return o, false
		}
	}
	return o, true
}

// opens says whether picture can read it.
func (f *file) opens(s stream) bool {
	o, ok := f.shape(s)
	if !ok {
		return false
	}
	n, p := f.lastFilter(s.dict)
	switch n {
	case "DCTDecode", "DCT":
		_, several := f.get(s.dict["Filter"]).([]any)
		return !several || len(f.get(s.dict["Filter"]).([]any)) == 1
	case "CCITTFaxDecode", "CCF":
		k := number(f.get(p["K"]))
		if l, ok := f.get(s.dict["Filter"]).([]any); ok && len(l) > 1 {
			return false
		}
		return k < 0
	case "JPXDecode", "JBIG2Decode", "Crypt":
		return false
	}
	if pred, _ := f.get(p["Predictor"]).(int); pred == 2 {
		return false
	}
	return (o.parts == 1 || o.parts == 3) && (o.bits == 8 || o.parts == 1 && (o.bits == 1 || o.bits == 2 || o.bits == 4))
}

// picture gives the points of a picture.
func (f *file) picture(s stream) image.Image {
	o, ok := f.shape(s)
	if !ok || !f.opens(s) {
		return nil
	}
	n, p := f.lastFilter(s.dict)
	switch n {
	case "DCTDecode", "DCT":
		data, err := f.raw(s)
		if err != nil {
			return nil
		}
		if c, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil || c.Width*c.Height > maxScan {
			return nil
		}
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			return nil
		}
		return img
	case "CCITTFaxDecode", "CCF":
		data, err := f.raw(s)
		if err != nil {
			return nil
		}
		w := 1728
		if v, ok := f.get(p["Columns"]).(int); ok {
			w = v
		}
		if w < 1 || w > 1<<16 || w*o.h > maxScan {
			return nil
		}
		img, read := group4(data, w, o.h, f.get(p["EncodedByteAlign"]) == true)
		if read < o.h/2 {
			return nil // more is lost than read
		}
		if (f.get(p["BlackIs1"]) == true) != o.inverted {
			for i := range img.Pix {
				img.Pix[i] = 255 - img.Pix[i]
			}
		}
		return img
	}
	data, err := f.points(s, p, o)
	if err != nil {
		return nil
	}
	row := (o.w*o.parts*o.bits + 7) / 8
	if len(data) < row*o.h {
		return nil
	}
	if o.parts == 3 {
		img := image.NewRGBA(image.Rect(0, 0, o.w, o.h))
		for i := range o.w * o.h {
			c := data[3*i : 3*i+3]
			img.Pix[4*i], img.Pix[4*i+1], img.Pix[4*i+2], img.Pix[4*i+3] = c[0], c[1], c[2], 255
		}
		return img
	}
	top := 1<<o.bits - 1
	at := func(x, y int) int {
		bit := x * o.bits
		return int(data[y*row+bit/8]>>(8-o.bits-bit%8)) & top
	}
	if o.palette != nil {
		img := image.NewRGBA(image.Rect(0, 0, o.w, o.h))
		for i := range o.w * o.h {
			c := min(at(i%o.w, i/o.w), len(o.palette)/3-1) * 3
			img.Pix[4*i], img.Pix[4*i+1], img.Pix[4*i+2], img.Pix[4*i+3] = o.palette[c], o.palette[c+1], o.palette[c+2], 255
		}
		return img
	}
	img := image.NewGray(image.Rect(0, 0, o.w, o.h))
	for i := range img.Pix {
		v := at(i%o.w, i/o.w) * 255 / top
		if o.inverted {
			v = 255 - v
		}
		img.Pix[i] = uint8(v)
	}
	return img
}

// points decodes what is no JPEG nor fax. Predictors count here in whole points, which the
// rest of the package has no use for.
func (f *file) points(s stream, p dict, o shape) ([]byte, error) {
	pred, _ := f.get(p["Predictor"]).(int)
	if pred < 10 {
		return f.decoded(s)
	}
	bare := dict{}
	for k, v := range s.dict {
		bare[k] = v
	}
	delete(bare, "DecodeParms")
	if l, ok := f.get(s.dict["Filter"]).([]any); ok && len(l) > 1 {
		return nil, errSyntax
	}
	data, err := f.decoded(stream{dict: bare, at: s.at})
	if err != nil {
		return nil, err
	}
	return unfilter(data, (o.w*o.parts*o.bits+7)/8, max(1, o.parts*o.bits/8)), nil
}

// unfilter undoes the filters of PNG, for points of some bytes.
func unfilter(in []byte, row, point int) []byte {
	out := make([]byte, 0, len(in))
	prev := make([]byte, row)
	for len(in) > row {
		kind, line := in[0], in[1:row+1]
		in = in[row+1:]
		for i := range line {
			var left, corner byte
			if i >= point {
				left, corner = line[i-point], prev[i-point]
			}
			switch kind {
			case 1:
				line[i] += left
			case 2:
				line[i] += prev[i]
			case 3:
				line[i] += byte((int(left) + int(prev[i])) / 2)
			case 4:
				line[i] += paeth(int(left), int(prev[i]), int(corner))
			}
		}
		out = append(out, line...)
		prev = line
	}
	return out
}

// draw lays the pictures of a page at their places, as it is shown. nil when none opens.
func (f *file) draw(ctx context.Context, p page, photos []photo) image.Image {
	x0, y0, x1, y1, turns := f.box(p)
	w, h := side(x1-x0, y1-y0, turns)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range out.Pix {
		out.Pix[i] = 255
	}
	k := max(x1-x0, y1-y0) / PageSide
	// Of a point of the picture given, its place on the sheet.
	place := func(x, y float64) (float64, float64) {
		switch turns {
		case 1:
			return x0 + y*k, y0 + x*k
		case 2:
			return x1 - x*k, y0 + y*k
		case 3:
			return x1 - y*k, y1 - x*k
		}
		return x0 + x*k, y1 - y*k
	}
	drawn := false
	for _, ph := range photos {
		if ctx.Err() != nil {
			return nil
		}
		m := ph.m
		det := m[0]*m[3] - m[1]*m[2]
		if math.Abs(det) < 1 || ph.x2 <= x0 || ph.x >= x1 || ph.y2 <= y0 || ph.y >= y1 {
			continue
		}
		src := f.picture(ph.s)
		if src == nil {
			continue
		}
		drawn = true
		o, _ := f.shape(ph.s)
		b := src.Bounds()
		sw, sh := float64(b.Dx()), float64(b.Dy())
		into := func(x, y float64) (float64, float64) { // the sheet to the picture's points
			x, y = x-m[4], y-m[5]
			return (x*m[3] - y*m[2]) / det * sw, (1 - (y*m[0]-x*m[1])/det) * sh
		}
		// So many samples to a point as the picture is finer.
		n := min(6, max(1, int(math.Ceil(k*math.Sqrt(sw*sh/math.Abs(det))))))
		gray, _ := src.(*image.Gray)
		for y := range h {
			for x := range w {
				var r, g, bl, hit uint32
				for j := range n * n {
					u, v := into(place(float64(x)+(float64(j%n)+0.5)/float64(n), float64(y)+(float64(j/n)+0.5)/float64(n)))
					if u < 0 || v < 0 || u >= sw || v >= sh {
						continue
					}
					if gray != nil {
						c := uint32(gray.Pix[int(v)*gray.Stride+int(u)])
						if o.mask && c > 127 {
							continue // see-through
						}
						r, g, bl, hit = r+c, g+c, bl+c, hit+1
						continue
					}
					c := color.RGBAModel.Convert(src.At(b.Min.X+int(u), b.Min.Y+int(v))).(color.RGBA)
					r, g, bl, hit = r+uint32(c.R), g+uint32(c.G), bl+uint32(c.B), hit+1
				}
				if hit == 0 {
					continue
				}
				i, all := out.PixOffset(x, y), uint32(n*n)
				rest := all - hit
				out.Pix[i] = uint8((r + rest*uint32(out.Pix[i])) / all)
				out.Pix[i+1] = uint8((g + rest*uint32(out.Pix[i+1])) / all)
				out.Pix[i+2] = uint8((bl + rest*uint32(out.Pix[i+2])) / all)
			}
		}
	}
	if !drawn {
		return nil
	}
	return out
}
