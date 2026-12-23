package pdfinfo

import (
	"image"
	"strings"
)

/*
 Group 4 of the fax (ITU-T T.6), the usual form of a page scanned in black and white.
 Each line is told by its differences with the one above.
*/

// runs of white and black, from 0 to 63 then by 64 up to 1728, as T.4 lists them.
const (
	whiteRuns = `00110101 000111 0111 1000 1011 1100 1110 1111 10011 10100 00111 01000 001000 000011 110100 110101
101010 101011 0100111 0001100 0001000 0010111 0000011 0000100 0101000 0101011 0010011 0100100 0011000 00000010 00000011 00011010
00011011 00010010 00010011 00010100 00010101 00010110 00010111 00101000 00101001 00101010 00101011 00101100 00101101 00000100 00000101 00001010
00001011 01010010 01010011 01010100 01010101 00100100 00100101 01011000 01011001 01011010 01011011 01001010 01001011 00110010 00110011 00110100
11011 10010 010111 0110111 00110110 00110111 01100100 01100101 01101000 01100111 011001100 011001101 011010010 011010011 011010100
011010101 011010110 011010111 011011000 011011001 011011010 011011011 010011000 010011001 010011010 011000 010011011`
	blackRuns = `0000110111 010 11 10 011 0011 0010 00011 000101 000100 0000100 0000101 0000111 00000100 00000111 000011000
0000010111 0000011000 0000001000 00001100111 00001101000 00001101100 00000110111 00000101000 00000010111 00000011000 000011001010 000011001011 000011001100 000011001101 000001101000 000001101001
000001101010 000001101011 000011010010 000011010011 000011010100 000011010101 000011010110 000011010111 000001101100 000001101101 000011011010 000011011011 000001010100 000001010101 000001010110 000001010111
000001100100 000001100101 000001010010 000001010011 000000100100 000000110111 000000111000 000000100111 000000101000 000001011000 000001011001 000000101011 000000101100 000001011010 000001100110 000001100111
0000001111 000011001000 000011001001 000001011011 000000110011 000000110100 000000110101 0000001101100 0000001101101 0000001001010 0000001001011 0000001001100 0000001001101 0000001110010 0000001110011
0000001110100 0000001110101 0000001110110 0000001110111 0000001010010 0000001010011 0000001010100 0000001010101 0000001011010 0000001011011 0000001100100 0000001100101`
	// 1792 to 2560, for both.
	longRuns = `00000001000 00000001100 00000001101 000000010010 000000010011 000000010100 000000010101 000000010110 000000010111 000000011100 000000011101 000000011110 000000011111`
)

// Ways a line follows the one above.
const (
	modePass = iota
	modeAcross
	modeUp0
	modeRight1
	modeRight2
	modeRight3
	modeLeft1
	modeLeft2
	modeLeft3
)

const modeCodes = `0001 001 1 011 000011 0000011 010 000010 0000010`

// codes gives a value by the bits read, a one put before them.
type codes map[uint32]int

func codesOf(list string, value func(i int) int, into codes) codes {
	for i, s := range strings.Fields(list) {
		k := uint32(1)
		for _, c := range s {
			k = k<<1 | uint32(c-'0')
		}
		into[k] = value(i)
	}
	return into
}

var (
	runLength = func(i int) int {
		if i < 64 {
			return i
		}
		return (i - 63) * 64
	}
	longLength = func(i int) int { return 1792 + 64*i }
	runCodes   = [2]codes{
		codesOf(longRuns, longLength, codesOf(whiteRuns, runLength, codes{})),
		codesOf(longRuns, longLength, codesOf(blackRuns, runLength, codes{})),
	}
	modes = codesOf(modeCodes, func(i int) int { return i }, codes{})
)

type bitReader struct {
	b  []byte
	at int
}

// next reads one code; false at the end, or on what is no code.
func (r *bitReader) next(c codes) (int, bool) {
	k := uint32(1)
	for range 13 {
		if r.at >= len(r.b)*8 {
			return 0, false
		}
		k = k<<1 | uint32(r.b[r.at/8]>>(7-r.at%8)&1)
		r.at++
		if v, ok := c[k]; ok {
			return v, true
		}
	}
	return 0, false
}

func (r *bitReader) run(color int) (int, bool) {
	total := 0
	for {
		n, ok := r.next(runCodes[color])
		if !ok {
			return 0, false
		}
		if total += n; n < 64 {
			return total, true
		}
	}
}

// group4 draws a page, white where the data ends too soon. aligned: each line starts on a
// byte.
func group4(data []byte, w, h int, aligned bool) (*image.Gray, int) {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	r := &bitReader{b: data}
	// Where the colour changes, white first; the line's width ends each list.
	above, line := []int{w, w, w}, []int(nil)
	for y := range h {
		if aligned {
			r.at = (r.at + 7) &^ 7
		}
		line = line[:0]
		a, color, k := -1, 0, 0
		for a < w {
			// b1: the first change above, right of a, to the other colour.
			for k > 0 && above[k-1] > a {
				k--
			}
			for k < len(above)-1 && (above[k] <= a || k%2 != color) && above[k] < w {
				k++
			}
			b1, b2 := above[k], w
			if k+1 < len(above) {
				b2 = above[k+1]
			}
			mode, ok := r.next(modes)
			if !ok {
				return img, y
			}
			switch mode {
			case modePass:
				a = b2
			case modeAcross:
				n, ok1 := r.run(color)
				m, ok2 := r.run(1 - color)
				if !ok1 || !ok2 {
					return img, y
				}
				from := max(a, 0)
				line = append(line, min(from+n, w), min(from+n+m, w))
				a = from + n + m
			default:
				to := b1
				if mode <= modeRight3 {
					to += mode - modeUp0
				} else {
					to -= mode - modeRight3
				}
				if to < max(a, 0) || to > w {
					return img, y
				}
				line = append(line, to)
				a, color = to, 1-color
			}
		}
		row := img.Pix[y*img.Stride:][:w]
		for i := 0; i < len(line); i += 2 {
			end := w
			if i+1 < len(line) {
				end = line[i+1]
			}
			for x := line[i]; x < end; x++ {
				row[x] = 0
			}
		}
		line = append(line, w, w, w)
		above, line = line, above
	}
	return img, h
}
