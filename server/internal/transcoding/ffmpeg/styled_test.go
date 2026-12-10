package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

func TestStyledArgs(t *testing.T) {
	st := transcoding.StyledSubtitle{Script: "x/styled.ass"}
	sub := 2
	enc := transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4e6, BurnSubtitle: &sub, BurnStyled: &st}
	args := func(seek time.Duration, e transcoding.VideoEncode) string {
		return strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "h264", AudioIndex: -1, Seek: seek, Encode: &e}), " ")
	}
	a := args(0, enc)
	if !strings.Contains(a, "ass=f=styled.ass:fontsdir=fonts") || strings.Contains(a, "setpts") || strings.Contains(a, "overlay") || strings.Contains(a, "[0:2]") {
		t.Errorf("styled: %s", a)
	}
	// After a jump the run's times start at zero, the script's at the film's start.
	if a := args(754500*time.Millisecond, enc); !strings.Contains(a, "setpts=PTS+754.500/TB,ass=f=styled.ass:fontsdir=fonts,setpts=PTS-754.500/TB") {
		t.Errorf("styled after a jump: %s", a)
	}
	// Never on the card: libass draws in memory.
	nv := enc
	nv.Hardware, nv.HWDecode, nv.CardOverlay = hardwareNVIDIA, true, true
	if cardBurn(nv) || nvidiaGPUFrames(nv) {
		t.Error("styled subtitle sent to the card")
	}
	if a := args(0, nv); strings.Contains(a, "overlay_cuda") || !strings.Contains(a, "ass=f=styled.ass") {
		t.Errorf("styled on Nvidia: %s", a)
	}
}

// styledFixture: 30 s of black with an ASS track that draws a red box from
// 2 to 4 s and from 20 to 22 s, and one font attachment, stream 2. The box is
// a drawing, but libass draws nothing without some font: its style names
// "Sans", which the file does not attach, so the box shows only if the
// fallback finds one. Without system fonts (the N100 of 2026-12-10), that is
// the attached one, through the run's fonts.conf.
func styledFixture(t *testing.T, ff string) string {
	t.Helper()
	real := testFont()
	if real == "" {
		t.Skip("no font to attach: set PROTOFLIX_TEST_FONT to a .ttf")
	}
	dir, work := t.TempDir(), t.TempDir()
	box := `{\an7\pos(220,300)\bord0\shad0\1c&H0000FF&\p1}m 0 0 l 200 0 200 40 0 40{\p0}`
	script := "[Script Info]\nScriptType: v4.00+\nPlayResX: 640\nPlayResY: 360\n\n" +
		"[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, OutlineColour, BorderStyle, Outline, Alignment\n" +
		"Style: Default,Sans,24,&H00FFFFFF,&H00000000,1,0,7\n\n" +
		"[Events]\nFormat: Layer, Start, End, Style, Text\n" +
		"Dialogue: 0,0:00:02.00,0:00:04.00,Default," + box + "\n" +
		"Dialogue: 0,0:00:20.00,0:00:22.00,Default," + box + "\n"
	ass, font := filepath.Join(work, "subs.ass"), filepath.Join(work, "font.ttf")
	if err := os.WriteFile(ass, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(real); err != nil || os.WriteFile(font, b, 0o600) != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(ff, "-nostdin", "-hide_banner", "-v", "error", "-y",
		"-f", "lavfi", "-t", "30", "-i", "color=black:size=640x360:rate=10", "-i", ass,
		"-map", "0:v", "-map", "1:s", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:s", "copy",
		"-attach", font, "-metadata:s:t", "mimetype=application/x-truetype-font", "-metadata:s:t", "filename=../../evil.ttf",
		filepath.Join(dir, "film.mkv")).CombinedOutput()
	if err != nil {
		t.Fatalf("fixture: %v\n%s", err, out)
	}
	return dir
}

func TestBurnInStyled(t *testing.T) {
	ff, _ := tools(t)
	e := Engine{Path: ff}
	if !e.styledWorks(context.Background()) {
		t.Skip("this FFmpeg has no libass")
	}
	dir := styledFixture(t, ff)
	cache, err := transcoding.NewSubtitleCache(e, transcoding.SubtitleOptions{Dir: filepath.Join(t.TempDir(), "subs")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cache.Shutdown)
	src := transcoding.SubtitleSource{FileID: id.New(), Size: 1, MTime: 1, Root: dir, RelPath: "film.mkv", Stream: 1}
	st, err := cache.Styled(context.Background(), src, []int{2})
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(st.Script); err != nil || !strings.Contains(string(b), `\p1`) {
		t.Fatalf("script: %v\n%s", err, b)
	}
	// The attachment under the cache's own name, not the one in the file.
	if len(st.Fonts) != 1 || filepath.Base(st.Fonts[0]) != transcoding.StyledFont(2) || filepath.Dir(st.Fonts[0]) != filepath.Dir(st.Script) {
		t.Fatalf("fonts: %v", st.Fonts)
	}
	if _, err := os.Stat(filepath.Join(dir, "..", "..", "evil.ttf")); err == nil {
		t.Fatal("an attachment was written where the file named it")
	}
	// Kept: the second time comes from the cache.
	if again, err := cache.Styled(context.Background(), src, []int{2}); err != nil || again.Script != st.Script {
		t.Fatalf("again: %+v, %v", again, err)
	}
	check := func(t *testing.T, playlist string, at time.Duration, want bool) {
		t.Helper()
		if r, g, b := pixel(t, ff, playlist, at, 320, 320); isRed(r, g, b) != want {
			t.Errorf("at %v: %d,%d,%d, box shown should be %v", at, r, g, b, want)
		}
	}
	t.Run("from the start", func(t *testing.T) {
		p := runBurnWith(t, ff, dir, transcoding.VideoEncode{Width: 640, Height: 360, BurnStyled: &st}, 0)
		check(t, p, 1*time.Second, false)
		check(t, p, 3*time.Second, true)
		check(t, p, 10*time.Second, false)
		check(t, p, 21*time.Second, true)
		check(t, p, 25*time.Second, false)
	})
	t.Run("after a jump keeps its time", func(t *testing.T) {
		p := runBurnWith(t, ff, dir, transcoding.VideoEncode{Width: 640, Height: 360, BurnStyled: &st}, 18*time.Second)
		check(t, p, 0, false)
		check(t, p, 3*time.Second, true)
		check(t, p, 6*time.Second, false)
	})
}

// testFont: PROTOFLIX_TEST_FONT, or a font of the system, or none.
func testFont() string {
	for _, f := range []string{os.Getenv("PROTOFLIX_TEST_FONT"), "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
		filepath.Join(os.Getenv("SystemRoot"), "Fonts", "arial.ttf"), "/System/Library/Fonts/Supplemental/Arial.ttf"} {
		if f == "" {
			continue
		}
		if _, err := os.Stat(f); err == nil {
			return f
		}
	}
	return ""
}
