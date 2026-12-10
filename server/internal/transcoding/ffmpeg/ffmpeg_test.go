package ffmpeg

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

func TestArgsAreBuiltFromTheSpec(t *testing.T) {
	a := Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: 3, AudioChannels: 6})
	s := strings.Join(a, " ")
	for _, want := range []string{"-map 0:0 -c:v copy -tag:v hvc1", "-map 0:3 -c:a aac -ac 6 -b:a 640000", "-hls_segment_type fmp4", "index.m3u8"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
	if s := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "h264", AudioIndex: 1, AudioCopy: true}), " "); !strings.Contains(s, "-c:a copy") || strings.Contains(s, "hvc1") {
		t.Errorf("copy args: %s", s)
	}
	// The sound on one thread only when the picture is converted too.
	if strings.Contains(s, "-threads:a") {
		t.Errorf("picture copied, the sound keeps its threads: %s", s)
	}
	enc := transcoding.VideoEncode{Width: 1920, Height: 800, Bitrate: 8e6}
	if s := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: 1, AudioChannels: 6, Encode: &enc}), " "); !strings.Contains(s, "-c:a aac -ac 6 -b:a 640000 -threads:a 1") {
		t.Errorf("picture converted, the sound on one thread: %s", s)
	}
	if !slices.Contains(prefix(transcoding.Spec{Seek: 90 * time.Second}), "90.000") {
		t.Error("seek missing")
	}
	// Decoded on the processor: its threads bounded, and the filters' to 2.
	if p := strings.Join(prefix(transcoding.Spec{VideoIndex: 0, Encode: &transcoding.VideoEncode{Height: 1080}}), " "); !strings.Contains(p, "-threads "+strconv.Itoa(decodeThreads())+" -filter_threads 2") {
		t.Errorf("software decode: %s", p)
	}
	if p := strings.Join(prefix(transcoding.Spec{VideoIndex: 0}), " "); strings.Contains(p, "-filter_threads") {
		t.Errorf("copy: %s", p)
	}
	// HEVC with WPP: by rows of one picture (from 4 decoder threads); without,
	// whole pictures.
	wpp := strings.Join(prefix(transcoding.Spec{VideoIndex: 0, Encode: &transcoding.VideoEncode{Height: 1080, SliceThreads: true}}), " ")
	if rows := strings.Contains(wpp, "-filter_threads 2 -thread_type slice"); rows != (decodeThreads() >= 4) {
		t.Errorf("WPP with %d decoder threads: %s", decodeThreads(), wpp)
	}
	if p := strings.Join(prefix(transcoding.Spec{VideoIndex: 0, Encode: &transcoding.VideoEncode{Height: 1080}}), " "); strings.Contains(p, "-thread_type") {
		t.Errorf("without WPP: %s", p)
	}
	if p := strings.Join(prefix(transcoding.Spec{VideoIndex: 0, Encode: &transcoding.VideoEncode{Hardware: hardwareNVIDIA, HWDecode: true, Height: 1080, SliceThreads: true}}), " "); strings.Contains(p, "-thread_type") {
		t.Errorf("card decode with WPP: %s", p)
	}
	// Decoded by the card: one decoder thread.
	if p := strings.Join(prefix(transcoding.Spec{VideoIndex: 0, Encode: &transcoding.VideoEncode{Hardware: hardwareNVIDIA, HWDecode: true, Height: 1080}}), " "); !strings.Contains(p, "-threads 1 -hwaccel cuda") {
		t.Errorf("card decode: %s", p)
	}
	// HEVC decoded on the processor skips the loop filter on unreferenced
	// pictures; the card's decoder, H.264 and copied video keep it.
	skip := "-skip_loop_filter noref"
	if p := strings.Join(prefix(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", Encode: &transcoding.VideoEncode{Height: 1080}}), " "); !strings.Contains(p, skip) {
		t.Errorf("software HEVC: %s", p)
	}
	for name, spec := range map[string]transcoding.Spec{
		"card":   {VideoIndex: 0, VideoCodec: "hevc", Encode: &transcoding.VideoEncode{Hardware: hardwareNVIDIA, HWDecode: true, Height: 1080}},
		"gs101":  {VideoIndex: 0, VideoCodec: "hevc", Encode: &transcoding.VideoEncode{Hardware: hardwareGS101, HWDecode: true, Height: 1080}},
		"h264":   {VideoIndex: 0, VideoCodec: "h264", Encode: &transcoding.VideoEncode{Height: 1080}},
		"copied": {VideoIndex: 0, VideoCodec: "hevc"},
	} {
		if p := strings.Join(prefix(spec), " "); strings.Contains(p, skip) {
			t.Errorf("%s: %s", name, p)
		}
	}
}

// The tests below need ffmpeg and ffprobe: test image, check.sh --full.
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

type fixture struct {
	t         *testing.T
	ffprobe   string
	src       string
	mgr       *transcoding.Manager
	workdir   string
	sessionID id.ID
}

// newFixture makes a 60 s MKV: H.264 (keyframe every 2 s) with AC-3 5.1
// and AAC stereo tracks.
func newFixture(t *testing.T, o transcoding.Options) *fixture {
	t.Helper()
	ff, probe := tools(t)
	src := t.TempDir()
	out, err := exec.Command(ff, "-nostdin", "-hide_banner", "-v", "error", "-y",
		"-f", "lavfi", "-t", "60", "-i", "testsrc2=size=320x240:rate=24",
		"-f", "lavfi", "-t", "60", "-i", "sine=frequency=220:sample_rate=48000",
		"-f", "lavfi", "-t", "60", "-i", "sine=frequency=330:sample_rate=48000",
		"-map", "0:v", "-map", "1:a", "-map", "2:a",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "48", "-pix_fmt", "yuv420p",
		"-c:a:0", "ac3", "-ac:a:0", "6", "-c:a:1", "aac", "-ac:a:1", "2",
		filepath.Join(src, "film.mkv")).CombinedOutput()
	if err != nil {
		t.Fatalf("fixture: %v\n%s", err, out)
	}
	o.Dir = filepath.Join(t.TempDir(), "transcode")
	m, err := transcoding.NewManager(Engine{Path: ff}, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	return &fixture{t: t, ffprobe: probe, src: src, mgr: m, workdir: o.Dir, sessionID: id.New()}
}

func (f *fixture) spec() transcoding.Spec {
	return transcoding.Spec{Root: f.src, RelPath: "film.mkv", VideoIndex: 0, VideoCodec: "h264", AudioIndex: 1, AudioChannels: 2}
}

// waitEnd waits for the run to end by itself.
func (f *fixture) waitEnd() {
	f.t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if in, ok := f.mgr.Info(f.sessionID); ok && in.Ended {
			if in.Failed {
				f.t.Fatal("run failed")
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	f.t.Fatal("run did not end")
}

type probeOut struct {
	Streams []struct {
		CodecName string `json:"codec_name"`
		CodecType string `json:"codec_type"`
		Channels  int    `json:"channels"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

func (f *fixture) probe(path string) probeOut {
	f.t.Helper()
	out, err := exec.Command(f.ffprobe, "-v", "error", "-allowed_extensions", "ALL", "-print_format", "json", "-show_format", "-show_streams", path).CombinedOutput()
	if err != nil {
		f.t.Fatalf("ffprobe: %v\n%s", err, out)
	}
	var p probeOut
	if err := json.Unmarshal(out, &p); err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *fixture) playlist() string {
	f.t.Helper()
	p, ok := f.mgr.File(f.sessionID, transcoding.PlaylistName)
	if !ok {
		f.t.Fatal("no playlist")
	}
	return p
}

var extinf = regexp.MustCompile(`#EXTINF:([0-9.]+)`)

func playlistDuration(t *testing.T, path string) (float64, string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := 0.0
	for _, m := range extinf.FindAllStringSubmatch(string(b), -1) {
		v, _ := strconv.ParseFloat(m[1], 64)
		sum += v
	}
	return sum, string(b)
}

func TestRemuxAudioTranscodeSeekAndCleanup(t *testing.T) {
	f := newFixture(t, transcoding.Options{})
	ctx := context.Background()
	if err := f.mgr.Start(ctx, f.sessionID, f.spec()); err != nil {
		t.Fatal(err)
	}
	// Playable at once: the first segment exists when Start returns.
	if _, ok := f.mgr.File(f.sessionID, "init.mp4"); !ok {
		t.Fatal("no init segment")
	}
	f.waitEnd()
	path := f.playlist()
	p := f.probe(path)
	var v, a string
	var ch int
	for _, s := range p.Streams {
		if s.CodecType == "video" {
			v = s.CodecName
		} else if s.CodecType == "audio" {
			a, ch = s.CodecName, s.Channels
		}
	}
	if v != "h264" || a != "aac" || ch != 2 {
		t.Fatalf("output: %+v", p)
	}
	total, text := playlistDuration(t, path)
	if total < 58 || total > 62 || !strings.Contains(text, "#EXT-X-ENDLIST") || !strings.Contains(text, "#EXT-X-MAP:URI=\"init.mp4\"") ||
		!strings.Contains(text, "#EXT-X-PLAYLIST-TYPE:EVENT") {
		t.Fatalf("playlist (%.1f s):\n%s", total, text)
	}
	// Relative names only: the token in the URL covers every segment.
	if strings.Contains(text, "/") || strings.Contains(text, f.src) {
		t.Fatalf("paths in the playlist:\n%s", text)
	}

	// Seek: a new run from there, the old output removed.
	seek := f.spec()
	seek.Seek = 40 * time.Second
	seek.AudioIndex, seek.AudioCopy = 2, true
	if err := f.mgr.Start(ctx, f.sessionID, seek); err != nil {
		t.Fatal(err)
	}
	in, ok := f.mgr.Info(f.sessionID)
	if !ok || in.Offset > 40*time.Second || in.Offset < 36*time.Second { // the keyframe before the target
		t.Fatalf("info: %+v", in)
	}
	f.waitEnd()
	total, _ = playlistDuration(t, f.playlist())
	if total < 18 || total > 22 {
		t.Fatalf("after seek: %.1f s", total)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old run's output kept: %v", err)
	}
	// Names outside the fixed outputs are refused.
	for _, bad := range []string{"../index.m3u8", "film.mkv", "index.m3u8/..", "seg1.m4s/../../x"} {
		if _, ok := f.mgr.File(f.sessionID, bad); ok {
			t.Errorf("%q served", bad)
		}
	}
	f.mgr.Stop(f.sessionID)
	if left, _ := os.ReadDir(f.workdir); len(left) != 0 {
		t.Fatalf("working directory not cleaned: %v", left)
	}
}

func TestStopKillsTheProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no /proc")
	}
	f := newFixture(t, transcoding.Options{})
	ctx := context.Background()
	if err := f.mgr.Start(ctx, f.sessionID, f.spec()); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	f.mgr.Stop(f.sessionID)
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("stop took %s", d)
	}
	if out, _ := exec.Command("pgrep", "-f", "index.m3u8").Output(); len(strings.TrimSpace(string(out))) != 0 {
		t.Fatalf("ffmpeg still running: %s", out)
	}
}

func TestLimitsAndBadFiles(t *testing.T) {
	f := newFixture(t, transcoding.Options{MaxRuns: 1})
	ctx := context.Background()
	if err := f.mgr.Start(ctx, f.sessionID, f.spec()); err != nil {
		t.Fatal(err)
	}
	if err := f.mgr.Start(ctx, id.New(), f.spec()); !errors.Is(err, transcoding.ErrBusy) {
		t.Fatalf("over the limit: %v", err)
	}
	f.mgr.Stop(f.sessionID)

	// A corrupt file fails with a classified error, nothing left behind.
	if err := os.WriteFile(filepath.Join(f.src, "bad.mkv"), []byte(strings.Repeat("junk", 5000)), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := f.spec()
	bad.RelPath = "bad.mkv"
	if err := f.mgr.Start(ctx, f.sessionID, bad); !errors.Is(err, transcoding.ErrUnreadable) {
		t.Fatalf("corrupt file: %v", err)
	}
	if left, _ := os.ReadDir(f.workdir); len(left) != 0 {
		t.Fatalf("leftovers: %v", left)
	}
	// A path outside the source never reaches ffmpeg.
	esc := f.spec()
	esc.RelPath = "../../etc/passwd"
	if err := f.mgr.Start(ctx, id.New(), esc); err == nil {
		t.Fatal("escape accepted")
	}
}

func TestRunStoppedAtItsSizeBudget(t *testing.T) {
	f := newFixture(t, transcoding.Options{MaxRunBytes: 1, WatchEvery: 20 * time.Millisecond})
	if err := f.mgr.Start(context.Background(), f.sessionID, f.spec()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if in, ok := f.mgr.Info(f.sessionID); ok && in.Capped && in.Ended {
			if in.Failed {
				t.Fatal("a capped run is not a failure")
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("run not stopped at its budget")
}

func TestOldEnginesDoNotReadAhead(t *testing.T) {
	got := strings.Join(withoutReadRate(prefix(transcoding.Spec{VideoIndex: -1, Seek: 5 * time.Second})), " ")
	if strings.Contains(got, "readrate") || !strings.Contains(got, "-progress pipe:1 -stats_period 1 -ss 5.000") {
		t.Errorf("%s", got)
	}
}

// Copied MPEG-4 Part 2 (XviD, DivX) gets presentation times rebuilt from the
// stream, which an AVI does not carry, and its packed B-frames unpacked for
// MP4. Neither when it is converted: the decoder orders its pictures itself.
func TestArgsOfCopiedMPEG4(t *testing.T) {
	spec := transcoding.Spec{VideoIndex: 0, VideoCodec: "mpeg4", AudioIndex: 1, AudioCopy: true, Seek: 60 * time.Second}
	p := strings.Join(prefix(spec), " ")
	if !strings.Contains(p, "-fflags +genpts") || strings.Index(p, "-fflags") > strings.Index(p, "-ss") {
		t.Errorf("copied MPEG-4, input options: %s", p)
	}
	if s := strings.Join(Args(spec), " "); !strings.Contains(s, "-map 0:0 -c:v copy -bsf:v mpeg4_unpack_bframes") {
		t.Errorf("copied MPEG-4: %s", s)
	}
	spec.Encode = &transcoding.VideoEncode{Height: 352, Bitrate: 1e6}
	if p, s := strings.Join(prefix(spec), " "), strings.Join(Args(spec), " "); strings.Contains(p, "genpts") || strings.Contains(s, "mpeg4_unpack") {
		t.Errorf("converted MPEG-4: %s / %s", p, s)
	}
	if p, s := strings.Join(prefix(transcoding.Spec{VideoIndex: 0, VideoCodec: "h264"}), " "), strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "h264"}), " "); strings.Contains(p, "genpts") || strings.Contains(s, "-bsf:v") {
		t.Errorf("copied H.264: %s / %s", p, s)
	}
}
