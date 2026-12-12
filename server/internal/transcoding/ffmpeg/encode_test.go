package ffmpeg

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

func TestEncodeArgs(t *testing.T) {
	s := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4000000, Deinterlace: true}}), " ")
	for _, want := range []string{"bwdif=mode=send_frame:deint=interlaced,scale=1280:720:flags=bicubic,format=yuv420p",
		"-c:v libx264", "-level:v 4.1", "-crf 15 -maxrate 4000000 -bufsize 8000000", "subme=4:trellis=1:me=dia", keyFrames} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
	if strings.Contains(s, "hvc1") || strings.Contains(s, "-c:v copy") {
		t.Errorf("copy options on an encode: %s", s)
	}
}

func TestBurnArgs(t *testing.T) {
	sub := 4
	s := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "h264", AudioIndex: 1, AudioCopy: true,
		Encode: &transcoding.VideoEncode{Width: 1280, Height: 536, Bitrate: 4000000, Deinterlace: true, BurnSubtitle: &sub}}), " ")
	for _, want := range []string{"-filter_complex [0:0]bwdif=mode=send_frame:deint=interlaced,scale=1280:536:flags=bicubic[base];[0:4]scale=w=1280:",
		"overlay=x=(W-w)/2:y=(H-h)*3/4:eof_action=pass,format=yuv420p[v] -map [v]", "-c:v libx264", "-map 0:1 -c:a copy", "-sn"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
	if strings.Contains(s, "-vf") || strings.Contains(s, "-map 0:0") {
		t.Errorf("simple filter options with a graph: %s", s)
	}
}

func TestRunStopsWhenTheDiskFillsUp(t *testing.T) {
	var free atomic.Int64
	free.Store(1 << 40)
	f := newFixture(t, transcoding.Options{MinFree: 1 << 30, WatchEvery: 20 * time.Millisecond,
		Free: func(string) (int64, bool) { return free.Load(), true }})
	if err := f.mgr.Start(context.Background(), f.sessionID, f.spec()); err != nil {
		t.Fatal(err)
	}
	free.Store(1 << 20) // something else filled the disk
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if in, ok := f.mgr.Info(f.sessionID); ok && in.Ended {
			if !in.Capped || in.Failed {
				t.Fatalf("info: %+v", in)
			}
			// What was produced stays playable; nothing new starts.
			if _, ok := f.mgr.File(f.sessionID, transcoding.PlaylistName); !ok {
				t.Fatal("no playlist")
			}
			if err := f.mgr.Start(context.Background(), id.New(), f.spec()); !errors.Is(err, transcoding.ErrDiskFull) {
				t.Fatalf("new run: %v", err)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("still running")
}

func TestHardwareArgs(t *testing.T) {
	sub := 6
	spec := transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: 1, AudioChannels: 2,
		Encode: &transcoding.VideoEncode{Width: 1920, Height: 802, Bitrate: 8000000, ToneMap: true, HWDecode: true, Hardware: hardwareGS101}}
	s := strings.Join(Args(spec), " ")
	for _, want := range []string{"-vf scale_g2d=w=1920:h=802:format=nv12:tonemap=bt2390,format=nv12", "-c:v h264_v4l2m2m -num_capture_buffers 16 -b:v 8000000"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
	if strings.Contains(s, "libx264") || strings.Contains(s, "yuv420p") {
		t.Errorf("software options: %s", s)
	}
	if p := strings.Join(prefix(spec), " "); !strings.Contains(p, "-c:v hevc_v4l2m2m") {
		t.Errorf("decoder: %s", p)
	}
	// Not decodable: software decoding, same scaling and encoder.
	spec.Encode.HWDecode, spec.Encode.ToneMap = false, false
	if p := strings.Join(prefix(spec), " "); strings.Contains(p, "-c:v") {
		t.Errorf("decoder: %s", p)
	}
	if s := strings.Join(Args(spec), " "); !strings.Contains(s, "scale_g2d=w=1920:h=802:format=nv12,format=nv12") {
		t.Errorf("no tone mapping asked: %s", s)
	}
	// Burned in: the same chain, drawn after the scaling.
	spec.Encode.BurnSubtitle, spec.Encode.ToneMap = &sub, true
	s = strings.Join(Args(spec), " ")
	for _, want := range []string{"[0:0]scale_g2d=w=1920:h=802:format=nv12:tonemap=bt2390[base];[0:6]scale=w=1920:", "eof_action=pass,format=nv12[v] -map [v]"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
}

// AV1 on the BigOcean block: its decoder, and its pictures given to the G2D
// as they are, unless the processor reads them first.
func TestGS101AV1Args(t *testing.T) {
	spec := transcoding.Spec{VideoIndex: 0, VideoCodec: "av1", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 1920, Height: 802, Bitrate: 5000000, ToneMap: true, HWDecode: true, Hardware: hardwareGS101}}
	if p := strings.Join(prefix(spec), " "); !strings.Contains(p, "-c:v av1_bigocean -bigocean_cpu 0") {
		t.Errorf("decoder: %s", p)
	}
	if s := strings.Join(Args(spec), " "); !strings.Contains(s, "-vf scale_g2d=w=1920:h=802:format=nv12:tonemap=bt2390,format=nv12") {
		t.Errorf("filters: %s", s)
	}
	spec.Encode.Deinterlace = true
	if p := strings.Join(prefix(spec), " "); !strings.Contains(p, "-c:v av1_bigocean") || strings.Contains(p, "bigocean_cpu") {
		t.Errorf("decoder, pictures read by bwdif: %s", p)
	}
	spec.Encode.Deinterlace, spec.Encode.HWDecode = false, false
	if p := strings.Join(prefix(spec), " "); strings.Contains(p, "bigocean") {
		t.Errorf("decoded by the processor: %s", p)
	}
}

func TestGS101MFCDeviceOnlyArgs(t *testing.T) {
	spec := transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 1920, Height: 802, Bitrate: 5000000, ToneMap: true, HWDecode: true, Hardware: hardwareGS101,
			SourceWidth: 3840, SourceHeight: 1600}}
	if p := strings.Join(prefix(spec), " "); strings.Contains(p, "capture_cpu") {
		t.Errorf("FFmpeg without the option: %s", p)
	}
	spec.Encode.MFCDeviceOnly = true
	if p := strings.Join(prefix(spec), " "); !strings.Contains(p, "-c:v hevc_v4l2m2m -num_capture_buffers 10 -capture_cpu 0") {
		t.Errorf("decoder: %s", p)
	}
	spec.VideoCodec = "h264"
	if p := strings.Join(prefix(spec), " "); !strings.Contains(p, "-c:v h264_v4l2m2m -capture_cpu 0") {
		t.Errorf("H.264 decoder: %s", p)
	}
	spec.Encode.Deinterlace = true
	if p := strings.Join(prefix(spec), " "); !strings.Contains(p, "-c:v h264_v4l2m2m") || strings.Contains(p, "capture_cpu") {
		t.Errorf("pictures read by bwdif: %s", p)
	}
	spec.Encode.Deinterlace, spec.Encode.SoftToneMap = false, true
	if p := strings.Join(prefix(spec), " "); strings.Contains(p, "capture_cpu") {
		t.Errorf("tones on the processor: %s", p)
	}
}

func TestGS101G2DDeviceOnlyArgs(t *testing.T) {
	spec := transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 1920, Height: 802, Bitrate: 5000000, ToneMap: true, HWDecode: true, Hardware: hardwareGS101}}
	if a := strings.Join(Args(spec), " "); strings.Contains(a, "output_cpu") {
		t.Errorf("FFmpeg without the option: %s", a)
	}
	spec.Encode.G2DDeviceOnly = true
	if a := strings.Join(Args(spec), " "); !strings.Contains(a, "scale_g2d=w=1920:h=802:format=nv12:tonemap=bt2390:output_cpu=0,format=nv12") {
		t.Errorf("read by the encoder alone: %s", a)
	}
	sub := 2
	spec.Encode.BurnSubtitle = &sub
	if a := strings.Join(Args(spec), " "); !strings.Contains(a, "scale_g2d=") || strings.Contains(a, "output_cpu") {
		t.Errorf("subtitles drawn on it: %s", a)
	}
}

func TestGS101HEVCArgs(t *testing.T) {
	s := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 1920, Height: 1080, Bitrate: 5000000, HEVC: true, Hardware: hardwareGS101}}), " ")
	for _, want := range []string{"-c:v hevc_v4l2m2m -tag:v hvc1 -num_capture_buffers 16 -b:v 5000000 -maxrate 5000000 -bufsize 10000000", "scale_g2d=w=1920:h=1080"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
}

func TestGS101Decodes(t *testing.T) {
	for _, c := range []struct {
		s    transcoding.Source
		want bool
	}{
		{transcoding.Source{Codec: "hevc", Profile: "Main 10", PixFmt: "yuv420p10le", Width: 3840, Height: 2160}, true},
		{transcoding.Source{Codec: "hevc", Profile: "Main", PixFmt: "yuv420p", Width: 3840, Height: 2160}, true},
		{transcoding.Source{Codec: "h264", Profile: "High", PixFmt: "yuv420p", BitDepth: 8, Width: 1920, Height: 1080}, true},
		{transcoding.Source{Codec: "h264", Profile: "High 10", PixFmt: "yuv420p10le", BitDepth: 10, Width: 1920, Height: 1080}, false},
		{transcoding.Source{Codec: "hevc", Profile: "Rext", PixFmt: "yuv422p10le", Width: 3840, Height: 2160}, false},
		{transcoding.Source{Codec: "h264", PixFmt: "yuv420p", BitDepth: 8, Width: 720, Height: 576, Interlaced: true}, false},
		{transcoding.Source{Codec: "hevc", Profile: "Main", Width: 7680, Height: 4320}, false},
		{transcoding.Source{Codec: "av1", Profile: "Main", Width: 1920, Height: 1080}, false},
	} {
		if got := gs101Decodes(c.s); got != c.want {
			t.Errorf("%+v: %v", c.s, got)
		}
	}
}

func TestGS101DecodesAV1(t *testing.T) {
	for _, c := range []struct {
		s    transcoding.Source
		want bool
	}{
		{transcoding.Source{Codec: "av1", Profile: "Main", PixFmt: "yuv420p10le", Width: 3840, Height: 2160}, true},
		{transcoding.Source{Codec: "av1", Profile: "Main", PixFmt: "yuv420p", Width: 1920, Height: 1080}, true},
		{transcoding.Source{Codec: "av1", Profile: "High", PixFmt: "yuv444p", Width: 1920, Height: 1080}, false},
		{transcoding.Source{Codec: "av1", Profile: "Professional", PixFmt: "yuv420p12le", Width: 1920, Height: 1080}, false},
		{transcoding.Source{Codec: "av1", Profile: "Main", Width: 7680, Height: 4320}, false},
		{transcoding.Source{Codec: "hevc", Profile: "Main", PixFmt: "yuv420p", Width: 1920, Height: 1080}, false},
	} {
		if got := gs101DecodesAV1(c.s); got != c.want {
			t.Errorf("%+v: %v", c.s, got)
		}
	}
}

func TestNoHardwareOnAMachineWithout(t *testing.T) {
	if _, err := os.Stat("/dev/g2d"); err == nil {
		t.Skip("this machine has the hardware")
	}
	if hw := (Engine{Path: "/nonexistent/ffmpeg"}).Hardware(context.Background()); hw.Name != "" {
		t.Fatalf("%+v", hw)
	}
}

// gen makes a test file with ffmpeg; returns its directory.
func gen(t *testing.T, ff, name string, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	all := append([]string{"-nostdin", "-hide_banner", "-v", "error", "-y"}, args...)
	if out, err := exec.Command(ff, append(all, filepath.Join(dir, name))...).CombinedOutput(); err != nil {
		t.Fatalf("fixture %s: %v\n%s", name, err, out)
	}
	return dir
}

type videoProbe struct {
	Streams []struct {
		CodecName      string `json:"codec_name"`
		Profile        string `json:"profile"`
		Width          int    `json:"width"`
		Height         int    `json:"height"`
		PixFmt         string `json:"pix_fmt"`
		FieldOrder     string `json:"field_order"`
		ColorPrimaries string `json:"color_primaries"`
		ColorTransfer  string `json:"color_transfer"`
		ColorSpace     string `json:"color_space"`
	} `json:"streams"`
}

func probeVideo(t *testing.T, probe, path string) videoProbe {
	t.Helper()
	out, err := exec.Command(probe, "-v", "error", "-select_streams", "v:0", "-print_format", "json", "-show_streams", path).CombinedOutput()
	if err != nil {
		t.Fatalf("ffprobe: %v\n%s", err, out)
	}
	var v videoProbe
	if err := json.Unmarshal(out, &v); err != nil || len(v.Streams) != 1 {
		t.Fatalf("ffprobe output: %s (%v)", out, err)
	}
	return v
}

func encodeRun(t *testing.T, ff, src, rel string, spec transcoding.Spec) (string, *transcoding.Manager, id.ID) {
	t.Helper()
	m, err := transcoding.NewManager(Engine{Path: ff}, transcoding.Options{Dir: filepath.Join(t.TempDir(), "t"), MaxEncodes: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	if !m.CanEncodeVideo() {
		t.Fatal("self-test failed")
	}
	sid := id.New()
	spec.Root, spec.RelPath = src, rel
	if err := m.Start(context.Background(), sid, spec); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		in, ok := m.Info(sid)
		if ok && in.Ended {
			if in.Failed {
				t.Fatal("run failed")
			}
			p, _ := m.File(sid, transcoding.PlaylistName)
			return p, m, sid
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("run did not end")
	return "", nil, sid
}

func TestEncodeHEVCToH264WithScaleAndColours(t *testing.T) {
	ff, probe := tools(t)
	src := gen(t, ff, "film.mkv", "-f", "lavfi", "-t", "13", "-i", "testsrc2=size=1920x1080:rate=24", "-f", "lavfi", "-t", "13", "-i", "sine",
		"-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le", "-x265-params", "log-level=error:colorprim=bt709:transfer=bt709:colormatrix=bt709",
		"-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-c:a", "ac3")
	path, _, _ := encodeRun(t, ff, src, "film.mkv", transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: 1, AudioChannels: 2,
		Encode: &transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 2000000}})
	v := probeVideo(t, probe, path).Streams[0]
	if v.CodecName != "h264" || v.Profile != "High" || v.Width != 1280 || v.Height != 720 || v.PixFmt != "yuv420p" {
		t.Fatalf("output: %+v", v)
	}
	// SDR signalling kept: a colour error is a blocking bug (§6).
	if v.ColorPrimaries != "bt709" || v.ColorTransfer != "bt709" || v.ColorSpace != "bt709" {
		t.Fatalf("colours lost: %+v", v)
	}
	// Segments cut at the target: a keyframe every 2 s.
	total, text := playlistDuration(t, path)
	if total < 12 || total > 14 || strings.Count(text, "#EXTINF:2.0") < 5 || !strings.Contains(text, "#EXT-X-ENDLIST") {
		t.Fatalf("playlist (%.2f s):\n%s", total, text)
	}
}

func TestSoftwareToneMapGivesAnOrdinaryPicture(t *testing.T) {
	ff, probe := tools(t)
	if !(Engine{Path: ff}).Hardware(context.Background()).SoftToneMap {
		t.Fatal("the filters of the test image were not found")
	}
	src := gen(t, ff, "hdr.mkv", "-f", "lavfi", "-t", "4", "-i", "testsrc2=size=1920x1080:rate=24", "-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le",
		"-x265-params", "log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc", "-color_primaries", "bt2020", "-color_trc", "smpte2084", "-colorspace", "bt2020nc")
	path, _, _ := encodeRun(t, ff, src, "hdr.mkv", transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 2000000, ToneMap: true, SoftToneMap: true}})
	v := probeVideo(t, probe, path).Streams[0]
	if v.CodecName != "h264" || v.Width != 1280 || v.Height != 720 || v.PixFmt != "yuv420p" || v.ColorTransfer != "bt709" || v.ColorPrimaries != "bt709" {
		t.Fatalf("output: %+v", v)
	}
}

// ProtoFlix's FFmpeg maps HLG in its tone filter: found at startup, and an
// HLG film comes out as ordinary BT.709, as bright as the chain makes it.
func TestToneFilterMapsHLG(t *testing.T) {
	ff, probe := tools(t)
	hw := (Engine{Path: ff}).Hardware(context.Background())
	if !hw.ToneFilterHLG {
		if hw.ToneFilter {
			t.Fatal("a tone filter that does not map HLG: built before 2026-11-11")
		}
		t.Skip("not ProtoFlix's FFmpeg")
	}
	src := gen(t, ff, "hlg.mkv", "-f", "lavfi", "-t", "4", "-i", "testsrc2=size=1920x1080:rate=24", "-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le",
		"-x265-params", "log-level=error:colorprim=bt2020:transfer=arib-std-b67:colormatrix=bt2020nc", "-color_primaries", "bt2020", "-color_trc", "arib-std-b67", "-colorspace", "bt2020nc")
	mean := func(enc transcoding.VideoEncode) float64 {
		path, _, _ := encodeRun(t, ff, src, "hlg.mkv", transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &enc})
		v := probeVideo(t, probe, path).Streams[0]
		if v.CodecName != "h264" || v.Width != 1280 || v.PixFmt != "yuv420p" || v.ColorTransfer != "bt709" {
			t.Fatalf("output: %+v", v)
		}
		out, err := exec.Command(ff, "-nostdin", "-hide_banner", "-i", path, "-vf", "signalstats,metadata=print:key=lavfi.signalstats.YAVG", "-f", "null", "-").CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		var sum float64
		var n int
		for _, line := range strings.Split(string(out), "\n") {
			if _, v, ok := strings.Cut(line, "lavfi.signalstats.YAVG="); ok {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					sum, n = sum+f, n+1
				}
			}
		}
		if n == 0 {
			t.Fatalf("no levels: %s", out)
		}
		return sum / float64(n)
	}
	base := transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 2000000, ToneMap: true, SoftToneMap: true}
	filter := base
	filter.ToneFilter, filter.ToneHLG = true, true
	c, f := mean(base), mean(filter)
	if math.Abs(c-f) > 1.5 {
		t.Fatalf("luma: chain %.1f, filter %.1f", c, f)
	}
}

// The same build reshapes Dolby Vision profile 5. No test picture carries an
// RPU: the bench has the real file (engine/ffmpeg/bench/dovi.sh).
func TestToneFilterSaysItReshapesDolbyVision(t *testing.T) {
	ff, _ := tools(t)
	hw := (Engine{Path: ff}).Hardware(context.Background())
	if hw.ToneFilterHLG != hw.ToneFilterDoVi {
		t.Fatalf("HLG %v, Dolby Vision %v: the same build has both", hw.ToneFilterHLG, hw.ToneFilterDoVi)
	}
	if !hw.ToneFilterDoVi {
		t.Skip("not ProtoFlix's FFmpeg, or built before 2026-11-11")
	}
}

// A real Dolby Vision profile 5 film through the engine, as the server runs
// it: scaled, reshaped, mapped, encoded. Its file comes from
// PROTOFLIX_DV5_SAMPLE (the bench's, engine/ffmpeg/bench/dovi.sh); none, skipped.
func TestDolbyVision5ThroughTheEngine(t *testing.T) {
	sample := os.Getenv("PROTOFLIX_DV5_SAMPLE")
	if sample == "" {
		t.Skip("PROTOFLIX_DV5_SAMPLE not set")
	}
	ff, probe := tools(t)
	if !(Engine{Path: ff}).Hardware(context.Background()).ToneFilterDoVi {
		t.Fatal("this FFmpeg does not reshape Dolby Vision")
	}
	path, _, _ := encodeRun(t, ff, filepath.Dir(sample), filepath.Base(sample), transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Seek: 30 * time.Second,
		Encode: &transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4000000, ToneMap: true, SoftToneMap: true, ToneFilter: true, ToneDoVi: true}})
	if v := probeVideo(t, probe, path).Streams[0]; v.CodecName != "h264" || v.Width != 1280 || v.PixFmt != "yuv420p" || v.ColorTransfer != "bt709" {
		t.Fatalf("output: %+v", v)
	}
}

// The same build measures each scene's peak: found at startup, and a PQ film
// mapped that way comes out as ordinary BT.709.
func TestToneFilterSceneFollowsThePeak(t *testing.T) {
	ff, probe := tools(t)
	hw := (Engine{Path: ff}).Hardware(context.Background())
	if !hw.ToneFilterDynamic {
		if hw.ToneFilterHLG {
			t.Fatal("HLG found, the scene peak not: the same build has both")
		}
		t.Skip("not ProtoFlix's FFmpeg, or built before 2026-11-11")
	}
	src := gen(t, ff, "hdr.mkv", "-f", "lavfi", "-t", "4", "-i", "testsrc2=size=1920x1080:rate=24", "-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le",
		"-x265-params", "log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc", "-color_primaries", "bt2020", "-color_trc", "smpte2084", "-colorspace", "bt2020nc")
	path, _, _ := encodeRun(t, ff, src, "hdr.mkv", transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 2000000, ToneMap: true, SoftToneMap: true, ToneFilter: true, ToneDynamic: true, TonePeakNits: 1000}})
	if v := probeVideo(t, probe, path).Streams[0]; v.CodecName != "h264" || v.Width != 1280 || v.PixFmt != "yuv420p" || v.ColorTransfer != "bt709" {
		t.Fatalf("output: %+v", v)
	}
}

func TestDeinterlace(t *testing.T) {
	ff, probe := tools(t)
	src := gen(t, ff, "tv.mkv", "-f", "lavfi", "-t", "4", "-i", "testsrc2=size=720x576:rate=25",
		"-vf", "tinterlace=interleave_top,fieldorder=tff", "-c:v", "libx264", "-preset", "ultrafast", "-flags", "+ildct+ilme", "-pix_fmt", "yuv420p")
	if in := probeVideo(t, probe, filepath.Join(src, "tv.mkv")).Streams[0]; in.FieldOrder == "progressive" || in.FieldOrder == "" {
		t.Fatalf("fixture not interlaced: %+v", in)
	}
	path, _, _ := encodeRun(t, ff, src, "tv.mkv", transcoding.Spec{VideoIndex: 0, VideoCodec: "h264", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 720, Height: 576, Bitrate: 2000000, Deinterlace: true}})
	if v := probeVideo(t, probe, path).Streams[0]; strings.ContainsAny(v.FieldOrder, "tb") && v.FieldOrder != "progressive" {
		t.Fatalf("still interlaced: %+v", v)
	}
}

func TestEncodeSlotsAndSeek(t *testing.T) {
	ff, _ := tools(t)
	src := gen(t, ff, "f.mkv", "-f", "lavfi", "-t", "120", "-i", "testsrc2=size=320x240:rate=24", "-c:v", "libx264", "-preset", "ultrafast", "-g", "48", "-pix_fmt", "yuv420p")
	m, err := transcoding.NewManager(Engine{Path: ff}, transcoding.Options{Dir: filepath.Join(t.TempDir(), "t"), MaxEncodes: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Shutdown()
	enc := transcoding.Spec{Root: src, RelPath: "f.mkv", VideoIndex: 0, VideoCodec: "h264", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 160, Height: 120, Bitrate: 500000}}
	ctx := context.Background()
	a := id.New()
	if err := m.Start(ctx, a, enc); err != nil {
		t.Fatal(err)
	}
	// A second encode waits for nothing: it is refused. A remux still goes.
	if err := m.Start(ctx, id.New(), enc); !errors.Is(err, transcoding.ErrBusy) {
		t.Fatalf("second encode: %v", err)
	}
	remux := enc
	remux.Encode = nil
	b := id.New()
	if err := m.Start(ctx, b, remux); err != nil {
		t.Fatalf("remux beside an encode: %v", err)
	}
	// A seek of the same session keeps its slot.
	enc.Seek = time.Minute
	if err := m.Start(ctx, a, enc); err != nil {
		t.Fatalf("seek of an encode: %v", err)
	}
	if in, _ := m.Info(a); in.Offset != time.Minute {
		t.Fatalf("offset: %+v", in)
	}
	time.Sleep(1500 * time.Millisecond)
	if in, _ := m.Info(a); in.Speed <= 0 && !in.Ended {
		t.Fatalf("speed not reported: %+v", in)
	}
}

func TestSelfTestFailsWithoutEncoder(t *testing.T) {
	if err := (Engine{Path: "/nonexistent/ffmpeg"}).SelfTest(context.Background()); err == nil {
		t.Fatal("self-test passed without ffmpeg")
	}
}

func TestHeightForSpeedLeavesRoom(t *testing.T) {
	for _, c := range []struct {
		fps  float64
		want int
	}{{600, 2160}, {250, 2160}, {200, 1440}, {110, 1440}, {70, 1080}, {50, 720}, {5, 720}} {
		if got := heightForSpeed(c.fps); got != c.want {
			t.Errorf("%v images/s in 1080p: %d, want %d", c.fps, got, c.want)
		}
	}
}

func TestSoftwareEncoderIsTimedHere(t *testing.T) {
	ff, _ := tools(t)
	hw := Engine{Path: ff}.Hardware(context.Background())
	if hw.Name != "" {
		t.Skip("this machine has the hardware")
	}
	if hw.MaxHeight < 720 {
		t.Fatalf("max height: %d", hw.MaxHeight)
	}
	// The faster settings are timed too, each faster than the one before. A
	// small margin: two timings of the same work differ a little.
	f := hw.SoftwareEncodeFaster
	if !(f[0] > hw.SoftwareEncode*0.95 && f[1] > f[0]) {
		t.Errorf("x264 %.0f, faster %.0f and %.0f pixels a second", hw.SoftwareEncode, f[0], f[1])
	}
	t.Logf("this machine holds %dp; x264 %.0f, faster %.0f and %.0f Mpx/s", hw.MaxHeight, hw.SoftwareEncode/1e6, f[0]/1e6, f[1]/1e6)
}

// The faster settings change x264's preset and options only: same rate control,
// level, threads and key frames.
func TestFasterSettingsKeepTheRest(t *testing.T) {
	e := transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 4e6}
	for faster, want := range []string{"-preset veryfast .* log-level=error:subme=4:trellis=1:me=dia:rc-lookahead=20:bframes=1:partitions=i8x8$", "-preset veryfast .* log-level=error:subme=1:trellis=1:me=dia:rc-lookahead=20:bframes=1:partitions=i8x8$", "-preset superfast .* log-level=error$"} {
		e.Faster = faster
		args := strings.Join(codecArgs(e), " ")
		if !regexp.MustCompile(want).MatchString(args) {
			t.Errorf("%d: %s", faster, args)
		}
		for _, s := range []string{"-crf 15 -maxrate 4000000 -bufsize 8000000", "-level:v 4.1", "-threads", keyFrames} {
			if !strings.Contains(args, s) {
				t.Errorf("%d lacks %q: %s", faster, s, args)
			}
		}
	}
}

// The steps between decoder and encoder are timed: zscale everywhere (4K to
// 720p), the
// tone filter only with ProtoFlix's FFmpeg. A machine that cannot zscale
// 1080p at 24 images a second is no server.
func TestSoftwareFiltersAreTimed(t *testing.T) {
	ff, _ := tools(t)
	e := Engine{Path: ff}
	scale, tone := e.softwareFilters(context.Background(), false)
	if scale < 1920*1080*24 || tone != 0 {
		t.Fatalf("without tones: scale %.0f, tone %.0f", scale, tone)
	}
	if !e.Hardware(context.Background()).ToneFilterDynamic {
		t.Skip("not ProtoFlix's FFmpeg")
	}
	t.Logf("zscale %.0f Mpx/s", scale/1e6)
	if _, tone := e.softwareFilters(context.Background(), true); tone < 1280*720*24 {
		t.Fatalf("tone filter: %.0f pixels a second", tone)
	} else {
		t.Logf("tone filter %.0f Mpx/s", tone/1e6)
	}
}

// HEVC above 1080p: the MFC decodes into 10 capture buffers, not FFmpeg's 20;
// H.264, smaller pictures and an unknown size keep FFmpeg's own number.
func TestGS101DecodeBuffers(t *testing.T) {
	spec := transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 1920, Height: 1080, Bitrate: 5e6, ToneMap: true, HWDecode: true, Hardware: hardwareGS101,
			SourceWidth: 3840, SourceHeight: 2160}}
	if p := strings.Join(prefix(spec), " "); !strings.Contains(p, "-c:v hevc_v4l2m2m -num_capture_buffers 10") {
		t.Errorf("4K: %s", p)
	}
	spec.Encode.SourceWidth, spec.Encode.SourceHeight = 3840, 1600 // scope
	if p := strings.Join(prefix(spec), " "); !strings.Contains(p, "-num_capture_buffers 10") {
		t.Errorf("4K scope: %s", p)
	}
	for _, size := range [][2]int{{1920, 1080}, {1920, 800}, {0, 0}} {
		spec.Encode.SourceWidth, spec.Encode.SourceHeight = size[0], size[1]
		if p := strings.Join(prefix(spec), " "); !strings.Contains(p, "-c:v hevc_v4l2m2m") || strings.Contains(p, "num_capture_buffers") {
			t.Errorf("%v: %s", size, p)
		}
	}
	spec.VideoCodec, spec.Encode.SourceWidth, spec.Encode.SourceHeight = "h264", 3840, 2160
	if p := strings.Join(prefix(spec), " "); !strings.Contains(p, "-c:v h264_v4l2m2m") || strings.Contains(p, "num_capture_buffers") {
		t.Errorf("H.264 4K: %s", p)
	}
	// Decoded by the processor: nothing of the MFC.
	spec.VideoCodec, spec.Encode.HWDecode = "hevc", false
	if p := strings.Join(prefix(spec), " "); strings.Contains(p, "num_capture_buffers") {
		t.Errorf("software decode: %s", p)
	}
}
