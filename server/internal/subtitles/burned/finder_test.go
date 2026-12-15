package burned

import (
	"bytes"
	"image/jpeg"
	"testing"
)

// The picture kept is of the text, the film behind it darkened, in the film's shape.
func TestFinder(t *testing.T) {
	f := Finder{Wide: 1920, High: 1080}
	for n := range 24 {
		small := picture(n, 0, 0)
		if n >= 8 && n < 16 {
			small = picture(n, (Width-154)/2, 20)
			if n%2 == 0 { // something bright moves behind
				for x := 100; x < 130; x++ {
					small[100*Width+x] = 255
				}
			}
		}
		big := make([]byte, Width*Height*Detail*Detail)
		for i := range big {
			big[i] = small[i/(Width*Detail)/Detail*Width+i%(Width*Detail)/Detail]
		}
		f.Add(big)
	}
	got := f.Found()
	if len(got) != 1 || got[0].Left < 235 || got[0].Right > 405 {
		t.Fatalf("%+v", got)
	}
	img, err := jpeg.Decode(bytes.NewReader(got[0].Picture))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	if b.Dx() != 1280 || b.Dy() != 45 { // 80 rows of 288, brought to 16:9
		t.Fatalf("size %v", b)
	}
	grey := func(x, y int) uint32 { r, _, _, _ := img.At(x, y).RGBA(); return r >> 8 }
	mid := b.Dy() / 2
	if v := grey((Width-154)/2*2+1, mid); v < 180 {
		t.Errorf("a letter came out at %d", v)
	}
	if v := grey(230, mid); v > 120 {
		t.Errorf("what moves stayed, at %d", v)
	}
}
