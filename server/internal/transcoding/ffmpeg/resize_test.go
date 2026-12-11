package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/transcoding"
)

// "Never pause" lowered within the run (patches 0090 and 0091): the file
// FFmpeg reads, Lanczos for its added scaling, and the fMP4 times kept
// continuous from the start. Only for an encode on the processor that the
// Manager marked, and never for a part of the restart.
func TestArgsOfARunResizedInPlace(t *testing.T) {
	enc := transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4e6}
	ladder := &transcoding.KeepUp{Rungs: []transcoding.Rung{{Width: 1280, Height: 720, Bitrate: 4e6}, {Width: 960, Height: 540, Bitrate: 2e6}}, InRun: true}
	s := strings.Join(Args(transcoding.Spec{VideoIndex: 0, AudioIndex: 1, Encode: &enc, KeepUp: ladder}), " ")
	for _, want := range []string{"-protoflix_reinit_file reinit.txt -sws_flags lanczos -f hls",
		"-hls_segment_options use_editlist=0:movflags=+frag_discont+negative_cts_offsets", "-hls_fmp4_init_filename init.mp4"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
	if strings.Contains(s, "-start_number") || strings.Contains(s, "-output_ts_offset") || !strings.HasSuffix(s, " index.m3u8") {
		t.Errorf("one playlist from the start: %s", s)
	}

	notInRun := map[string]transcoding.Spec{
		"setting off":   {VideoIndex: 0, AudioIndex: 1, Encode: &enc},
		"not marked":    {VideoIndex: 0, AudioIndex: 1, Encode: &enc, KeepUp: &transcoding.KeepUp{Rungs: ladder.Rungs}},
		"a card":        {VideoIndex: 0, AudioIndex: 1, Encode: &transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4e6, Hardware: hardwareNVIDIA}, KeepUp: ladder},
		"hybrid":        {VideoIndex: 0, AudioIndex: 1, Encode: &transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4e6, Hybrid: true}, KeepUp: ladder},
		"card decoding": {VideoIndex: 0, AudioIndex: 1, Encode: &transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4e6, HWDecode: true}, KeepUp: ladder},
		"tones":         {VideoIndex: 0, AudioIndex: 1, Encode: &transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4e6, ToneMap: true, SoftToneMap: true, ToneFilter: true}, KeepUp: ladder},
		"a part":        {VideoIndex: 0, AudioIndex: 1, Encode: &enc, KeepUp: ladder, Part: &transcoding.Part{N: 1, FirstSegment: 7, TimeOffset: 14 * time.Second}},
	}
	for name, spec := range notInRun {
		s := strings.Join(Args(spec), " ")
		if strings.Contains(s, "protoflix_reinit_file") || strings.Contains(s, "sws_flags") {
			t.Errorf("%s: %s", name, s)
		}
	}
	// Without it, the times are those of any first part (startsAtZero).
	if s := strings.Join(Args(notInRun["setting off"]), " "); !strings.Contains(s, "-avoid_negative_ts disabled") {
		t.Errorf("setting off: %s", s)
	}
}

// The change waits for a segment boundary: 0, 1, then every 2 s, as
// keyFrames places the keyframes.
func TestSegmentBoundary(t *testing.T) {
	for _, c := range []struct{ t, want time.Duration }{
		{0, 0}, {-time.Second, 0}, {time.Millisecond, time.Second}, {time.Second, time.Second},
		{1001 * time.Millisecond, 2 * time.Second}, {2 * time.Second, 2 * time.Second}, {2*time.Second + 1, 4 * time.Second},
		{13500 * time.Millisecond, 14 * time.Second}, {14 * time.Second, 14 * time.Second},
	} {
		if got := segmentBoundary(c.t); got != c.want {
			t.Errorf("segmentBoundary(%v) = %v, want %v", c.t, got, c.want)
		}
	}
	// The durations follow the strings FFmpeg is given.
	if segmentLength.Seconds() != 2 || segmentSeconds != "2" || firstSegment.Seconds() != 1 || firstSegmentSeconds != "1" {
		t.Fatal("segment lengths out of step")
	}
}

// The line FFmpeg reads: the time in microseconds, the size, and the cap as
// codecArgs gives it (maxrate, bufsize twice), ended by its newline.
func TestReinitLine(t *testing.T) {
	got := reinitLine(14*time.Second, 960, 400, 2e6)
	want := "pts=14000000|video_size=960x400:b=2000000:maxrate=2000000:bufsize=4000000:force_reinit=1\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// The same cap as a run started at that size.
	s := strings.Join(codecArgs(transcoding.VideoEncode{Width: 960, Height: 400, Bitrate: 2e6}), " ")
	if !strings.Contains(s, "-maxrate 2000000 -bufsize 4000000") {
		t.Fatalf("codecArgs changed: %s", s)
	}
}

// Resize asks for the boundary past what is written and its margin, in the
// run's own time (pts), and returns the media time; a second change comes a
// segment after the first at least.
func TestRunResize(t *testing.T) {
	dir := t.TempDir()
	r := &run{start: time.Minute, reinit: filepath.Join(dir, reinitFile)}
	r.pos.Store(int64(10500 * time.Millisecond))
	at, err := r.Resize(1280, 534, 4e6)
	if err != nil || at != time.Minute+12*time.Second {
		t.Fatalf("at %v, %v", at, err)
	}
	at, err = r.Resize(960, 400, 2e6)
	if err != nil || at != time.Minute+14*time.Second {
		t.Fatalf("second at %v, %v", at, err)
	}
	b, _ := os.ReadFile(r.reinit)
	want := "pts=12000000|video_size=1280x534:b=4000000:maxrate=4000000:bufsize=8000000:force_reinit=1\n" +
		"pts=14000000|video_size=960x400:b=2000000:maxrate=2000000:bufsize=4000000:force_reinit=1\n"
	if string(b) != want {
		t.Fatalf("file:\n%s", b)
	}
	if _, err := (&run{}).Resize(960, 400, 2e6); err == nil {
		t.Fatal("a run not started for it was resized")
	}
	if _, err := r.Resize(0, 400, 2e6); err == nil {
		t.Fatal("no width accepted")
	}
}

// With KeepUp.Graph, each change gives FFmpeg the whole chain again at its
// size, first: the tones run at the new size (patch 0103).
func TestRunResizeGivesTheGraph(t *testing.T) {
	enc := transcoding.VideoEncode{Width: 1920, Height: 800, Bitrate: 6e6, SoftToneMap: true, ToneMap: true, ToneFilter: true, TonePeakNits: 1000, ToneDynamic: true}
	r := &run{reinit: filepath.Join(t.TempDir(), reinitFile), encode: &enc}
	if _, err := r.Resize(960, 400, 2e6); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(r.reinit)
	want := "@graph zscale=w=960:h=400:f=bicubic,tonemap_protoflix=peak=1000:dynamic=1,format=yuv420p\n" +
		"pts=2000000|video_size=960x400:b=2000000:maxrate=2000000:bufsize=4000000:force_reinit=1\n"
	if string(b) != want {
		t.Fatalf("file:\n%s", b)
	}
	if enc.Width != 1920 {
		t.Fatal("the run's own encode changed")
	}
}

// What the startup check reads: the second init segment, after a
// discontinuity, and its file.
func TestResizedPlaylist(t *testing.T) {
	dir := t.TempDir()
	write := func(pl string) {
		_ = os.WriteFile(filepath.Join(dir, transcoding.PlaylistName), []byte(pl), 0o600)
	}
	joined := "#EXTM3U\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:1,\nseg00000.m4s\n#EXT-X-DISCONTINUITY\n#EXT-X-MAP:URI=\"init1.mp4\"\n#EXTINF:1,\nseg00001.m4s\n"
	write(joined)
	if resizedPlaylist(dir) {
		t.Fatal("init1.mp4 missing, yet accepted")
	}
	_ = os.WriteFile(filepath.Join(dir, "init1.mp4"), []byte("x"), 0o600)
	if !resizedPlaylist(dir) {
		t.Fatal("not accepted")
	}
	write("#EXTM3U\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:1,\nseg00000.m4s\n#EXTINF:1,\nseg00001.m4s\n")
	if resizedPlaylist(dir) {
		t.Fatal("one init segment accepted (an FFmpeg without 0091)")
	}
}

// With a real FFmpeg: the startup check says whether it can, and an FFmpeg
// without the patches (any but ProtoFlix's, 1.0.0's included) cannot, so the
// restart stays. With one that can, a run started for it changes its size
// at the boundary asked, under one playlist, and the Manager serves init1.mp4.
func TestResizeWithARealFFmpeg(t *testing.T) {
	ff, probe := tools(t)
	ctx := context.Background()
	e := Engine{Path: ff}
	help, _ := exec.Command(ff, "-hide_banner", "-h", "full").CombinedOutput()
	has := strings.Contains(string(help), "protoflix_reinit_file")
	if got := e.resizeWorks(ctx); got != has {
		t.Fatalf("resizeWorks %v, the option listed %v", got, has)
	}
	if hw := e.Processor(ctx); hw.ResizeInRun != has {
		t.Fatalf("Processor: ResizeInRun %v", hw.ResizeInRun)
	}
	if !has {
		t.Skip("this FFmpeg cannot change a run's size: the restart stays (checked)")
	}
	src := gen(t, ff, "film.mkv", "-f", "lavfi", "-t", "12", "-i", "testsrc2=size=1280x720:rate=24", "-f", "lavfi", "-t", "12", "-i", "sine",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac")
	ku := &transcoding.KeepUp{Rungs: []transcoding.Rung{{Width: 1280, Height: 720, Bitrate: 4e6}, {Width: 640, Height: 360, Bitrate: 1e6}}, InRun: true}
	spec := transcoding.Spec{Root: src, RelPath: "film.mkv", VideoIndex: 0, VideoCodec: "h264", AudioIndex: 1, AudioChannels: 2,
		Encode: &transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4e6}, KeepUp: ku}
	dir := t.TempDir()
	r, err := e.Start(ctx, spec, dir)
	if err != nil {
		t.Fatal(err)
	}
	at, err := r.(transcoding.Resizer).Resize(640, 360, 1e6)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.Done():
	case <-time.After(time.Minute):
		r.Stop()
		t.Fatal("run did not end")
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	if !resizedPlaylist(dir) {
		b, _ := os.ReadFile(filepath.Join(dir, transcoding.PlaylistName))
		t.Fatalf("asked at %v, playlist:\n%s", at, b)
	}
	// The last segment, with the second init segment, is at the new size.
	pl, _ := os.ReadFile(filepath.Join(dir, transcoding.PlaylistName))
	var last string
	for _, l := range strings.Split(string(pl), "\n") {
		if strings.HasPrefix(l, "seg") {
			last = l
		}
	}
	init1, _ := os.ReadFile(filepath.Join(dir, "init1.mp4"))
	seg, _ := os.ReadFile(filepath.Join(dir, last))
	if err := os.WriteFile(filepath.Join(dir, "joined.mp4"), append(init1, seg...), 0o600); err != nil {
		t.Fatal(err)
	}
	v := probeVideo(t, probe, filepath.Join(dir, "joined.mp4")).Streams[0]
	if v.Width != 640 || v.Height != 360 {
		t.Fatalf("after the change: %dx%d", v.Width, v.Height)
	}
}

// HDR mapped to SDR lowered within the run (patch 0103): FFmpeg takes the
// whole chain with the change, and the segments after it are at the new size.
func TestResizeTheTonesWithARealFFmpeg(t *testing.T) {
	ff, probe := tools(t)
	ctx := context.Background()
	e := Engine{Path: ff}
	hw := e.Processor(ctx)
	if !hw.ResizeGraph || !hw.ToneFilter {
		t.Skip("this FFmpeg keeps tones at the planned size: they keep the restart")
	}
	src := gen(t, ff, "hdr.mkv", "-f", "lavfi", "-t", "10", "-i", "testsrc2=size=1920x800:rate=24",
		"-vf", "format=yuv420p10le,setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc", "-c:v", "ffv1")
	ku := &transcoding.KeepUp{Rungs: []transcoding.Rung{{Width: 1280, Height: 534, Bitrate: 4e6}, {Width: 640, Height: 266, Bitrate: 1e6}}, InRun: true, Graph: true}
	spec := transcoding.Spec{Root: src, RelPath: "hdr.mkv", VideoIndex: 0, VideoCodec: "ffv1", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 1280, Height: 534, Bitrate: 4e6, ToneMap: true, SoftToneMap: true, ToneFilter: true, TonePeakNits: 1000}, KeepUp: ku}
	dir := t.TempDir()
	r, err := e.Start(ctx, spec, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.(transcoding.Resizer).Resize(640, 266, 1e6); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.Done():
	case <-time.After(time.Minute):
		r.Stop()
		t.Fatal("run did not end")
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	if !resizedPlaylist(dir) {
		b, _ := os.ReadFile(filepath.Join(dir, transcoding.PlaylistName))
		t.Fatalf("playlist:\n%s", b)
	}
	b, _ := os.ReadFile(filepath.Join(dir, reinitFile))
	if !strings.HasPrefix(string(b), "@graph zscale=w=640:h=266:") {
		t.Fatalf("asked:\n%s", b)
	}
	pl, _ := os.ReadFile(filepath.Join(dir, transcoding.PlaylistName))
	var last string
	for _, l := range strings.Split(string(pl), "\n") {
		if strings.HasPrefix(l, "seg") {
			last = l
		}
	}
	init1, _ := os.ReadFile(filepath.Join(dir, "init1.mp4"))
	seg, _ := os.ReadFile(filepath.Join(dir, last))
	if err := os.WriteFile(filepath.Join(dir, "joined.mp4"), append(init1, seg...), 0o600); err != nil {
		t.Fatal(err)
	}
	if v := probeVideo(t, probe, filepath.Join(dir, "joined.mp4")).Streams[0]; v.Width != 640 || v.Height != 266 {
		t.Fatalf("after the change: %dx%d", v.Width, v.Height)
	}
}
