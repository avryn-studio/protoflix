package catalog

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"testing"
)

func paint(t *testing.T, w, h int, at func(x, y int) color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, at(x, y))
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestImageTone(t *testing.T) {
	red := color.NRGBA{200, 30, 40, 255}
	blue := color.NRGBA{20, 60, 180, 255}
	got, ok := analyzeImage(paint(t, 300, 200, func(_, _ int) color.Color { return red }))
	if !ok || got.Color != "#c81e28" || got.FocusX != 0.5 {
		t.Fatalf("plain: %+v, %v", got, ok)
	}
	// Black bars do not make a film black.
	got, ok = analyzeImage(paint(t, 300, 200, func(_, y int) color.Color {
		if y < 60 || y >= 140 {
			return color.NRGBA{0, 0, 0, 255}
		}
		return blue
	}))
	if !ok || got.Color != "#143cb4" {
		t.Fatalf("bars: %+v, %v", got, ok)
	}
	// The subject is where the detail is.
	rnd := rand.New(rand.NewPCG(1, 2))
	detail := func(from, to int) func(x, y int) color.Color {
		return func(x, _ int) color.Color {
			if x >= from && x < to {
				v := uint8(rnd.IntN(256))
				return color.NRGBA{v, v, v, 255}
			}
			return color.NRGBA{40, 50, 70, 255}
		}
	}
	if got, ok = analyzeImage(paint(t, 640, 360, detail(480, 600))); !ok || got.FocusX < 0.75 || got.FocusX > 0.95 {
		t.Fatalf("on the right: %+v, %v", got, ok)
	}
	if got, ok = analyzeImage(paint(t, 640, 360, detail(40, 160))); !ok || got.FocusX < 0.05 || got.FocusX > 0.25 {
		t.Fatalf("on the left: %+v, %v", got, ok)
	}
	// A logo: its letters, not what is behind them.
	got, ok = analyzeImage(paint(t, 200, 100, func(x, _ int) color.Color {
		if x < 100 {
			return color.NRGBA{0, 0, 0, 0}
		}
		return red
	}))
	if !ok || got.Color != "#c81e28" {
		t.Fatalf("logo: %+v, %v", got, ok)
	}
	// Nothing to read.
	if _, ok = analyzeImage(paint(t, 20, 20, func(_, _ int) color.Color { return color.NRGBA{} })); ok {
		t.Fatal("fully transparent read")
	}
	if _, ok = analyzeImage([]byte("\xff\xd8jpeg")); ok {
		t.Fatal("garbage read")
	}
	// Small images have fewer points than the grid.
	if _, ok = analyzeImage(paint(t, 1, 1, func(_, _ int) color.Color { return red })); !ok {
		t.Fatal("one pixel")
	}
}
