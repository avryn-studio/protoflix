package ffmpeg

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"protoflix/server/internal/transcoding"
)

func TestNvidiaArgsKeepThePictureOnTheCardWhenTheyCan(t *testing.T) {
	args := func(e transcoding.VideoEncode) (string, string) {
		e.Hardware, e.Width, e.Height, e.Bitrate = hardwareNVIDIA, 1920, 1080, 12e6
		p := strings.Join(prefix(transcoding.Spec{VideoCodec: "hevc", Encode: &e}), " ")
		return p, strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}), " ")
	}
	// All on the card.
	p, a := args(transcoding.VideoEncode{HWDecode: true})
	if !strings.Contains(p, "-hwaccel cuda -hwaccel_output_format cuda") || !strings.Contains(a, "scale_cuda=1920:1080:format=nv12:interp_algo=lanczos") ||
		!strings.Contains(a, "-c:v h264_nvenc") || strings.Contains(a, "format=nv12,") || strings.Contains(a, ",format=") ||
		!strings.Contains(a, " -delay 0 ") {
		t.Errorf("on the card:\n%s\n%s", p, a)
	}
	// HEVC out, and HDR10 kept: scaled in 10 bits, nothing mapped.
	if _, a = args(transcoding.VideoEncode{HWDecode: true, HEVC: true}); !strings.Contains(a, "-c:v hevc_nvenc -profile:v main -tag:v hvc1") {
		t.Errorf("hevc:\n%s", a)
	}
	p, a = args(transcoding.VideoEncode{HWDecode: true, HEVC: true, KeepHDR: true})
	if !strings.Contains(p, "-hwaccel_output_format cuda") || !strings.Contains(a, "scale_cuda=1920:1080:format=p010le:interp_algo=lanczos") ||
		!strings.Contains(a, "-c:v hevc_nvenc -profile:v main10 -tag:v hvc1") || strings.Contains(a, "tonemap") || strings.Contains(a, "hwdownload") {
		t.Errorf("HDR kept:\n%s\n%s", p, a)
	}
	// Tones on the processor, decoding and scaling still on the card.
	p, a = args(transcoding.VideoEncode{HWDecode: true, ToneMap: true, SoftToneMap: true})
	if !strings.Contains(p, "-hwaccel_output_format cuda") || !strings.Contains(a, "hwdownload") || !strings.Contains(a, "zscale") {
		t.Errorf("tones:\n%s\n%s", p, a)
	}
	// Not decoded by the card: read by the processor, encoded by the card.
	p, a = args(transcoding.VideoEncode{})
	if strings.Contains(p, "hwaccel") || strings.Contains(a, "scale_cuda") || !strings.Contains(a, "-c:v h264_nvenc") {
		t.Errorf("software decode:\n%s\n%s", p, a)
	}
	// HDR it does not decode: scaled by the processor, sent at that size, its
	// tones mapped by the card.
	tones := transcoding.VideoEncode{ToneMap: true, SoftToneMap: true, ToneFilter: true, ToneDynamic: true, TonePeakNits: 1000, CardTones: true}
	p, a = args(tones)
	if strings.Contains(p, "-hwaccel") || !strings.Contains(p, "-init_hw_device cuda=cu -filter_hw_device cu -threads") ||
		!strings.Contains(p, "-filter_threads 2") || !strings.Contains(p, "-skip_loop_filter noref") ||
		!strings.Contains(a, "-vf zscale=w=1920:h=1080:f=bicubic,format=p010le,hwupload,tonemap_protoflix_cuda=peak=1000:dynamic=1 -c:v h264_nvenc") {
		t.Errorf("tones of an uploaded picture:\n%s\n%s", p, a)
	}
	// Not without the card's filter, nor for Dolby Vision's reshaping, HEVC
	// out, a drawn subtitle or an interlaced source: the processor's, as before.
	for name, change := range map[string]func(*transcoding.VideoEncode){
		"no card filter": func(e *transcoding.VideoEncode) { e.CardTones = false },
		"dolby vision":   func(e *transcoding.VideoEncode) { e.ToneDoVi = true },
		"hevc":           func(e *transcoding.VideoEncode) { e.HEVC = true },
		"subtitle":       func(e *transcoding.VideoEncode) { e.BurnSubtitle = new(int) },
		"interlaced":     func(e *transcoding.VideoEncode) { e.Deinterlace = true },
	} {
		e := tones
		change(&e)
		if p, a = args(e); strings.Contains(p, "cuda") || strings.Contains(a, "cuda") || !strings.Contains(a, "tonemap_protoflix=") {
			t.Errorf("%s:\n%s\n%s", name, p, a)
		}
	}
	// Subtitles are drawn in memory.
	sub := 3
	p, a = args(transcoding.VideoEncode{HWDecode: true, BurnSubtitle: &sub})
	if strings.Contains(p, "hwaccel_output_format") || strings.Contains(a, "scale_cuda") || !strings.Contains(a, "overlay") {
		t.Errorf("subtitles:\n%s\n%s", p, a)
	}
	// Drawn by the card where it can: the picture stays there, the subtitle
	// is sent to it.
	p, a = args(transcoding.VideoEncode{HWDecode: true, BurnSubtitle: &sub, CardOverlay: true})
	if !strings.Contains(p, "-init_hw_device cuda=cu -filter_hw_device cu -hwaccel cuda -hwaccel_device cu -hwaccel_output_format cuda") ||
		!strings.Contains(a, "[0:0]scale_cuda=1920:1080:format=yuv420p:interp_algo=lanczos[base];[0:3]scale=") ||
		!strings.Contains(a, "format=yuva420p,hwupload[sub];[base][sub]overlay_cuda=") || !strings.Contains(a, "-c:v h264_nvenc") {
		t.Errorf("subtitles on the card:\n%s\n%s", p, a)
	}
	// Not with the HDR kept (10 bits), nor deinterlaced: in memory as before.
	for _, e := range []transcoding.VideoEncode{
		{HWDecode: true, BurnSubtitle: &sub, CardOverlay: true, HEVC: true, KeepHDR: true},
		{HWDecode: true, BurnSubtitle: &sub, CardOverlay: true, Deinterlace: true},
	} {
		if p, a = args(e); strings.Contains(a, "overlay_cuda") || strings.Contains(p, "hwaccel_output_format") {
			t.Errorf("%+v:\n%s\n%s", e, p, a)
		}
	}
	// Tones on the card, then the subtitle.
	p, a = args(transcoding.VideoEncode{HWDecode: true, BurnSubtitle: &sub, CardOverlay: true, ToneMap: true, SoftToneMap: true,
		ToneFilter: true, CardTones: true})
	if !strings.Contains(a, "tonemap_protoflix_cuda") || !strings.Contains(a, "overlay_cuda") || strings.Contains(a, "hwdownload") || !strings.Contains(a, "scale_cuda=format=yuv420p[base]") {
		t.Errorf("tones and subtitles on the card:\n%s\n%s", p, a)
	}
}

// Only runs with a card: docker run --gpus all -e NVIDIA_DRIVER_CAPABILITIES=all.
func TestNvidiaChainOnARealCard(t *testing.T) {
	ff, probe := tools(t)
	hw := Engine{Path: ff}.Hardware(context.Background())
	if hw.Name != hardwareNVIDIA {
		t.Skip("no Nvidia card here")
	}
	if hw.Decodes == nil || !hw.Decodes(transcoding.Source{Codec: "hevc", Profile: "Main 10", PixFmt: "yuv420p10le"}) {
		t.Fatal("HEVC 10 bits not decoded")
	}
	t.Logf("tones on the card: %v", hw.ToneFilterCUDA)
	// HEVC out and HDR10 kept (steps B and C), as on the iGPU.
	if !hw.EncodesHEVC || hw.EncoderHEVC != encoderNVIDIAHEVC || !hw.KeepsHDR10 {
		t.Errorf("HEVC %v (%q), HDR10 kept %v", hw.EncodesHEVC, hw.EncoderHEVC, hw.KeepsHDR10)
	} else {
		hdr := gen(t, ff, "kept.mkv", "-f", "lavfi", "-t", "8", "-i", "testsrc2=size=3840x2160:rate=24", "-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le",
			"-x265-params", "log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc:master-display=G(13250,34500)B(7500,3000)R(34000,16000)WP(15635,16450)L(10000000,1):max-cll=1000,400")
		enc := transcoding.VideoEncode{Width: 1920, Height: 1080, Bitrate: 8000000, HWDecode: true, HEVC: true, KeepHDR: true}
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
		"tones":       {Width: 1280, Height: 720, Bitrate: 2000000, HWDecode: true, ToneMap: true, SoftToneMap: true},
		"table":       {Width: 1280, Height: 720, Bitrate: 2000000, HWDecode: true, ToneMap: true, SoftToneMap: true, TonePeakNits: 1000},
		"processor":   {Width: 1280, Height: 720, Bitrate: 2000000},
		"hevc":        {Width: 1280, Height: 720, Bitrate: 2000000, HWDecode: true, HEVC: true},
		"hevc, tones": {Width: 1280, Height: 720, Bitrate: 2000000, HWDecode: true, HEVC: true, ToneMap: true, SoftToneMap: true},
		"tones on the card": {Width: 1280, Height: 720, Bitrate: 2000000, HWDecode: true, ToneMap: true, SoftToneMap: true,
			ToneFilter: true, ToneDynamic: true, CardTones: hw.ToneFilterCUDA},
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

// With ProtoFlix's tone filter on the card, an HDR10 or HLG film never leaves
// it; Dolby Vision profile 5, a subtitle drawn or no such filter go to memory
// as before.
func TestNvidiaCardTones(t *testing.T) {
	args := func(e transcoding.VideoEncode) (string, string) {
		e.Hardware, e.Width, e.Height, e.Bitrate = hardwareNVIDIA, 1920, 802, 12e6
		e.HWDecode, e.ToneMap, e.SoftToneMap, e.ToneFilter = true, true, true, true
		p := strings.Join(prefix(transcoding.Spec{VideoCodec: "hevc", Encode: &e}), " ")
		return p, strings.Join(Args(transcoding.Spec{VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1, Encode: &e}), " ")
	}
	p, a := args(transcoding.VideoEncode{CardTones: true, ToneDynamic: true, TonePeakNits: 1000})
	if !strings.Contains(p, "-hwaccel_output_format cuda") || strings.Contains(a, "hwdownload") ||
		!strings.Contains(a, "scale_cuda=1920:802:format=p010le:interp_algo=lanczos,tonemap_protoflix_cuda=peak=1000:dynamic=1 -c:v h264_nvenc") {
		t.Errorf("HDR10:\n%s\n%s", p, a)
	}
	if _, a = args(transcoding.VideoEncode{CardTones: true, ToneHLG: true}); !strings.Contains(a, "tonemap_protoflix_cuda=trc=hlg") {
		t.Errorf("HLG:\n%s", a)
	}
	// HEVC Main 10 SDR (Q-10): the tones in 10 bits, for a client that plays
	// it, where the filter can; else Main in 8 bits as before.
	if _, a = args(transcoding.VideoEncode{CardTones: true, CardTonesP010: true, HEVC: true, SDR10: true, ToneDynamic: true, TonePeakNits: 1000}); !strings.Contains(a,
		"tonemap_protoflix_cuda=peak=1000:dynamic=1:p010=1 -c:v hevc_nvenc -profile:v main10") {
		t.Errorf("SDR10:\n%s", a)
	}
	if _, a = args(transcoding.VideoEncode{CardTones: true, CardTonesP010: true, HEVC: true, SDR10: true, ToneHLG: true}); !strings.Contains(a,
		"tonemap_protoflix_cuda=trc=hlg:p010=1 -c:v hevc_nvenc -profile:v main10") {
		t.Errorf("SDR10 HLG:\n%s", a)
	}
	sub10 := 2
	for name, e := range map[string]transcoding.VideoEncode{
		"no p010":  {CardTones: true, HEVC: true, SDR10: true},
		"client":   {CardTones: true, CardTonesP010: true, HEVC: true},
		"h264":     {CardTones: true, CardTonesP010: true, SDR10: true},
		"subtitle": {CardTones: true, CardTonesP010: true, HEVC: true, SDR10: true, BurnSubtitle: &sub10},
	} {
		if _, a := args(e); strings.Contains(a, "p010=1") || strings.Contains(a, "main10") {
			t.Errorf("%s: 10 bits where it should not:\n%s", name, a)
		}
	}
	if _, a = args(transcoding.VideoEncode{CardTones: true, CardTonesDoVi: true, ToneDoVi: true, ToneDynamic: true}); !strings.Contains(a, "tonemap_protoflix_cuda=trc=dovi:dynamic=1 -c:v h264_nvenc") ||
		strings.Contains(a, "hwdownload") {
		t.Errorf("Dolby Vision 5 on the card:\n%s", a)
	}
	sub := 2
	for name, e := range map[string]transcoding.VideoEncode{
		"dolby vision 5": {CardTones: true, ToneDoVi: true},
		"subtitle":       {CardTones: true, BurnSubtitle: &sub},
		"no such filter": {},
	} {
		if _, a := args(e); strings.Contains(a, "tonemap_protoflix_cuda") || !strings.Contains(a, "tonemap_protoflix") {
			t.Errorf("%s:\n%s", name, a)
		}
	}
}

// NVENC p3 for H.264 from 12 Mb/s, p4 below; p1 for HEVC in 8-bit SDR, p4
// for HEVC that keeps HDR or is Main 10 (README, 2026-11-29 and 2026-12-11).
func TestNvidiaPresetByBitrate(t *testing.T) {
	for _, c := range []struct {
		e    transcoding.VideoEncode
		want string
	}{
		{transcoding.VideoEncode{Bitrate: 12_000_000}, "p3"},
		{transcoding.VideoEncode{Bitrate: 20_000_000}, "p3"},
		{transcoding.VideoEncode{Bitrate: 8_000_000}, "p4"},
		{transcoding.VideoEncode{Bitrate: 12_000_000, HEVC: true, HEVCBFrames: true}, "p1"},
		{transcoding.VideoEncode{Bitrate: 3_000_000, HEVC: true, HEVCBFrames: true}, "p1"},
		{transcoding.VideoEncode{Bitrate: 5_000_000, HEVC: true, SDR10: true, CardTonesP010: true, HEVCBFrames: true}, "p1"},
		// Pascal, the GTX 1650 TU117: no B-frames in HEVC.
		{transcoding.VideoEncode{Bitrate: 5_000_000, HEVC: true}, "p4"},
		{transcoding.VideoEncode{Bitrate: 5_000_000, HEVC: true, SDR10: true, CardTonesP010: true}, "p4"},
		{transcoding.VideoEncode{Bitrate: 12_000_000, HEVC: true, KeepHDR: true, HEVCBFrames: true}, "p4"},
		{transcoding.VideoEncode{Bitrate: 8_000_000, HEVCBFrames: true}, "p4"},
		{transcoding.VideoEncode{Bitrate: 12_000_000, KeepHDR: true}, "p4"},
	} {
		a := nvidiaCodec(c.e)
		if i := slices.Index(a, "-preset"); i < 0 || a[i+1] != c.want {
			t.Errorf("%+v: %v, want %s", c.e, a, c.want)
		}
		// p1 has no B-frames unless asked: never one without the other.
		if bf := slices.Contains(a, "-bf"); bf != (c.want == "p1") {
			t.Errorf("%+v: -bf %v with %s", c.e, bf, c.want)
		}
	}
}

// The encodes a card holds, from its memory (README, 2026-11-29).
func TestNvidiaEncodesFor(t *testing.T) {
	for mem, want := range map[int]int{0: nvidiaMaxEncodes, 2048: 2, 4096: 5, 6144: 6, 24576: 6, 1024: 2} {
		for _, pascal := range []bool{false, true} {
			if got := nvidiaEncodesFor(mem, false, pascal); got != want {
				t.Errorf("%d MiB: %d, want %d", mem, got, want)
			}
		}
	}
	// With 0093 to 0097 (README, 2026-12-05): eight on the 4 GB RTX 3050 and
	// the 8 GB GTX 1080 (2026-12-06); before Pascal, six at most still.
	for _, c := range []struct {
		mem    int
		pascal bool
		want   int
	}{{0, true, nvidiaMaxEncodes}, {4096, true, 8}, {4096, false, 6}, {3072, true, 5}, {8192, true, 8}, {8192, false, 6}, {2048, true, 3}} {
		if got := nvidiaEncodesFor(c.mem, true, c.pascal); got != c.want {
			t.Errorf("lean, %d MiB, pascal %v: %d, want %d", c.mem, c.pascal, got, c.want)
		}
	}
}

// Pascal's one NVDEC bounds the playbacks; other cards, their places.
func TestNvidiaPlaybacksFor(t *testing.T) {
	for _, c := range []struct {
		cc   float64
		want int
	}{{0, 0}, {5.2, 0}, {6.1, 11}, {6.0, 11}, {7.5, 0}, {8.6, 0}} {
		if got := nvidiaPlaybacksFor(c.cc); got != c.want {
			t.Errorf("compute %v: %d, want %d", c.cc, got, c.want)
		}
	}
}

// Pascal with all eight NVENC sessions as places: six decoded on the card,
// two on the processor with hybrid on; otherwise none such.
func TestNvidiaDecodePlacesFor(t *testing.T) {
	for _, c := range []struct {
		cc      float64
		encodes int
		want    int
	}{{6.1, 8, 6}, {6.1, 6, 0}, {8.6, 8, 0}, {0, 8, 0}} {
		if got := nvidiaDecodePlacesFor(c.cc, c.encodes); got != c.want {
			t.Errorf("compute %v, %d places: %d, want %d", c.cc, c.encodes, got, c.want)
		}
	}
}

// A driver older than 570 refuses the encoders of the 13.0 API: the server
// takes those built on the 11.1 one (patch 0100), with the same settings.
func TestNvidiaCodecOnTheOldAPI(t *testing.T) {
	for _, c := range []struct {
		e        transcoding.VideoEncode
		now, old string
	}{
		{transcoding.VideoEncode{Bitrate: 4e6}, "-c:v h264_nvenc ", "-c:v h264_nvenc11 "},
		{transcoding.VideoEncode{Bitrate: 4e6, HEVC: true}, "-c:v hevc_nvenc ", "-c:v hevc_nvenc11 "},
		{transcoding.VideoEncode{Bitrate: 4e6, KeepHDR: true}, "-c:v hevc_nvenc ", "-c:v hevc_nvenc11 "},
	} {
		now := strings.Join(nvidiaCodec(c.e), " ") + " "
		c.e.NVENC11 = true
		old := strings.Join(nvidiaCodec(c.e), " ") + " "
		if !strings.Contains(now, c.now) || !strings.Contains(old, c.old) || strings.Replace(old, c.old, c.now, 1) != now {
			t.Errorf("%+v:\n%s\n%s", c.e, now, old)
		}
	}
}
