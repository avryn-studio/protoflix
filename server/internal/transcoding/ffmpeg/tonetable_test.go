package ffmpeg

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/transcoding"
)

func TestToneTableShape(t *testing.T) {
	table := string(toneTable(1000))
	lines := strings.Split(strings.TrimSpace(table), "\n")
	if lines[0] != "LUT_3D_SIZE 49" || len(lines) != 3+49*49*49 {
		t.Fatalf("%q, %d lines", lines[0], len(lines))
	}
	if lines[3] != "0.000000 0.000000 0.000000" {
		t.Errorf("black: %q", lines[3])
	}
	// White of the coding is far above a film of 1000 nits, held at white.
	if lines[len(lines)-1] != "1.000000 1.000000 1.000000" {
		t.Errorf("white: %q", lines[len(lines)-1])
	}
	// A film that stops lower has its highlights set brighter.
	if bytes.Equal(toneTable(400), toneTable(1000)) {
		t.Error("the peak changes nothing")
	}
	// Nonsense stays within bounds.
	if !bytes.Equal(toneTable(1), toneTable(100)) || !bytes.Equal(toneTable(1e6), toneTable(10000)) {
		t.Error("peaks not bounded")
	}
}

// The table must give the picture of the chain it stands for.
func TestToneTableGivesThePictureOfTheChain(t *testing.T) {
	ff, _ := tools(t)
	dir := t.TempDir()
	if err := writeToneTable(dir, 1000); err != nil {
		t.Fatal(err)
	}
	mark := "setparams=range=tv:color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc"
	patch := func(rgb [3]int, filter string) [3]int {
		t.Helper()
		// Marked in the conversion's own filters: FFmpeg 5.1 loses the colours a
		// lavfi source sets.
		src := fmt.Sprintf("color=c=0x%02x%02x%02x:s=16x16:d=0.1:r=10,format=gbrp,zscale=m=2020_ncl:r=tv:min=gbr:rin=pc,format=yuv420p10le", rgb[0], rgb[1], rgb[2])
		cmd := exec.CommandContext(context.Background(), ff, "-hide_banner", "-v", "error", "-f", "lavfi", "-i", src,
			"-vf", mark+","+filter, "-frames:v", "1", "-f", "rawvideo", "-pix_fmt", "yuv420p", "-")
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil || len(out) < 16*16 {
			t.Fatalf("%s: %v", filter, err)
		}
		return [3]int{int(out[0]), int(out[16*16]), int(out[16*16+64])}
	}
	for _, rgb := range [][3]int{{120, 120, 120}, {60, 60, 60}, {170, 170, 170}, {150, 100, 100}, {90, 110, 80}, {180, 140, 90}, {60, 60, 200}} {
		chain, table := patch(rgb, toneMapChain), patch(rgb, toneTableFilter+",format=yuv420p")
		for i := range chain {
			if d := chain[i] - table[i]; d < -4 || d > 4 {
				t.Errorf("%v: chain %v, table %v", rgb, chain, table)
				break
			}
		}
	}
}

func TestToneTableInAConversion(t *testing.T) {
	ff, probe := tools(t)
	hw := (Engine{Path: ff}).Hardware(context.Background())
	if hw.ToneFilter {
		// ProtoFlix's own FFmpeg: its filter replaces the table, which is then
		// not even tried (hardware.go).
		t.Skip("tonemap_protoflix replaces the table with this FFmpeg")
	}
	if !hw.ToneTable {
		t.Fatal("lut3d was not found in the test image")
	}
	src := gen(t, ff, "hdr.mkv", "-f", "lavfi", "-t", "4", "-i", "testsrc2=size=1920x1080:rate=24", "-c:v", "libx265", "-preset", "ultrafast",
		"-x265-params", "log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc", "-color_primaries", "bt2020", "-color_trc", "smpte2084", "-colorspace", "bt2020nc", "-pix_fmt", "yuv420p10le")
	path, _, _ := encodeRun(t, ff, src, "hdr.mkv", transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1,
		Encode: &transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 2000000, ToneMap: true, SoftToneMap: true, TonePeakNits: 1000}})
	v := probeVideo(t, probe, path).Streams[0]
	if v.CodecName != "h264" || v.Width != 1280 || v.PixFmt != "yuv420p" || v.ColorTransfer != "bt709" || v.ColorPrimaries != "bt709" {
		t.Fatalf("output: %+v", v)
	}
	if _, err := filepath.Abs(path); err != nil {
		t.Fatal(err)
	}
}

func TestToneTableArguments(t *testing.T) {
	args := func(e transcoding.VideoEncode) (string, string) {
		e.Width, e.Height, e.Bitrate, e.Hardware = 1920, 800, 12000000, hardwareNVIDIA
		s := transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}
		return strings.Join(prefix(s), " "), strings.Join(Args(s), " ")
	}
	// Scaled on the card, tones from the table.
	p, a := args(transcoding.VideoEncode{HWDecode: true, ToneMap: true, SoftToneMap: true, TonePeakNits: 1000})
	if !strings.Contains(p, "-hwaccel_output_format cuda") || !strings.Contains(a, "scale_cuda=1920:800:format=p010le:interp_algo=lanczos,hwdownload,format=p010le,zscale=m=gbr") ||
		!strings.Contains(a, "format=gbrpf32le,lut3d=file=tone.cube") || strings.Contains(a, "zscale=t=linear") || !strings.HasSuffix(strings.Split(a, " -c:v")[0], "format=nv12") {
		t.Errorf("table:\n%s\n%s", p, a)
	}
	// No peak known, or not PQ: still scaled on the card, tones by the chain.
	p, a = args(transcoding.VideoEncode{HWDecode: true, ToneMap: true, SoftToneMap: true})
	if !strings.Contains(p, "-hwaccel_output_format cuda") || !strings.Contains(a, "scale_cuda=1920:800:format=p010le:interp_algo=lanczos,hwdownload,format=p010le,zscale") || strings.Contains(a, "lut3d") {
		t.Errorf("chain:\n%s\n%s", p, a)
	}
	// Decoded by the processor: scaled there.
	p, a = args(transcoding.VideoEncode{ToneMap: true, SoftToneMap: true, TonePeakNits: 1000})
	if strings.Contains(p, "hwaccel") || strings.Contains(a, "scale_cuda") || !strings.Contains(a, "zscale=w=1920:h=800:f=bicubic,zscale=m=gbr") {
		t.Errorf("processor:\n%s\n%s", p, a)
	}
	// Subtitles to draw: in memory from the decoder on.
	burn := 2
	p, a = args(transcoding.VideoEncode{HWDecode: true, ToneMap: true, SoftToneMap: true, TonePeakNits: 1000, BurnSubtitle: &burn})
	if strings.Contains(p, "hwaccel_output_format") || strings.Contains(a, "scale_cuda") || !strings.Contains(a, "lut3d") {
		t.Errorf("subtitles:\n%s\n%s", p, a)
	}
}

// ProtoFlix's own FFmpeg maps HDR10 with its filter: no table to write.
func TestToneFilterArguments(t *testing.T) {
	e := transcoding.VideoEncode{Width: 1920, Height: 800, Bitrate: 8000000, ToneMap: true, SoftToneMap: true, ToneFilter: true, TonePeakNits: 1000, ZScale: true}
	a := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}), " ")
	if !strings.Contains(a, "zscale=w=1920:h=800:f=bicubic,tonemap_protoflix=peak=1000,format=yuv420p") || strings.Contains(a, "lut3d") || usesToneTable(e) {
		t.Errorf("filter: %s", a)
	}
	e.TonePeakNits = 0
	if a := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}), " "); !strings.Contains(a, ",tonemap_protoflix,") {
		t.Errorf("no peak: %s", a)
	}
	// The scene's peak, under the film's; or alone.
	dyn := e
	dyn.ToneDynamic, dyn.TonePeakNits = true, 1000
	if a := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &dyn}), " "); !strings.Contains(a, ",tonemap_protoflix=peak=1000:dynamic=1,") {
		t.Errorf("dynamic: %s", a)
	}
	dyn.TonePeakNits = 0
	if a := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &dyn}), " "); !strings.Contains(a, ",tonemap_protoflix=dynamic=1,") {
		t.Errorf("dynamic, no peak: %s", a)
	}
	// Dolby Vision profile 5: said, no peak (the RPU's), each frame's own if dynamic.
	dv := e
	dv.ToneDoVi, dv.TonePeakNits = true, 0
	if a := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &dv}), " "); !strings.Contains(a, ",tonemap_protoflix=trc=dovi,") {
		t.Errorf("dovi: %s", a)
	}
	dv.ToneDynamic = true
	if a := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &dv}), " "); !strings.Contains(a, ",tonemap_protoflix=trc=dovi:dynamic=1,") {
		t.Errorf("dovi, dynamic: %s", a)
	}
	// HLG: said to the filter, no peak.
	hlg := e
	hlg.ToneHLG = true
	if a := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &hlg}), " "); !strings.Contains(a, ",tonemap_protoflix=trc=hlg,") {
		t.Errorf("hlg: %s", a)
	}
	// Scaled on the card, brought to memory in 10 bits, mapped by the filter.
	e.Hardware, e.HWDecode = vaapiName("/dev/dri/renderD128"), true
	if a := strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}), " "); !strings.Contains(a, "hwdownload,format=p010le,tonemap_protoflix,format=nv12,hwupload") {
		t.Errorf("card: %s", a)
	}
}

// A table in a folder whose path has what the filter graph and the option
// parser both treat apart: a quote and a comma everywhere, and a drive's
// colon and backslashes on Windows. Escaped once, a Windows path was cut at
// its colon and the table never tried.
func TestEscapeFilterPathReachesTheFile(t *testing.T) {
	ff, _ := tools(t)
	dir := filepath.Join(t.TempDir(), "it's, a table")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeToneTable(dir, 1000); err != nil {
		t.Fatal(err)
	}
	vf := "format=gbrpf32le,lut3d=file=" + escapeFilterPath(filepath.Join(dir, toneTableFile)) + ":interp=tetrahedral"
	if err := (Engine{Path: ff}).selfTestRun(context.Background(), []string{"-f", "lavfi", "-i", "testsrc2=size=64x64", "-frames:v", "1", "-vf", vf}, "-f", "null", "-"); err != nil {
		t.Fatalf("%s: %v", vf, err)
	}
}
