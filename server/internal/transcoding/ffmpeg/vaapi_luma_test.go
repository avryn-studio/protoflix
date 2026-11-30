package ffmpeg

import (
	"os"
	"path/filepath"
	"testing"
)

// A black picture from the card's tones is told from a picture.
func TestMeanLuma(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, y byte) string {
		b := make([]byte, 4*4*3/2)
		for i := range 16 {
			b[i] = y
		}
		for i := 16; i < len(b); i++ {
			b[i] = 128
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if m := meanLuma(write("black.yuv", 16), 16); m > litLuma {
		t.Errorf("black: %.0f, above %d", m, litLuma)
	}
	if m := meanLuma(write("lit.yuv", 120), 16); m <= litLuma {
		t.Errorf("a picture: %.0f, not above %d", m, litLuma)
	}
	if m := meanLuma(filepath.Join(dir, "none.yuv"), 16); m != 0 {
		t.Errorf("no file: %.0f", m)
	}
}
