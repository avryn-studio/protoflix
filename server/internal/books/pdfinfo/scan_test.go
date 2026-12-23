package pdfinfo

import (
	"bytes"
	"errors"
	"fmt"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"protoflix/server/internal/books/booktest"
)

func bitsOf(s string) []byte {
	s = strings.Join(strings.Fields(s), "")
	out := make([]byte, (len(s)+7)/8)
	for i, c := range s {
		if c == '1' {
			out[i/8] |= 0x80 >> (i % 8)
		}
	}
	return out
}

func TestGroup4(t *testing.T) {
	// Eight across: 2 white, 3 black, 3 white; the same; one to the right; all white.
	data := bitsOf("001 0111 10  1   1 1 1   011 011 1   0001 1")
	img, n := group4(data, 8, 4, false)
	want := []string{"..###...", "..###...", "...###..", "........"}
	for y, w := range want {
		got := ""
		for x := range 8 {
			got += map[bool]string{true: "#", false: "."}[img.GrayAt(x, y).Y == 0]
		}
		if got != w {
			t.Errorf("line %d: %s", y, got)
		}
	}
	if n != 4 {
		t.Fatal(n)
	}
	if _, n := group4(data[:1], 8, 4, false); n != 0 {
		t.Fatal("cut short", n)
	}
	for c, l := range runCodes {
		if len(l) != 64+27+13 {
			t.Fatal(c, len(l))
		}
		for k := range l { // no code begins another
			for k >>= 1; k > 1; k >>= 1 {
				if _, ok := l[k]; ok {
					t.Fatalf("%b", k)
				}
			}
		}
	}
}

func TestLook(t *testing.T) {
	jpg := booktest.JPEG(612, 792)
	pdf := booktest.PDF{Scan: jpg, Scans: 2, Pages: []string{"words hidden here", "", "A page that was typed, with enough of a text."}}.Build()
	d, scans, err := Look(t.Context(), bytes.NewReader(pdf), int64(len(pdf)))
	if err != nil || len(scans) != 2 || scans[0].Letters < 10 || scans[1].Letters != 0 || scans[0].Height != PageSide || scans[0].Width != 1391 {
		t.Fatal(err, scans)
	}
	if len(d.Blocks) != 1 || d.Blocks[0].Page != 2 {
		t.Fatalf("%+v", d.Blocks)
	}
	b, err := Picture(t.Context(), bytes.NewReader(pdf), int64(len(pdf)), 0)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil || img.Bounds().Dx() != 1391 || img.Bounds().Dy() != PageSide {
		t.Fatal(err, img.Bounds())
	}
	near := func(x, y int, want color.RGBA) {
		r, g, bl, _ := img.At(x, y).RGBA()
		for i, d := range []int{int(r>>8) - int(want.R), int(g>>8) - int(want.G), int(bl>>8) - int(want.B)} {
			if d > 12 || d < -12 {
				t.Errorf("(%d,%d) colour %d off by %d", x, y, i, d)
			}
		}
	}
	near(10, 10, color.RGBA{40, 60, 120, 255})
	near(1380, 1790, color.RGBA{198, 179, 120, 255})
	if _, err := Picture(t.Context(), bytes.NewReader(pdf), int64(len(pdf)), 2); !errors.Is(err, ErrPictures) {
		t.Fatal(err)
	}
}

// A kind of picture nobody here opens is said, not given as a blank page.
func TestLookUnknownKind(t *testing.T) {
	jpg := "abc"
	pdf := booktest.PDF{Scan: []byte(jpg), Scans: 1, Pages: []string{""}}.Build()
	pdf = bytes.Replace(pdf, []byte("/DCTDecode "), []byte("/JPXDecode "), 1)
	if _, _, err := Look(t.Context(), bytes.NewReader(pdf), int64(len(pdf))); !errors.Is(err, ErrPictures) {
		t.Fatal(err)
	}
	if _, err := ReadText(t.Context(), bytes.NewReader(pdf), int64(len(pdf))); !errors.Is(err, ErrScanned) {
		t.Fatal(err)
	}
}

// The four quarter turns, each with a dark top left corner to find.
func TestTurned(t *testing.T) {
	for turns := range 4 {
		dark := "\x00\xff\xff\xff" // one row of four grey points, two by two
		obj := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceGray /BitsPerComponent 8 /Length 4 >>\nstream\n%s\nendstream", dark)
		pdf := booktest.PDF{Scans: 1, Pages: []string{""}, Image: obj, Tree: fmt.Sprintf("/Rotate %d", 90*turns)}.Build()
		f, pages, _, err := openPages(bytes.NewReader(pdf), int64(len(pdf)))
		if err != nil {
			t.Fatal(err)
		}
		ops := 0
		p := &painter{f: f, fonts: map[int]*font{}, ops: &ops}
		p.run(f.contents(pages[0].dict), pages[0].res, identity, 0)
		img := f.draw(t.Context(), pages[0], p.photos)
		if img == nil {
			t.Fatal("nothing drawn", turns)
		}
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		if (w > h) != (turns%2 == 1) {
			t.Fatal(turns, w, h)
		}
		corners := [4][2]int{{w / 4, h / 4}, {3 * w / 4, h / 4}, {3 * w / 4, 3 * h / 4}, {w / 4, 3 * h / 4}}
		for i, c := range corners { // clockwise, as the page turns
			r, _, _, _ := img.At(c[0], c[1]).RGBA()
			if (r < 0x8000) != (i == turns) {
				t.Errorf("turned %d times, corner %d: %x", turns, i, r)
			}
		}
	}
}
