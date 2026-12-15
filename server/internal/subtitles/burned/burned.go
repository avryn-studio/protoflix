// Package burned finds text burned into the picture: the lines a film carries
// to translate another language, which no track holds. It only says when and
// where there seems to be some; reading it is someone else's work.
//
// It looks at the bottom of small grey pictures for thin bright strokes with
// dark on both sides, gathered in centred lines, that stay still while the film
// moves. Credits, set to the left or the right, are left out; what remains by
// mistake is for the reader to refuse.
package burned

import "math/bits"

// Size of the pictures read: the whole width, the bottom of the height. FFmpeg
// makes them (see Filter in the caller); Height covers two lines of text in any
// usual shape of picture.
const (
	Width  = 640
	Height = 144
	// PerSecond is how many pictures are read for each second: a line starts and
	// ends within a quarter of a second of what is found.
	PerSecond = 4
	stepMs    = 1000 / PerSecond
)

const (
	brightest  = 150 // a stroke is at least this bright
	contrast   = 55  // and stands out this much on both sides
	reach      = 5   // within this many pixels
	minStrokes = 3   // strokes on a row of text
	minRows    = 6   // rows of a line of text
	maxRows    = 24  // and the most there can be, unless the picture is stretched (Tall)
	wordGap    = 22  // pixels between two words at most
	minWide    = 18
	offCentre  = 26  // pixels between the middle of a line and the picture's
	still      = 0.6 // of the strokes are where they were
	shortest   = 500 // ms
)

// Passage is one text that stays on screen.
type Passage struct {
	StartMs, EndMs int64
	// Top and Bottom bound the text, in rows of the pictures read; Left and Right,
	// in columns.
	Top, Bottom, Left, Right int
}

const words = Width / 64

type mask [Height][words]uint64

// Scanner reads the pictures in order.
type Scanner struct {
	// Tall is the most rows a line of text takes, maxRows when zero: the pictures
	// have one size whatever the film's shape, so a wide film's letters are taller.
	Tall     int
	n        int64
	last     mask
	current  *Passage
	seen     mask // the strokes of the current passage
	strokes  int
	passages []Passage
}

// Add reads the next picture: Width × Height grey bytes.
func (s *Scanner) Add(frame []byte) {
	at := s.n * stepMs
	s.n++
	m := strokesOf(frame)
	if s.current != nil {
		if common(&m, &s.seen, s.current.Top, s.current.Bottom) >= int(still*float64(s.strokes)) {
			s.current.EndMs = at + stepMs
			s.last = m
			return
		}
		s.close()
	}
	// What has not moved since the picture before.
	var kept mask
	for y := range m {
		for w := range m[y] {
			kept[y][w] = m[y][w] & s.last[y][w]
		}
	}
	if p, text, ok := lines(&kept, max(s.Tall, maxRows)); ok {
		p.StartMs, p.EndMs = max(at-stepMs, 0), at+stepMs
		s.current = &p
		s.seen, s.strokes = text, common(&text, &text, p.Top, p.Bottom)
	}
	s.last = m
}

// Passages ends the reading and gives what was found.
func (s *Scanner) Passages() []Passage {
	s.close()
	return s.passages
}

func (s *Scanner) close() {
	if s.current != nil && s.current.EndMs-s.current.StartMs >= shortest {
		s.passages = append(s.passages, *s.current)
	}
	s.current = nil
}

// strokesOf marks the thin bright strokes of a picture.
func strokesOf(frame []byte) mask {
	var m mask
	for y := range Height {
		row := frame[y*Width : (y+1)*Width]
		for x := reach; x < Width-reach; x++ {
			v := int(row[x])
			if v < brightest {
				continue
			}
			left, right := 255, 255
			for d := 1; d <= reach; d++ {
				left, right = min(left, int(row[x-d])), min(right, int(row[x+d]))
			}
			if v-left >= contrast && v-right >= contrast {
				m[y][x/64] |= 1 << (x % 64)
			}
		}
	}
	return m
}

func common(a, b *mask, top, bottom int) int {
	n := 0
	for y := top; y < bottom; y++ {
		for w := range words {
			n += bits.OnesCount64(a[y][w] & b[y][w])
		}
	}
	return n
}

// lines finds the centred lines of text of a picture: where they are, and their
// strokes alone.
func lines(m *mask, tall int) (at Passage, text mask, ok bool) {
	at.Top, at.Left = Height, Width
	for y := 0; y < Height; {
		if from, to, good := span(m, y); good {
			end, left, right := y, from, to
			for end < Height {
				f, t, good := span(m, end)
				if !good {
					break
				}
				left, right = min(left, f), max(right, t)
				end++
			}
			if n := end - y; n >= minRows && n <= tall && right-left >= minWide &&
				abs((left+right)/2-Width/2) <= offCentre && dense(m, y, end, left, right) {
				at.Top, at.Bottom, ok = min(at.Top, y), end, true
				at.Left, at.Right = min(at.Left, left), max(at.Right, right+1)
				for r := y; r < end; r++ {
					for x := left; x <= right; x++ {
						text[r][x/64] |= m[r][x/64] & (1 << (x % 64))
					}
				}
			}
			y = end
		}
		y++
	}
	return at, text, ok
}

// span gives the words of a row nearest the middle of the picture: strokes no
// further apart than words are.
func span(m *mask, y int) (from, to int, ok bool) {
	best := Width
	start, prev, count := -1, -1, 0
	end := func() {
		if start >= 0 && count >= minStrokes {
			if off := abs((start+prev)/2 - Width/2); off < best {
				best, from, to, ok = off, start, prev, true
			}
		}
	}
	for x := range Width {
		if m[y][x/64]&(1<<(x%64)) == 0 {
			continue
		}
		if start < 0 || x-prev > wordGap {
			end()
			start, count = x, 0
		}
		if count == 0 || x > prev+1 {
			count++
		}
		prev = x
	}
	end()
	return from, to, ok && best <= 3*offCentre
}

// dense tells letters from a few scattered glints and from a bright texture.
func dense(m *mask, top, bottom, left, right int) bool {
	n := common(m, m, top, bottom)
	area := (bottom - top) * (right - left + 1)
	return n*100 >= area*8 && n*100 <= area*55
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
