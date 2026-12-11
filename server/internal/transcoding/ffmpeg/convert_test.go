package ffmpeg

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/transcoding"
)

const ourToneHelp = "tonemap_protoflix AVOptions:\n     hlg  2  ARIB STD-B67 (HLG)\n     dovi 3  Dolby Vision profile 5, reshaped by its RPU\n"

func TestConvertMakesThePictureAsPlaybackDoes(t *testing.T) {
	s := transcoding.ConvertSpec{VideoIndex: 0, AudioIndex: 1, Height: 720, VideoBitrate: 3_000_000, ToneMap: true, Deinterlace: true}
	a := strings.Join(convertArgs(s, "out.mp4", ourToneHelp), " ")
	for _, want := range []string{
		"-vf " + deinterlace + ",zscale=w=-2:h=720:f=bicubic,tonemap_protoflix,format=yuv420p ",
		"-crf 15 -maxrate 3000000 -bufsize 6000000", x264Settings[0].params,
	} {
		if !strings.Contains(a, want) {
			t.Fatalf("missing %q in\n%s", want, a)
		}
	}
	if strings.Contains(a, "-b:v") {
		t.Fatalf("an average bitrate: %s", a)
	}
	// An FFmpeg without ProtoFlix's filter keeps FFmpeg's chain, on the reduced picture.
	if a := strings.Join(convertArgs(s, "out.mp4", ""), " "); !strings.Contains(a, "zscale=w=-2:h=720:f=bicubic,"+toneMapChain+",format=yuv420p") {
		t.Fatalf("without the filter: %s", a)
	}
	s.ToneMap, s.Deinterlace = false, false
	if a := strings.Join(convertArgs(s, "out.mp4", ourToneHelp), " "); !strings.Contains(a, "-vf scale=-2:720:flags=bicubic,format=yuv420p ") {
		t.Fatalf("SDR: %s", a)
	}
}

func TestConvertTones(t *testing.T) {
	for _, c := range []struct {
		s    transcoding.ConvertSpec
		help string
		want string
	}{
		{transcoding.ConvertSpec{}, ourToneHelp, ""},
		{transcoding.ConvertSpec{ToneMap: true}, ourToneHelp, "tonemap_protoflix"},
		{transcoding.ConvertSpec{ToneMap: true, HLG: true}, ourToneHelp, "tonemap_protoflix=trc=hlg"},
		{transcoding.ConvertSpec{ToneMap: true, DoVi: true}, ourToneHelp, "tonemap_protoflix=trc=dovi"},
		// A filter of before HLG and Dolby Vision: FFmpeg's chain for those.
		{transcoding.ConvertSpec{ToneMap: true, HLG: true}, "tonemap_protoflix AVOptions:\n", toneMapChain},
		{transcoding.ConvertSpec{ToneMap: true, DoVi: true}, "tonemap_protoflix AVOptions:\n", toneMapChain},
		{transcoding.ConvertSpec{ToneMap: true}, "", toneMapChain},
	} {
		if got := convertTones(c.s, c.help); got != c.want {
			t.Errorf("%+v: %q, want %q", c.s, got, c.want)
		}
	}
}

func TestConvertHDRWithARealFFmpeg(t *testing.T) {
	ff, probe := tools(t)
	src := gen(t, ff, "hdr.mkv", "-f", "lavfi", "-t", "3", "-i", "testsrc2=size=1920x800:rate=24",
		"-vf", "format=yuv420p10le,setparams=color_trc=smpte2084:color_primaries=bt2020:colorspace=bt2020nc", "-c:v", "ffv1")
	dir := t.TempDir()
	s := transcoding.ConvertSpec{Root: src, RelPath: "hdr.mkv", VideoIndex: 0, AudioIndex: -1, Height: 720, VideoBitrate: 3_000_000, ToneMap: true}
	if err := (Engine{Path: ff}).Convert(context.Background(), s, dir, "out.mp4", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "out.mp4")); err != nil {
		t.Fatal(err)
	}
	if v := probeVideo(t, probe, filepath.Join(dir, "out.mp4")).Streams[0]; v.Width != 1728 || v.Height != 720 {
		t.Fatalf("%dx%d", v.Width, v.Height)
	}
}
