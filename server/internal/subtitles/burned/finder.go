package burned

import (
	"bytes"
	"image"
	"image/jpeg"
)

// Detail is how much finer than the scanner's the pictures of a Finder are: they
// are for a reader.
const (
	Detail = 2
	// Share of the picture's height looked at, from the bottom.
	Share = 0.225
	// margin kept above and under the text found: a line the scanner missed next
	// to one it saw is still read. Like tallest, in the scanner's columns, which
	// have the same size in films of any shape.
	margin  = 8
	tallest = 20
	quality = 88
)

// Found is a passage with the picture of its text, as a JPEG.
type Found struct {
	Passage
	Picture []byte
}

// Finder finds the passages of a film and keeps one picture of each: the darkest
// each point was while the text stood still. Letters are bright and do not move,
// so the film behind them goes dark: easier to read, and less of it shown.
type Finder struct {
	// Wide and High are the film's picture: the bands are given back its shape.
	Wide, High int

	scan  Scanner
	small []byte
	acc   []byte
	held  []byte
	kept  bool
	n     int
	found []Found
}

// Add reads the next picture: Detail × Width by Detail × Height grey bytes.
func (f *Finder) Add(frame []byte) {
	if f.small == nil {
		f.small = make([]byte, Width*Height)
		f.acc = make([]byte, len(frame))
		f.held = make([]byte, len(frame))
		f.scan.Tall = f.rows(tallest)
	}
	const w = Width * Detail
	for y := range Height {
		for x := range Width {
			sum := 0
			for dy := range Detail {
				for dx := range Detail {
					sum += int(frame[(y*Detail+dy)*w+x*Detail+dx])
				}
			}
			f.small[y*Width+x] = byte(sum / (Detail * Detail))
		}
	}
	before := f.scan.current
	f.scan.Add(f.small)
	f.settle()
	switch now := f.scan.current; {
	case now == nil:
		return
	case now != before:
		f.kept = false
	default:
		// The picture before this one was not the last, which may be fading out.
		if !f.kept {
			copy(f.acc, f.held)
			f.kept = true
		} else {
			for i, v := range f.held {
				f.acc[i] = min(f.acc[i], v)
			}
		}
	}
	copy(f.held, frame)
}

// settle keeps the picture of a passage the scanner has just ended.
func (f *Finder) settle() {
	if f.n == len(f.scan.passages) {
		return
	}
	f.n = len(f.scan.passages)
	src := f.held
	if f.kept {
		src = f.acc
	}
	p := f.scan.passages[f.n-1]
	f.found = append(f.found, Found{Passage: p, Picture: f.band(src, p)})
}

// Found ends the reading and gives the passages.
func (f *Finder) Found() []Found {
	f.scan.close()
	f.settle()
	return f.found
}

// rows turns a length in the scanner's columns into its rows.
func (f *Finder) rows(n int) int {
	wide, high := float64(f.Wide), float64(f.High)
	if wide <= 0 || high <= 0 {
		wide, high = 16, 9
	}
	return int(float64(n)*Height*wide/(Share*high*Width) + 0.5)
}

// band cuts the rows of a passage out and gives them the film's shape.
func (f *Finder) band(src []byte, p Passage) []byte {
	const w = Width * Detail
	top, bottom := max(p.Top-f.rows(margin), 0)*Detail, min(p.Bottom+f.rows(margin), Height)*Detail
	rows := bottom - top
	high := rows
	if f.Wide > 0 && f.High > 0 {
		// The rows read cover Share of the height, the columns all the width.
		high = int(float64(rows) * float64(w) * Share * float64(f.High) / (float64(f.Wide) * Height * Detail))
	}
	high = min(max(high, 16), rows*2)
	img := image.NewGray(image.Rect(0, 0, w, high))
	for y := range high {
		from := top + y*rows/high
		to := max(top+(y+1)*rows/high, from+1)
		for x := range w {
			sum := 0
			for r := from; r < to; r++ {
				sum += int(src[r*w+x])
			}
			img.Pix[y*img.Stride+x] = byte(sum / (to - from))
		}
	}
	return JPEG(img)
}

// JPEG writes a picture for a reader.
func JPEG(img image.Image) []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: quality}) // a buffer takes it all, at these sizes
	return b.Bytes()
}
