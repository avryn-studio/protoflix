package ffprobe

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/storage"
)

// The media tests need ffmpeg and ffprobe. They run in the test image
// (deploy/docker/test.Dockerfile, used by scripts/check.sh --full) and are
// skipped where the tools are absent.
func tools(t *testing.T) (ffmpeg, ffprobe string) {
	t.Helper()
	var err1, err2 error
	ffmpeg, err1 = exec.LookPath("ffmpeg")
	ffprobe, err2 = exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		if os.Getenv("PROTOFLIX_REQUIRE_MEDIA_TESTS") != "" {
			t.Fatal("ffmpeg/ffprobe required but not found")
		}
		t.Skip("ffmpeg/ffprobe not installed: media tests run in the test image")
	}
	return ffmpeg, ffprobe
}

func gen(t *testing.T, ffmpeg, dir, name string, args ...string) {
	t.Helper()
	all := append([]string{"-nostdin", "-hide_banner", "-v", "error", "-y"}, args...)
	all = append(all, filepath.Join(dir, name))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, ffmpeg, all...).CombinedOutput(); err != nil {
		t.Fatalf("generate %s: %v\n%s", name, err, out)
	}
}

type corpus struct {
	root   *storage.Root
	prober *Prober
}

func newCorpus(t *testing.T) corpus {
	t.Helper()
	ffmpeg, ffprobe := tools(t)
	dir := t.TempDir()
	// "-t" goes before each "-i": it bounds that input (lavfi sources are endless).
	src := []string{"-f", "lavfi", "-t", "1", "-i", "testsrc2=size=320x240:rate=25"}
	gen(t, ffmpeg, dir, "h264_aac.mp4", append(src, "-f", "lavfi", "-t", "1", "-i", "sine=frequency=440:sample_rate=48000",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac")...)
	// pools=2: WPP, x265's default, needs a thread pool, which x265 does not
	// always make on its own (none in the test image): it then writes no WPP.
	gen(t, ffmpeg, dir, "hevc10_hdr10.mkv", append(src, "-c:v", "libx265", "-pix_fmt", "yuv420p10le",
		"-color_primaries", "bt2020", "-color_trc", "smpte2084", "-colorspace", "bt2020nc", "-x265-params", "log-level=error:pools=2:colorprim=bt2020:colormatrix=bt2020nc:transfer=smpte2084:hdr10=1:max-cll=1200,400")...)
	gen(t, ffmpeg, dir, "hevc_hlg.mkv", append(src, "-c:v", "libx265", "-pix_fmt", "yuv420p10le",
		"-color_primaries", "bt2020", "-color_trc", "arib-std-b67", "-colorspace", "bt2020nc", "-x265-params", "log-level=error:colorprim=bt2020:colormatrix=bt2020nc:transfer=arib-std-b67")...)

	srt := filepath.Join(dir, "subs.srt")
	_ = os.WriteFile(srt, []byte("1\n00:00:00,000 --> 00:00:00,900\nBonjour\n"), 0o644)
	meta := filepath.Join(dir, "chapters.txt")
	_ = os.WriteFile(meta, []byte(";FFMETADATA1\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=0\nEND=500\ntitle=Début\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=500\nEND=1000\ntitle=Fin\n"), 0o644)
	gen(t, ffmpeg, dir, "multi.mkv",
		"-f", "lavfi", "-t", "1", "-i", "testsrc2=size=640x360:rate=24000/1001",
		"-f", "lavfi", "-t", "1", "-i", "sine=frequency=220:sample_rate=48000",
		"-f", "lavfi", "-t", "1", "-i", "sine=frequency=330:sample_rate=48000",
		"-i", srt, "-i", meta,
		"-map", "0:v", "-map", "1:a", "-map", "2:a", "-map", "3:s", "-map_metadata", "4", "-map_chapters", "4",
		"-c:v", "libx264", "-c:a:0", "ac3", "-ac:a:0", "6", "-c:a:1", "aac", "-ac:a:1", "2", "-c:s", "srt",
		"-metadata:s:a:0", "language=fre", "-metadata:s:a:0", "title=Français 5.1",
		"-metadata:s:a:1", "language=eng", "-metadata:s:s:0", "language=fre",
		"-disposition:a:0", "0", "-disposition:a:1", "default", "-disposition:s:0", "forced")

	_ = os.WriteFile(filepath.Join(dir, "garbage.mkv"), []byte(strings.Repeat("not a video ", 4000)), 0o644)
	whole, _ := os.ReadFile(filepath.Join(dir, "h264_aac.mp4"))
	_ = os.WriteFile(filepath.Join(dir, "truncated.mp4"), whole[:len(whole)/3], 0o644)

	root, err := storage.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	p := New(context.Background(), ffprobe)
	if !strings.HasPrefix(p.Engine(), "ffprobe ") {
		t.Fatalf("engine version not detected: %q", p.Engine())
	}
	return corpus{root: root, prober: p}
}

func streams(a ma.Analysis, k ma.Kind) []ma.Stream {
	var out []ma.Stream
	for _, s := range a.Streams {
		if s.Kind == k {
			out = append(out, s)
		}
	}
	return out
}

func TestProbeCorpus(t *testing.T) {
	c := newCorpus(t)
	ctx := context.Background()

	a, err := c.prober.Probe(ctx, c.root, "h264_aac.mp4")
	if err != nil {
		t.Fatal(err)
	}
	v, au := streams(a, ma.Video), streams(a, ma.Audio)
	if a.Container != "mp4" || a.Duration < 900*time.Millisecond || a.Duration > 1100*time.Millisecond ||
		len(v) != 1 || v[0].Codec != "h264" || v[0].Width != 320 || v[0].BitDepth != 8 || v[0].HDR != ma.SDR || v[0].FrameRate != "25/1" ||
		len(au) != 1 || au[0].Codec != "aac" || au[0].SampleRate != 48000 || a.ParserVersion != ma.ParserVersion {
		t.Fatalf("h264_aac.mp4: %+v", a)
	}

	a, err = c.prober.Probe(ctx, c.root, "hevc10_hdr10.mkv")
	if err != nil {
		t.Fatal(err)
	}
	v = streams(a, ma.Video)
	if a.Container != "matroska" || v[0].Codec != "hevc" || v[0].Profile != "Main 10" || v[0].BitDepth != 10 ||
		v[0].HDR != ma.HDR10 || v[0].ColorPrimaries != "bt2020" {
		t.Fatalf("hevc10_hdr10.mkv: %+v", v)
	}
	// Its first frame and its codec data come from one run (readDetails):
	// the frame's light level, and x265's rows in parallel (WPP, its default).
	if v[0].HDRPeakNits != 1200 || !v[0].WPP {
		t.Fatalf("hevc10_hdr10.mkv peak %v, WPP %v", v[0].HDRPeakNits, v[0].WPP)
	}
	a, _ = c.prober.Probe(ctx, c.root, "hevc_hlg.mkv")
	if v = streams(a, ma.Video); v[0].HDR != ma.HLG {
		t.Fatalf("hevc_hlg.mkv: %+v", v)
	}

	a, err = c.prober.Probe(ctx, c.root, "multi.mkv")
	if err != nil {
		t.Fatal(err)
	}
	au, subs := streams(a, ma.Audio), streams(a, ma.Subtitle)
	if len(au) != 2 || au[0].Codec != "ac3" || au[0].Channels != 6 || au[0].Language != "fre" || au[0].Title != "Français 5.1" ||
		au[0].Default || !au[1].Default || au[1].Language != "eng" {
		t.Fatalf("multi.mkv audio: %+v", au)
	}
	if len(subs) != 1 || subs[0].Codec != "subrip" || !subs[0].Forced || subs[0].SubtitleFormat != "text" || subs[0].Language != "fre" {
		t.Fatalf("multi.mkv subtitles: %+v", subs)
	}
	if v = streams(a, ma.Video); v[0].FrameRate != "24000/1001" {
		t.Fatalf("multi.mkv frame rate: %+v", v[0])
	}
	if len(a.Chapters) != 2 || a.Chapters[0].Title != "Début" || a.Chapters[1].Start != 500*time.Millisecond {
		t.Fatalf("multi.mkv chapters: %+v", a.Chapters)
	}
}

func TestProbeRejectsBadFiles(t *testing.T) {
	c := newCorpus(t)
	ctx := context.Background()
	for _, name := range []string{"garbage.mkv", "truncated.mp4"} {
		if _, err := c.prober.Probe(ctx, c.root, name); !errors.Is(err, ma.ErrUnreadable) {
			t.Errorf("%s: err = %v, want ErrUnreadable", name, err)
		}
	}
	if _, err := c.prober.Probe(ctx, c.root, "../etc/passwd"); err == nil {
		t.Error("path outside the source accepted")
	}
	if _, err := New(ctx, "").Probe(ctx, c.root, "h264_aac.mp4"); !errors.Is(err, ma.ErrEngineMissing) {
		t.Errorf("no engine: %v", err)
	}
}

func TestProbeRefusesLinkOutsideSource(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	c := newCorpus(t)
	outside := filepath.Join(t.TempDir(), "secret.mkv")
	data, _ := os.ReadFile(filepath.Join(c.root.Path(), "multi.mkv"))
	_ = os.WriteFile(outside, data, 0o644)
	if err := os.Symlink(outside, filepath.Join(c.root.Path(), "link.mkv")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.prober.Probe(context.Background(), c.root, "link.mkv"); err == nil {
		t.Fatal("ffprobe analysed a file outside the source through a link")
	}
}
