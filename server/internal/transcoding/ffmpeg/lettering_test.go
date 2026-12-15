package ffmpeg

import (
	"context"
	"testing"
	"time"
)

// A track of pictures comes out with its times, shown and gone.
func TestSubtitlePictures(t *testing.T) {
	ff, _ := tools(t)
	for _, codec := range []string{"copy", "dvdsub"} {
		t.Run(codec, func(t *testing.T) {
			dir := burnFixture(t, ff, 320, 180, 720, 576, 200, 480, 300, 40, codec)
			var lit []bool
			times, err := Engine{Path: ff}.SubtitlePictures(context.Background(), dir, "film.mkv", 1, 640, 360, 30*time.Second,
				func(_ int, f []byte) {
					on := false
					for _, v := range f {
						on = on || v > 40
					}
					lit = append(lit, on)
				})
			if err != nil {
				t.Fatal(err)
			}
			if len(times) != len(lit) {
				t.Fatalf("%d times for %d pictures", len(times), len(lit))
			}
			// This DVD track says no end: each picture stays the longest time.
			ends := map[string][2]int64{"copy": {4000, 22000}, "dvdsub": {2000 + longestPicture, 20000 + longestPicture}}[codec]
			near := func(a, b int64) bool { return a-b < 120 && b-a < 120 }
			seen := map[int64]int64{}
			for i, on := range lit {
				if on && times[i].StartMs < 30_000 && times[i].EndMs > times[i].StartMs {
					seen[times[i].StartMs/1000] = times[i].EndMs
				}
			}
			if len(seen) != 2 || !near(seen[2], ends[0]) || !near(seen[20], ends[1]) {
				t.Fatalf("shown: %v (%v)", seen, times)
			}
		})
	}
}

// The bottom of the picture, four times a second, at the size asked.
func TestBottomPictures(t *testing.T) {
	ff, _ := tools(t)
	dir := burnFixture(t, ff, 320, 180, 720, 576, 200, 480, 300, 40, "copy")
	n := 0
	if err := (Engine{Path: ff}).BottomPictures(context.Background(), dir, "film.mkv", 0, 1280, 288, 4, 0.225, 30*time.Second, func(f []byte) {
		if len(f) != 1280*288 {
			t.Fatal(len(f))
		}
		n++
	}); err != nil {
		t.Fatal(err)
	}
	if n < 118 || n > 122 {
		t.Fatalf("%d pictures for 30 s", n)
	}
}

// A line ends when its packet says, before the next one shows.
func TestShown(t *testing.T) {
	frames := frameTimes("#tb 0: 1/1000\n0, 1000, 1000, 1, 9, 0x0\n0, 1000, 1000, 1, 9, 0x0\n0, 5000, 5000, 1, 9, 0x0\n")
	packets := frameTimes("#tb 0: 1/90000\n0, 90000, 90000, 180000, 9, 0x0\n0, 450000, 450000, 0, 9, 0x0\n")
	got := shown(frames, packets)
	if len(got) != 3 || got[0].EndMs != 1000 || got[1].EndMs != 3000 || got[2].EndMs != 5000+longestPicture {
		t.Fatalf("%+v", got)
	}
}
