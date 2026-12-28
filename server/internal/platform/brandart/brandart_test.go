package brandart

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestIconHoldsEverySize(t *testing.T) {
	ico := Icon()
	n := int(binary.LittleEndian.Uint16(ico[4:]))
	if n != len(iconSizes) {
		t.Fatalf("%d images", n)
	}
	for i, size := range iconSizes {
		e := ico[6+16*i:]
		length, at := binary.LittleEndian.Uint32(e[8:]), binary.LittleEndian.Uint32(e[12:])
		img, err := png.Decode(bytes.NewReader(ico[at : at+length]))
		if err != nil || img.Bounds().Dx() != size {
			t.Fatalf("%d: %v", size, err)
		}
		if _, _, _, a := img.At(size/2, size/2).RGBA(); a != 0xffff {
			t.Errorf("%d: the middle is not opaque", size)
		}
		if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
			t.Errorf("%d: the corner is not empty", size)
		}
	}
}

// PF_ART=<folder> writes the pictures, to look at them.
func TestLook(t *testing.T) {
	dir := os.Getenv("PF_ART")
	if dir == "" {
		t.Skip("PF_ART is not set")
	}
	for name, light := range map[string]float64{"0": 0, "3": .3, "6": .6, "9": 1} {
		c := NewCanvas(1380, 870)
		NewScene(c.W, c.H).Draw(c, light, 0)
		c.Fill(Mark(80, 60, 48), Accent)
		img := image.NewRGBA(image.Rect(0, 0, c.W, c.H))
		for i := 0; i < len(c.Pix); i += 4 {
			img.Set(i/4%c.W, i/4/c.W, color.RGBA{c.Pix[i+2], c.Pix[i+1], c.Pix[i], 255})
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "scene"+name+".png"), b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// The pages of the setup program write in their left half, whatever the light:
// WCAG asks 4.5 to 1 for small text.
func TestTextStaysReadableOnTheScene(t *testing.T) {
	const w, h = 920, 580
	lum := func(r, g, b uint8) float64 {
		f := func(v uint8) float64 {
			x := float64(v) / 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*f(r) + 0.7152*f(g) + 0.0722*f(b)
	}
	s, c := NewScene(w, h), NewCanvas(w, h)
	for _, light := range []float64{0, 0.5, 0.9, 1} {
		s.Draw(c, light, 0)
		for _, zone := range []struct {
			name  string
			right int
			ink   float64
		}{{"small text", 440, lum(0xa3, 0xa3, 0xaa)}, {"text", 508, lum(0xc9, 0xc9, 0xcd)}} {
			worst, at := 21.0, 0
			for y := 220; y < 470; y++ {
				for x := 56; x < zone.right; x++ {
					i := (y*w + x) * 4
					if r := (zone.ink + 0.05) / (lum(c.Pix[i+2], c.Pix[i+1], c.Pix[i]) + 0.05); r < worst {
						worst, at = r, x
					}
				}
			}
			t.Logf("light %.1f, %s: %.2f at x=%d", light, zone.name, worst, at)
			if worst < 4.5 {
				t.Errorf("light %.1f, %s: contrast %.2f", light, zone.name, worst)
			}
		}
	}
}
