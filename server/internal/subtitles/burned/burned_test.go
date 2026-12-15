package burned

import "testing"

// picture draws "letters": bars two pixels wide, eight apart, on a grey that
// changes with each picture.
func picture(n, left, bars int) []byte {
	f := make([]byte, Width*Height)
	for i := range f {
		f[i] = byte(40 + (i/Width+i%Width/40+n*7)%30)
	}
	for b := range bars {
		for y := 95; y < 107; y++ {
			f[y*Width+left+b*8], f[y*Width+left+b*8+1] = 230, 230
		}
	}
	return f
}

func TestScanner(t *testing.T) {
	const bars = 20 // 154 pixels wide
	centred := (Width - 154) / 2
	var s Scanner
	for n := range 40 {
		switch {
		case n >= 8 && n < 16:
			s.Add(picture(n, centred, bars))
		case n >= 16 && n < 24: // another line at once, shorter
			s.Add(picture(n, Width/2-40, 10))
		case n >= 28 && n < 36: // a credit, on the left
			s.Add(picture(n, 30, bars))
		default:
			s.Add(picture(n, 0, 0))
		}
	}
	got := s.Passages()
	if len(got) != 2 {
		t.Fatalf("passages: %+v", got)
	}
	for i, want := range [][2]int64{{2000, 4000}, {4000, 6000}} {
		if p := got[i]; abs(int(p.StartMs-want[0])) > stepMs || abs(int(p.EndMs-want[1])) > stepMs || p.Top != 95 || p.Bottom != 107 {
			t.Errorf("passage %d: %+v, want about %v", i, p, want)
		}
	}
}

func TestScannerIgnoresAFlash(t *testing.T) {
	var s Scanner
	for n := range 12 {
		if n == 5 {
			s.Add(picture(n, (Width-154)/2, 20))
			continue
		}
		s.Add(picture(n, 0, 0))
	}
	if got := s.Passages(); len(got) != 0 {
		t.Fatalf("a text seen once was kept: %+v", got)
	}
}

// A wide film's picture is stretched to the size read: its letters take more rows.
func TestScannerTakesTheLettersOfAWideFilm(t *testing.T) {
	find := func(f Finder) int {
		s := Scanner{Tall: f.rows(tallest)}
		for range 8 {
			frame := make([]byte, Width*Height)
			for y := 60; y < 91; y++ { // 31 rows
				for x := 240; x < 400; x += 8 {
					frame[y*Width+x], frame[y*Width+x+1] = 255, 255
				}
			}
			s.Add(frame)
		}
		return len(s.Passages())
	}
	if n := find(Finder{Wide: 1280, High: 536}); n != 1 {
		t.Errorf("wide film: %d passages", n)
	}
	if n := find(Finder{Wide: 640, High: 480}); n != 0 { // too tall for a line there
		t.Errorf("old film: %d passages", n)
	}
}
