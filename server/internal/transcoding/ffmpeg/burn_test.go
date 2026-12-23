package ffmpeg

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// supSegment writes one PGS segment.
func supSegment(b *bytes.Buffer, at time.Duration, kind byte, payload []byte) {
	b.WriteString("PG")
	binary.Write(b, binary.BigEndian, uint32(at.Seconds()*90000))
	binary.Write(b, binary.BigEndian, uint32(0))
	b.WriteByte(kind)
	binary.Write(b, binary.BigEndian, uint16(len(payload)))
	b.Write(payload)
}

func be16(v int) []byte { return []byte{byte(v >> 8), byte(v)} }

func join(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

// redBox writes a PGS track: a red box on a canvas, shown from on to off.
// ffmpeg cannot make bitmap subtitles from text: this is the real format.
func redBox(b *bytes.Buffer, canvasW, canvasH, x, y, w, h int, on, off time.Duration, number int) {
	pcs := func(state, objects byte) []byte {
		p := join(be16(canvasW), be16(canvasH), []byte{0x10}, be16(number), []byte{state, 0, 0, objects})
		if objects > 0 {
			p = join(p, be16(0), []byte{0, 0}, be16(x), be16(y))
		}
		return p
	}
	wds := join([]byte{1, 0}, be16(x), be16(y), be16(w), be16(h))
	var rle bytes.Buffer
	for range h {
		rle.Write([]byte{0, 0xC0 | byte(w>>8), byte(w), 1, 0, 0}) // w pixels of colour 1, end of line
	}
	n := rle.Len() + 4
	ods := join(be16(0), []byte{0, 0xC0, byte(n >> 16), byte(n >> 8), byte(n)}, be16(w), be16(h), rle.Bytes())
	supSegment(b, on, 0x16, pcs(0x80, 1))
	supSegment(b, on, 0x17, wds)
	supSegment(b, on, 0x14, []byte{0, 0, 1, 81, 240, 90, 255}) // red, opaque
	supSegment(b, on, 0x15, ods)
	supSegment(b, on, 0x80, nil)
	number++
	supSegment(b, off, 0x16, join(be16(canvasW), be16(canvasH), []byte{0x10}, be16(number), []byte{0, 0, 0, 0}))
	supSegment(b, off, 0x17, wds)
	supSegment(b, off, 0x80, nil)
}

// emptyStart opens the track at 0: ffmpeg shifts a file to its first
// timestamp, which would move every subtitle.
func emptyStart(b *bytes.Buffer, canvasW, canvasH int) {
	supSegment(b, 0, 0x16, join(be16(canvasW), be16(canvasH), []byte{0x10}, be16(100), []byte{0x80, 0, 0, 0}))
	supSegment(b, 0, 0x80, nil)
}

// burnFixture muxes a black film with a subtitle track: the box shows from
// 2 to 4 s and from 20 to 22 s, on the given canvas.
func burnFixture(t *testing.T, ff string, videoW, videoH, canvasW, canvasH, x, y, w, h int, codec string) string {
	t.Helper()
	dir := t.TempDir()
	var sup bytes.Buffer
	emptyStart(&sup, canvasW, canvasH)
	redBox(&sup, canvasW, canvasH, x, y, w, h, 2*time.Second, 4*time.Second, 0)
	redBox(&sup, canvasW, canvasH, x, y, w, h, 20*time.Second, 22*time.Second, 2)
	supPath := filepath.Join(t.TempDir(), "subs.sup")
	if err := os.WriteFile(supPath, sup.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(ff, "-nostdin", "-hide_banner", "-v", "error", "-y",
		"-f", "lavfi", "-t", "30", "-i", "color=black:size="+strconv.Itoa(videoW)+"x"+strconv.Itoa(videoH)+":rate=10", "-i", supPath,
		"-map", "0:v", "-map", "1:s", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:s", codec,
		filepath.Join(dir, "film.mkv")).CombinedOutput()
	if err != nil {
		t.Fatalf("fixture: %v\n%s", err, out)
	}
	return dir
}

// pixel reads one pixel of the output at a time, as RGB.
func pixel(t *testing.T, ff, playlist string, at time.Duration, x, y int) (r, g, b byte) {
	t.Helper()
	out, err := exec.Command(ff, "-nostdin", "-hide_banner", "-v", "error", "-allowed_extensions", "ALL", "-i", playlist,
		"-vf", "select=gte(t\\,"+secs(at)+"),format=rgb24,crop=1:1:"+strconv.Itoa(x)+":"+strconv.Itoa(y), "-frames:v", "1",
		"-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
	if err != nil || len(out) < 3 {
		var stderr []byte
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			stderr = ee.Stderr
		}
		t.Fatalf("frame at %v: %v, %d bytes: %s", at, err, len(out), stderr)
	}
	return out[0], out[1], out[2]
}

func secs(d time.Duration) string { return strconv.Itoa(int(d.Seconds())) }

func isRed(r, g, b byte) bool { return r > 150 && g < 90 && b < 90 }

func runBurn(t *testing.T, ff, dir string, w, h int, seek time.Duration) string {
	t.Helper()
	return runBurnWith(t, ff, dir, transcoding.VideoEncode{Width: w, Height: h}, seek)
}

// runBurnWith: the same with an encode's chain (its size in enc).
func runBurnWith(t *testing.T, ff, dir string, enc transcoding.VideoEncode, seek time.Duration) string {
	t.Helper()
	m, err := transcoding.NewManager(Engine{Path: ff}, transcoding.Options{Dir: filepath.Join(t.TempDir(), "t")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	sid, sub := id.New(), 1
	enc.Bitrate, enc.BurnSubtitle = 5e5, &sub
	spec := transcoding.Spec{Root: dir, RelPath: "film.mkv", VideoIndex: 0, VideoCodec: "h264", AudioIndex: -1, Seek: seek, Encode: &enc}
	if err := m.Start(context.Background(), sid, spec); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if in, ok := m.Info(sid); ok && in.Ended {
			if in.Failed {
				t.Fatal("run failed")
			}
			if in.Offset != seek {
				t.Fatalf("offset %v, want %v", in.Offset, seek)
			}
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	p, ok := m.File(sid, transcoding.PlaylistName)
	if !ok {
		t.Fatal("no playlist")
	}
	// The manager removes it at cleanup: keep a stable copy of the whole run.
	copyDir := t.TempDir()
	entries, err := os.ReadDir(filepath.Dir(p))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue // a run on an Nvidia card holds its CUDA cache (cudacache.go)
		}
		b, err := os.ReadFile(filepath.Join(filepath.Dir(p), e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(copyDir, e.Name()), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(copyDir, transcoding.PlaylistName)
}

func TestBurnInOfRealBitmapSubtitles(t *testing.T) {
	ff, _ := tools(t)
	check := func(t *testing.T, playlist string, at time.Duration, x, y int, want bool) {
		t.Helper()
		if r, g, b := pixel(t, ff, playlist, at, x, y); isRed(r, g, b) != want {
			t.Errorf("at %v, pixel (%d,%d) = %d,%d,%d: box shown should be %v", at, x, y, r, g, b, want)
		}
	}
	t.Run("PGS, same size", func(t *testing.T) {
		dir := burnFixture(t, ff, 640, 360, 640, 360, 220, 300, 200, 40, "copy")
		p := runBurn(t, ff, dir, 640, 360, 0)
		check(t, p, 3*time.Second, 320, 320, true)
		check(t, p, 1*time.Second, 320, 320, false)
		check(t, p, 10*time.Second, 320, 320, false)
		check(t, p, 21*time.Second, 320, 320, true)
		check(t, p, 25*time.Second, 320, 320, false)
		check(t, p, 3*time.Second, 50, 50, false) // only there
	})
	t.Run("PGS after a seek keeps its time", func(t *testing.T) {
		dir := burnFixture(t, ff, 640, 360, 640, 360, 220, 300, 200, 40, "copy")
		p := runBurn(t, ff, dir, 640, 360, 18*time.Second)
		check(t, p, 0, 320, 320, false)             // film at 18 s
		check(t, p, 3*time.Second, 320, 320, true)  // film at 21 s
		check(t, p, 6*time.Second, 320, 320, false) // film at 24 s
	})
	t.Run("PGS canvas on a cropped and smaller film", func(t *testing.T) {
		// A 1080p canvas, a 1920×800 film output at 960×400: the box stays in
		// the picture, near the bottom, at the canvas's scale.
		dir := burnFixture(t, ff, 1920, 800, 1920, 1080, 660, 900, 600, 120, "copy")
		p := runBurn(t, ff, dir, 960, 400, 0)
		// Canvas at half scale: 540 high on 400, moved up by 3/4 of the 140
		// lines: the box, at 450-510, comes to 345-405, cut only by its last lines.
		check(t, p, 3*time.Second, 480, 370, true)
		check(t, p, 3*time.Second, 480, 100, false)
		check(t, p, 10*time.Second, 480, 370, false)
	})
	t.Run("VobSub", func(t *testing.T) {
		dir := burnFixture(t, ff, 640, 360, 640, 360, 220, 300, 200, 40, "dvdsub")
		p := runBurn(t, ff, dir, 640, 360, 0)
		// ffmpeg's dvdsub encoder keeps no end time here, so only the start is told.
		check(t, p, 1*time.Second, 320, 320, false)
		check(t, p, 3*time.Second, 320, 320, true)
	})
	t.Run("SD canvas fills the picture", func(t *testing.T) {
		// 720×576 stored anamorphic, a 1024×576 output: stretched, not cut.
		dir := burnFixture(t, ff, 720, 576, 720, 576, 260, 500, 200, 40, "copy")
		p := runBurn(t, ff, dir, 1024, 576, 0)
		check(t, p, 3*time.Second, 512, 520, true)
		check(t, p, 3*time.Second, 200, 520, false)
	})
}

// A first subtitle far into the film must not hold back the first segment:
// the player would wait.
func TestBurnInStartsAtOnceWithoutSubtitleYet(t *testing.T) {
	ff, _ := tools(t)
	dir := t.TempDir()
	var sup bytes.Buffer
	emptyStart(&sup, 640, 360)
	redBox(&sup, 640, 360, 220, 300, 200, 40, 25*time.Second, 27*time.Second, 0)
	supPath := filepath.Join(t.TempDir(), "subs.sup")
	if err := os.WriteFile(supPath, sup.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(ff, "-nostdin", "-hide_banner", "-v", "error", "-y",
		"-f", "lavfi", "-t", "30", "-i", "color=black:size=640x360:rate=10", "-i", supPath,
		"-map", "0:v", "-map", "1:s", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:s", "copy",
		filepath.Join(dir, "film.mkv")).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v\n%s", err, out)
	}
	m, err := transcoding.NewManager(Engine{Path: ff}, transcoding.Options{Dir: filepath.Join(t.TempDir(), "t")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	m.Hardware() // the detection is not what is timed: up to 45 s on some machines
	sub := 1
	start := time.Now()
	if err := m.Start(context.Background(), id.New(), transcoding.Spec{Root: dir, RelPath: "film.mkv", VideoIndex: 0, VideoCodec: "h264", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 640, Height: 360, Bitrate: 5e5, BurnSubtitle: &sub}}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Fatalf("first segment after %v", d)
	}
}

// The same subtitles drawn by the card (cardburn.go), where this machine's
// card and FFmpeg can: the picture never leaves it.
func TestBurnInOnTheCard(t *testing.T) {
	ff, _ := tools(t)
	hw := Engine{Path: ff}.Hardware(context.Background())
	if !hw.OverlayCard {
		t.Skipf("no card that draws subtitles here (%q)", hw.Name)
	}
	on := func(w, h int) transcoding.VideoEncode {
		return transcoding.VideoEncode{Width: w, Height: h, Hardware: hw.Name, HWDecode: true, CardOverlay: true, FrameQueue1: hw.FrameQueue1}
	}
	if e := on(640, 360); !cardBurn(func() transcoding.VideoEncode { s := 1; e.BurnSubtitle = &s; return e }()) {
		t.Fatal("not drawn on the card")
	}
	check := func(t *testing.T, playlist string, at time.Duration, x, y int, want bool) {
		t.Helper()
		if r, g, b := pixel(t, ff, playlist, at, x, y); isRed(r, g, b) != want {
			t.Errorf("at %v, pixel (%d,%d) = %d,%d,%d: box shown should be %v", at, x, y, r, g, b, want)
		}
	}
	t.Run("PGS, same size", func(t *testing.T) {
		dir := burnFixture(t, ff, 640, 360, 640, 360, 220, 300, 200, 40, "copy")
		p := runBurnWith(t, ff, dir, on(640, 360), 0)
		check(t, p, 3*time.Second, 320, 320, true)
		check(t, p, 1*time.Second, 320, 320, false)
		check(t, p, 10*time.Second, 320, 320, false)
		check(t, p, 21*time.Second, 320, 320, true)
		check(t, p, 25*time.Second, 320, 320, false)
		check(t, p, 3*time.Second, 50, 50, false)
	})
	t.Run("PGS after a seek keeps its time", func(t *testing.T) {
		dir := burnFixture(t, ff, 640, 360, 640, 360, 220, 300, 200, 40, "copy")
		p := runBurnWith(t, ff, dir, on(640, 360), 18*time.Second)
		check(t, p, 0, 320, 320, false)
		check(t, p, 3*time.Second, 320, 320, true)
		check(t, p, 6*time.Second, 320, 320, false)
	})
	t.Run("PGS canvas on a cropped and smaller film", func(t *testing.T) {
		dir := burnFixture(t, ff, 1920, 800, 1920, 1080, 660, 900, 600, 120, "copy")
		p := runBurnWith(t, ff, dir, on(960, 400), 0)
		check(t, p, 3*time.Second, 480, 370, true)
		check(t, p, 3*time.Second, 480, 100, false)
		check(t, p, 10*time.Second, 480, 370, false)
	})
	// A disc's 2160p canvas, scaled by the card on VA-API: the box lands
	// where the 1080p canvas puts it.
	t.Run("PGS 2160p canvas on a cropped and smaller film", func(t *testing.T) {
		dir := burnFixture(t, ff, 1920, 800, 3840, 2160, 1320, 1800, 1200, 240, "copy")
		p := runBurnWith(t, ff, dir, on(960, 400), 0)
		check(t, p, 3*time.Second, 480, 370, true)
		check(t, p, 3*time.Second, 480, 100, false)
		check(t, p, 3*time.Second, 300, 370, false)
		check(t, p, 10*time.Second, 480, 370, false)
	})
	t.Run("SD canvas fills the picture", func(t *testing.T) {
		dir := burnFixture(t, ff, 720, 576, 720, 576, 260, 500, 200, 40, "copy")
		p := runBurnWith(t, ff, dir, on(1024, 576), 0)
		check(t, p, 3*time.Second, 512, 520, true)
		check(t, p, 3*time.Second, 200, 520, false)
	})
}
