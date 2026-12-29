package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// inspected makes a film of 60 s: a picture, and a sound in two languages, the
// second 300 ms late.
func inspected(t *testing.T, ff, name string, more ...string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	args := []string{"-nostdin", "-v", "error", "-threads", "2", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=25:d=60",
		"-f", "lavfi", "-i", "anoisesrc=d=60:c=pink:a=0.4:r=48000:s=1,tremolo=f=0.3:d=0.8", "-filter_complex", "[1:a]asplit[a][x];[x]adelay=300:all=1,atrim=0:60[b]",
		"-map", "0:v", "-map", "[a]", "-map", "[b]", "-c:v", "mpeg4", "-q:v", "6", "-g", "50", "-c:a", "aac", "-b:a", "96k"}
	args = append(append(args, more...), filepath.Join(dir, name))
	if out, err := exec.CommandContext(t.Context(), ff, args...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return dir
}

// spoil copies a file, changed.
func spoil(t *testing.T, dir, from, to string, change func([]byte) []byte) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, from))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, to), change(b), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A sound file is told from one that is cut, has a hole, or damaged pictures.
func TestInspectDamage(t *testing.T) {
	ff, _ := tools(t)
	e := Engine{Path: ff}
	all := []int{0, 1, 2}
	dir := inspected(t, ff, "sain.mkv")
	spoil(t, dir, "sain.mkv", "coupe.mkv", func(b []byte) []byte { return b[:len(b)*6/10] })
	spoil(t, dir, "sain.mkv", "abime.mkv", func(b []byte) []byte {
		for i := len(b) * 4 / 10; i < len(b)*6/10; i += 997 {
			b[i] ^= 0x55
		}
		return b
	})
	tail := func(name string) time.Duration {
		v, err := e.Tail(t.Context(), dir, name, all, 40*time.Second)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		last := time.Duration(0)
		for _, x := range v.Ends {
			last = max(last, x)
		}
		return last
	}
	if v := tail("sain.mkv"); v < 59*time.Second || v > 61*time.Second {
		t.Errorf("sound file ends at %s", v)
	}
	if v := tail("coupe.mkv"); v > 45*time.Second {
		t.Errorf("file cut at 60 %% ends at %s", v)
	}
	at := time.Duration(0)
	part := func(name string, from, length time.Duration) Decoded {
		d, err := e.DecodePart(t.Context(), dir, name, all, from, length, time.Minute, func(v time.Duration) { at = v })
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return d
	}
	for _, from := range []time.Duration{9 * time.Second, 30 * time.Second, 48 * time.Second} {
		if d := part("sain.mkv", from, 3*time.Second); d.Errors != 0 {
			t.Errorf("sound file at %s: %d errors, %q", from, d.Errors, d.First)
		}
	}
	if d := part("sain.mkv", 0, 0); d.Errors != 0 || d.End < 59*time.Second || at < 30*time.Second {
		t.Errorf("sound file read whole: %+v, progress %s", d, at)
	}
	d := part("abime.mkv", 30*time.Second, 3*time.Second)
	// " @ 0x…" is an address of the engine's; a place in the file, "at 0x5928b8", may stay.
	if d.Errors == 0 || d.First == "" || strings.Contains(d.First, dir) || strings.Contains(d.First, " @ ") {
		t.Errorf("damaged file, excerpt: %+v", d)
	}
	if d := part("abime.mkv", 0, 0); d.Errors == 0 || d.FirstAt > 40*time.Second {
		t.Errorf("damaged file read whole: %+v", d)
	}
	// Nothing is written beside the films.
	l, err := os.ReadDir(dir)
	if err != nil || len(l) != 3 {
		t.Errorf("%v %v", l, err)
	}
}

// The first pictures weigh so much that the engine gives up looking for the time
// the file starts at: its end is found all the same.
func TestInspectTailWithoutStartTime(t *testing.T) {
	ff, _ := tools(t)
	dir := t.TempDir()
	args := []string{"-v", "error", "-threads", "2", "-f", "lavfi", "-i", "color=gray:s=1920x1080:r=1:d=10,noise=alls=100:allf=t",
		"-c:v", "libx264", "-preset", "ultrafast", "-qp", "1", "-g", "1", filepath.Join(dir, "lourd.mkv")}
	if out, err := exec.CommandContext(t.Context(), ff, args...).CombinedOutput(); err != nil {
		t.Skipf("no x264 here: %s", out)
	}
	v, err := Engine{Path: ff}.Tail(t.Context(), dir, "lourd.mkv", []int{0}, 5*time.Second)
	if err != nil || v.Ends[0] != 10*time.Second || v.Errors != 0 {
		t.Errorf("%+v %v", v, err)
	}
}

// The key picture has the size asked and 10 bits; two soundtracks come out
// together, each on its side.
func TestInspectPictureAndSound(t *testing.T) {
	ff, _ := tools(t)
	e := Engine{Path: ff}
	dir := inspected(t, ff, "film.mp4")
	p, err := e.KeyPicture(t.Context(), dir, "film.mp4", 0, 640, 360, 20*time.Second)
	if err != nil || len(p) != 640*360 {
		t.Fatal(len(p), err)
	}
	least, most := p[0], p[0]
	for _, v := range p {
		least, most = min(least, v), max(most, v)
	}
	if most > 1023 || most-least < 400 {
		t.Errorf("values from %d to %d", least, most)
	}
	if _, err := e.KeyPicture(t.Context(), dir, "film.mp4", 0, 1280, 720, 20*time.Second); err == nil {
		t.Error("a picture of another size was taken")
	}
	x, y, err := e.TwoSoundtracks(t.Context(), dir, "film.mp4", 1, 2, 8000, 20*time.Second, 10*time.Second)
	if err != nil || len(x) != len(y) || len(x) < 79000 || len(x) > 81000 {
		t.Fatal(len(x), len(y), err)
	}
	// The second is the first, 300 ms later: 2400 samples.
	match := func(shift int) (d float64) {
		for i := 0; i+shift < len(x); i++ {
			d += (y[i+shift] - x[i]) * (y[i+shift] - x[i])
		}
		return d / float64(len(x)-shift)
	}
	if late, together := match(2400), match(0); late*4 > together {
		t.Errorf("shifted %.0f, together %.0f", late, together)
	}
}

func TestInspectStopsWhenAsked(t *testing.T) {
	ff, _ := tools(t)
	dir := inspected(t, ff, "film.mkv")
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := (Engine{Path: ff}).DecodePart(ctx, dir, "film.mkv", []int{0}, 0, 0, time.Minute, nil); err == nil {
		t.Fatal("it went on")
	}
	if _, err := (Engine{Path: ff}).DecodePart(t.Context(), dir, "nothing.mkv", []int{0}, 0, 0, time.Minute, nil); err == nil {
		t.Fatal("a file that is not there was read")
	}
}

func TestComplaints(t *testing.T) {
	c := &complaints{}
	for _, s := range []string{"[hevc @ 000001f2] Could not find ref with POC 12\n", "[null @ 0x55d0] Application provided invalid, non monotonically ",
		"increasing dts to muxer in stream 0: 4 >= 4\n\n", "[h264 @ 0x55d0a1] error while decoding MB 12 3, bytestream -5\n", "Error reading file:C:\\films\\a.mkv"} {
		if _, err := c.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if h := c.sum(); h.Errors != 2 || h.First != "[h264] error while decoding MB 12 3, bytestream -5" {
		t.Fatalf("%+v", h)
	}
}

func TestPacketEnds(t *testing.T) {
	got := packetEnds("#tb 0: 1/25\n#tb 1: 3/125\n0, 50, NOPTS, 1, 9, 0x0\n1, 100, 100, 1, 9, 0x0\n1, 90, 90, 1, 9, 0x0\n9, 1, 1, 1, 1, 0\n", []int{0, 4})
	if len(got) != 2 || got[0] != 2040*time.Millisecond || got[4] != 2424*time.Millisecond {
		t.Fatal(got)
	}
}
