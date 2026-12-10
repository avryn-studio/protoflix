package ffmpeg

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/transcoding"
)

func TestVAAPIArgsKeepThePictureOnTheCardWhenTheyCan(t *testing.T) {
	args := func(e transcoding.VideoEncode) (string, string) {
		e.Hardware, e.Width, e.Height, e.Bitrate = vaapiName("/dev/dri/renderD129"), 1920, 1080, 12e6
		p := strings.Join(prefix(transcoding.Spec{VideoCodec: "hevc", Encode: &e}), " ")
		return p, strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}), " ")
	}
	const device = "-init_hw_device vaapi=va:/dev/dri/renderD129 -filter_hw_device va"
	// All on the card.
	p, a := args(transcoding.VideoEncode{HWDecode: true})
	if !strings.Contains(p, device+" -hwaccel vaapi -hwaccel_device va -hwaccel_output_format vaapi") ||
		!strings.Contains(a, "-vf scale_vaapi=w=1920:h=1080:format=nv12 -c:v h264_vaapi") || strings.Contains(a, "hwupload") {
		t.Errorf("on the card:\n%s\n%s", p, a)
	}
	// Tones on the processor, decoding and scaling still on the card.
	p, a = args(transcoding.VideoEncode{HWDecode: true, ToneMap: true, SoftToneMap: true})
	if !strings.Contains(p, "-hwaccel_output_format vaapi") || !strings.Contains(a, "scale_vaapi=w=1920:h=1080:format=p010,hwdownload") ||
		!strings.Contains(a, "zscale") || !strings.Contains(a, "format=nv12,hwupload -c:v h264_vaapi") {
		t.Errorf("tones:\n%s\n%s", p, a)
	}
	// Not decoded by the card: read by the processor, sent to the card to be encoded.
	p, a = args(transcoding.VideoEncode{})
	if !strings.Contains(p, device) || strings.Contains(p, "hwaccel") || strings.Contains(a, "scale_vaapi") ||
		!strings.Contains(a, "scale=1920:1080:flags=bicubic,format=nv12,hwupload -c:v h264_vaapi") {
		t.Errorf("software decode:\n%s\n%s", p, a)
	}
	// Subtitles are drawn in memory.
	sub := 3
	p, a = args(transcoding.VideoEncode{HWDecode: true, BurnSubtitle: &sub})
	if !strings.Contains(p, "-hwaccel vaapi") || strings.Contains(p, "hwaccel_output_format") || strings.Contains(a, "scale_vaapi") ||
		!strings.Contains(a, "overlay") || !strings.Contains(a, "format=nv12,hwupload[v]") {
		t.Errorf("subtitles:\n%s\n%s", p, a)
	}
	// Drawn by the card: the subtitle goes up at the size of its canvas, and
	// overlay_vaapi scales it in the blend. The processor never scales it:
	// a 2160p canvas in bgra cost the N100 most of a core. Cropped first to
	// what shows on the picture: Intel's driver refuses a blend outside it.
	p, a = args(transcoding.VideoEncode{HWDecode: true, BurnSubtitle: &sub, CardOverlay: true})
	if !strings.Contains(p, "-hwaccel_output_format vaapi") ||
		!strings.Contains(a, "[0:0]scale_vaapi=w=1920:h=1080:format=nv12[base];[0:3]crop=w=iw:h='trunc(if(lt(iw/ih,1.6),ih,min(ih,iw*1080/1920))/2)*2':y='trunc((ih-oh)*3/8)*2',format=bgra,hwupload[sub];[base][sub]overlay_vaapi=w=1920:h='trunc(if(lt(overlay_iw/overlay_ih,1.6),1080,1920*overlay_ih/overlay_iw)/2)*2':x='trunc((W-w)/4)*2':y='trunc((H-h)*3/8)*2':eof_action=pass[v]") ||
		strings.Contains(a, "flags=bicubic") || strings.Contains(a, "hwdownload") {
		t.Errorf("subtitles on the card:\n%s\n%s", p, a)
	}
	// Intel's tones: mapped on the card, in memory only to draw subtitles.
	p, a = args(transcoding.VideoEncode{HWDecode: true, ToneMap: true})
	if !strings.Contains(p, "-hwaccel_output_format vaapi") ||
		!strings.Contains(a, "-vf scale_vaapi=w=1920:h=1088,procamp_vaapi=b=16,tonemap_vaapi=format=nv12:p=bt709:t=bt709:m=bt709,scale_vaapi=w=1920:h=1080:format=nv12 -c:v h264_vaapi") || strings.Contains(a, "zscale") {
		t.Errorf("tones on the card:\n%s\n%s", p, a)
	}
	p, a = args(transcoding.VideoEncode{HWDecode: true, ToneMap: true, BurnSubtitle: &sub})
	if !strings.Contains(p, "-hwaccel_output_format vaapi") || !strings.Contains(a, "tonemap_vaapi=format=nv12:p=bt709:t=bt709:m=bt709,scale_vaapi=w=1920:h=1080:format=nv12,hwdownload,format=nv12[base]") ||
		!strings.Contains(a, "format=nv12,hwupload[v]") {
		t.Errorf("tones on the card, subtitles:\n%s\n%s", p, a)
	}
	// HDR10 kept: scaled in 10 bits on the card, HEVC Main 10, nothing mapped.
	p, a = args(transcoding.VideoEncode{HWDecode: true, KeepHDR: true})
	if !strings.Contains(p, "-hwaccel_output_format vaapi") ||
		!strings.Contains(a, "-vf scale_vaapi=w=1920:h=1080:format=p010 -c:v hevc_vaapi -profile:v main10 -tag:v hvc1 -rc_mode VBR") ||
		strings.Contains(a, "tonemap") || strings.Contains(a, "hwdownload") || strings.Contains(a, "h264") {
		t.Errorf("HDR kept:\n%s\n%s", p, a)
	}
	// HEVC from the card, after tones mapped there.
	_, a = args(transcoding.VideoEncode{HWDecode: true, ToneMap: true, HEVC: true})
	if !strings.Contains(a, "tonemap_vaapi") || !strings.Contains(a, "-c:v hevc_vaapi -profile:v main -tag:v hvc1 -rc_mode VBR") {
		t.Errorf("HEVC:\n%s", a)
	}
	// Reduced by zscale when there is one.
	_, a = args(transcoding.VideoEncode{ZScale: true})
	if !strings.Contains(a, "zscale=w=1920:h=1080:f=bicubic,format=nv12,hwupload") {
		t.Errorf("zscale:\n%s", a)
	}
	// Other chains are left alone.
	if d := vaapiDecoderArgs(transcoding.VideoEncode{Hardware: hardwareNVIDIA, HWDecode: true}); d != nil {
		t.Errorf("Nvidia given %v", d)
	}
}

func TestVAAPIIsNotTriedWithoutAGraphicsDevice(t *testing.T) {
	ff, _ := tools(t)
	saved := renderNodes
	t.Cleanup(func() { renderNodes = saved })
	renderNodes = func() []string { return nil }
	if hw := (Engine{Path: ff}).vaapiHardware(context.Background()); hw.Name != "" {
		t.Fatalf("%+v", hw)
	}
	// A device that is not one fails its first test, quietly.
	renderNodes = func() []string { return []string{t.TempDir()} }
	if hw := (Engine{Path: ff}).vaapiHardware(context.Background()); hw.Name != "" {
		t.Fatalf("%+v", hw)
	}
}

// Only runs on a machine with Intel or AMD graphics and their VAAPI driver.
func TestVAAPIChainOnARealDevice(t *testing.T) {
	ff, probe := tools(t)
	hw := Engine{Path: ff}.Hardware(context.Background())
	if _, ok := vaapiDevice(hw.Name); !ok {
		t.Skip("no VAAPI device here")
	}
	t.Logf("%s, decodes before software tones: %v, tones on the card: %v, only with mastering data: %v, HDR10 kept: %v",
		hw.Name, hw.DecodesBeforeSoftToneMap, hw.ToneMap, hw.ToneMapNeedsMastering, hw.KeepsHDR10)
	if hw.Decodes == nil || !hw.Decodes(transcoding.Source{Codec: "hevc", Profile: "Main 10", PixFmt: "yuv420p10le"}) {
		t.Fatal("HEVC 10 bits not decoded")
	}
	if !hw.ToneMap {
		t.Log("tones not mapped on this card")
	} else {
		// An HDR10 film that states its mastering display, mapped on the card.
		hdr := gen(t, ff, "hdr.mkv", "-f", "lavfi", "-t", "8", "-i", "testsrc2=size=1920x1080:rate=24", "-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le",
			"-x265-params", "log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc:master-display=G(13250,34500)B(7500,3000)R(34000,16000)WP(15635,16450)L(10000000,1):max-cll=1000,400")
		enc := transcoding.VideoEncode{Width: 1280, Height: 720, Bitrate: 2000000, HWDecode: true, ToneMap: true}
		path, _, _ := encodeRun(t, ff, hdr, "hdr.mkv", transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &enc})
		if v := probeVideo(t, probe, path).Streams[0]; v.CodecName != "h264" || v.Width != 1280 || v.PixFmt != "yuv420p" || v.ColorTransfer == "smpte2084" {
			t.Errorf("tones on the card: %+v", v)
		}
	}
	if !hw.KeepsHDR10 {
		t.Log("HDR10 not kept on this card")
	} else {
		hdr := gen(t, ff, "kept.mkv", "-f", "lavfi", "-t", "8", "-i", "testsrc2=size=3840x2160:rate=24", "-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le",
			"-x265-params", "log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc:master-display=G(13250,34500)B(7500,3000)R(34000,16000)WP(15635,16450)L(10000000,1):max-cll=1000,400")
		enc := transcoding.VideoEncode{Width: 1920, Height: 1080, Bitrate: 8000000, HWDecode: true, KeepHDR: true}
		path, _, _ := encodeRun(t, ff, hdr, "kept.mkv", transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &enc})
		if v := probeVideo(t, probe, path).Streams[0]; v.CodecName != "hevc" || v.Width != 1920 || v.PixFmt != "yuv420p10le" || v.ColorTransfer != "smpte2084" {
			t.Errorf("HDR kept: %+v", v)
		}
		// The segments say what the film is: a television reads it from them.
		dir := filepath.Dir(path)
		joined := filepath.Join(dir, "joined.mp4")
		init, _ := os.ReadFile(filepath.Join(dir, transcoding.InitName))
		seg, _ := os.ReadFile(filepath.Join(dir, "seg00000.m4s"))
		if err := os.WriteFile(joined, append(init, seg...), 0o644); err != nil {
			t.Fatal(err)
		}
		if !(Engine{Path: ff}).selfTestShows(context.Background(), dir, "joined.mp4", hdr10Signs...) {
			t.Error("HDR kept: mastering display or light levels lost")
		}
	}
	src := gen(t, ff, "film.mkv", "-f", "lavfi", "-t", "8", "-i", "testsrc2=size=1920x1080:rate=24", "-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le",
		"-x265-params", "log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc", "-color_primaries", "bt2020", "-color_trc", "smpte2084", "-colorspace", "bt2020nc")
	for name, enc := range map[string]transcoding.VideoEncode{
		"on the card": {Width: 1280, Height: 720, Bitrate: 2000000, HWDecode: true},
		"tones":       {Width: 1280, Height: 720, Bitrate: 2000000, HWDecode: hw.DecodesBeforeSoftToneMap, ToneMap: true, SoftToneMap: true},
		"table":       {Width: 1280, Height: 720, Bitrate: 2000000, HWDecode: hw.DecodesBeforeSoftToneMap, ToneMap: true, SoftToneMap: true, TonePeakNits: 1000},
		"processor":   {Width: 1280, Height: 720, Bitrate: 2000000},
		"interlaced":  {Width: 1280, Height: 720, Bitrate: 2000000, Deinterlace: true},
		"zscale":      {Width: 1280, Height: 720, Bitrate: 2000000, ZScale: true},
		"hevc":        {Width: 1280, Height: 720, Bitrate: 2000000, HWDecode: true, ToneMap: hw.ToneMap, HEVC: true},
	} {
		path, _, _ := encodeRun(t, ff, src, "film.mkv", transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &enc})
		v := probeVideo(t, probe, path).Streams[0]
		want := "h264"
		if enc.HEVC {
			want = "hevc"
		}
		if v.CodecName != want || v.Width != 1280 || v.Height != 720 || v.PixFmt != "yuv420p" {
			t.Errorf("%s: %+v", name, v)
		}
		// Every segment starts where it should: jumps depend on it.
		if _, text := playlistDuration(t, path); strings.Count(text, "#EXTINF:2.0") < 3 {
			t.Errorf("%s: segments:\n%s", name, text)
		}
	}
}

// HEVC Main 12 and Main 4:2:2 10: ffprobe names both "Rext"; their pixels
// tell them apart, and each goes to the card only where it was seen there.
func TestVAAPIDecodesRextByItsPixels(t *testing.T) {
	main12 := transcoding.Source{Codec: "hevc", Profile: "Rext", PixFmt: "yuv420p12le", BitDepth: 12}
	main422 := transcoding.Source{Codec: "hevc", Profile: "Rext", PixFmt: "yuv422p10le", BitDepth: 10}
	main444 := transcoding.Source{Codec: "hevc", Profile: "Rext", PixFmt: "yuv444p10le", BitDepth: 10}
	unknown := transcoding.Source{Codec: "hevc", Profile: "Rext", BitDepth: 12}
	main10 := transcoding.Source{Codec: "hevc", Profile: "Main 10", PixFmt: "yuv420p10le", BitDepth: 10}

	before := vaapiDecoders{hevc: true, hevc10: true}.decodes
	if before(main12) || before(main422) || !before(main10) {
		t.Error("a card not seen decoding Rext was given it")
	}
	only12 := vaapiDecoders{hevc: true, hevc10: true, hevc12: true}.decodes
	if !only12(main12) || only12(main422) {
		t.Error("Main 12 alone")
	}
	both := vaapiDecoders{hevc: true, hevc10: true, hevc12: true, hevc422: true}.decodes
	if !both(main12) || !both(main422) || both(main444) || both(unknown) {
		t.Error("Main 12 and 4:2:2 10, nothing else of Rext")
	}
	// Interlaced, only where the card deinterlaces (its chain was tried on
	// these samples too).
	inter := main12
	inter.Interlaced = true
	if both(inter) || !(vaapiDecoders{hevc12: true, deinterlace: true}).decodes(inter) {
		t.Error("interlaced Main 12")
	}
}
