package ffmpeg

// The bench kit (engine/ffmpeg/bench/kit): on a machine other than ours, the
// conversion this server would choose there, for each clip and height, timed
// to the end. Skipped unless BANC_CLIPS is set. The kit's script builds it:
//
//   go test -c -o banc.test ./internal/transcoding/ffmpeg
//   BANC_CLIPS=dir BANC_FFMPEG=… BANC_FFPROBE=… [BANC_CPU=1] [BANC_HEIGHTS="1080 720"] ./banc.test -test.run TestBanc -test.v
//
// BANC_CPU=1 keeps the processor's chain even where a card is found, as on a
// server without one. Each line: clip, height, wall time, multiple of real
// time, the chain (encoder, card decoding, tone filter) and any reason the
// server gave.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/mediaanalysis/ffprobe"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
)

func TestBanc(t *testing.T) {
	clips := os.Getenv("BANC_CLIPS")
	if clips == "" {
		t.Skip("BANC_CLIPS not set")
	}
	ctx := context.Background()
	e := Engine{Path: os.Getenv("BANC_FFMPEG")}
	prober := ffprobe.New(ctx, os.Getenv("BANC_FFPROBE"))
	root, err := storage.OpenRoot(clips)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	hw := e.Hardware(ctx)
	if os.Getenv("BANC_CPU") == "1" && hw.Name != "" {
		hw = e.softwareOnly(ctx, hw)
	}
	fmt.Printf("DETECTION %.1f s: card=%q encoder=%q tone_filter=%v vulkan_tones=%v max_height=%d sw_encode=%.0f\n",
		time.Since(start).Seconds(), hw.Name, hw.Encoder, hw.ToneFilter, hw.ToneFilterVulkan, hw.MaxHeight, hw.SoftwareEncode)
	fmt.Printf("DETECTION Intel: drivers=%q low_power=%v/%v qsv=%v vulkan_vaapi=%v direct=%v deinterlace=%v max_encodes=%d\n",
		hw.VADrivers, hw.LowPower, hw.LowPowerHEVC, hw.EncoderQSV, hw.ToneFilterVulkanVAAPI, hw.ToneFilterVulkanVAAPIDirect, hw.DeinterlaceCard, hw.MaxEncodes)
	heights := strings.Fields(os.Getenv("BANC_HEIGHTS"))
	if len(heights) == 0 {
		heights = []string{"1080", "720"}
	}
	names, _ := filepath.Glob(filepath.Join(clips, "*.mkv"))
	slices.Sort(names)
	for _, name := range names {
		rel := filepath.Base(name)
		if only := os.Getenv("BANC_ONLY"); only != "" && !strings.Contains(rel, only) {
			continue
		}
		a, err := prober.Probe(ctx, root, rel)
		if err != nil {
			t.Errorf("%s: %v", rel, err)
			continue
		}
		for _, hs := range heights {
			h, _ := strconv.Atoi(hs)
			plan := playback.Decide(playback.Input{Container: a.Container, BitRate: a.BitRate, Streams: a.Streams,
				Client: playback.ClientCaps{Profile: "web-chromium@1"}, MaxHeight: h, MaxHeightSource: "quality",
				AllowExperimental: true, CanConvert: true, CanEncodeVideo: true, Hardware: hw})
			spec := bancSpec(plan, clips, rel)
			if spec.Encode == nil {
				fmt.Printf("RESULT %-24s %4dp  picture not converted (%s) %s\n", rel, h, plan.Mode, reasons(plan))
				continue
			}
			enc := *spec.Encode
			enc.Hardware = hw.Name
			enc.ZScale = hw.SoftToneMap
			enc.CardTones = hw.ToneFilterCUDA || hw.ToneFilterVulkan || hw.ToneFilterVulkanVAAPI
			enc.CardTonesVAAPI = hw.ToneFilterVulkanVAAPI && !hw.ToneFilterVulkan
			enc.CardTonesVAAPIDirect = enc.CardTonesVAAPI && hw.ToneFilterVulkanVAAPIDirect
			enc.LowPower, enc.LowPowerHEVC = hw.LowPower, hw.LowPowerHEVC
			enc.CardDeinterlace = hw.DeinterlaceCard
			enc.QSV = hw.EncoderQSV
			enc.CardTonesDoVi = hw.CardToneDoVi
			if hw.HEVCHeight16 && (enc.HEVC || enc.KeepHDR) {
				enc.Height -= enc.Height % 16
			}
			spec.Encode = &enc
			before := withoutReadRate(prefix(spec))
			before = dropOption(dropOption(before, "-progress"), "-stats_period")
			var after []string
			for _, x := range Args(spec) {
				if x == "-f" {
					break // up to the HLS muxer: the same work, written nowhere
				}
				after = append(after, x)
			}
			if usesToneTable(enc) {
				t.Fatalf("%s: this FFmpeg has no tone filter (the kit carries ProtoFlix's)", rel)
			}
			args := append(append(append(before, "-i", name), after...), "-f", "null", "-")
			chain := fmt.Sprintf("encoder=%s card_decode=%v tones=%s", encoderOf(after), enc.HWDecode, tonesOf(after))
			if os.Getenv("BANC_ARGS") == "1" {
				fmt.Printf("ARGS %s\n", strings.Join(args, " "))
			}
			secs := a.Duration.Seconds()
			if par := strings.Fields(os.Getenv("BANC_PARALLEL")); len(par) > 0 {
				// Several viewers at once: the same conversion n times together,
				// until the slowest falls under real time.
				for _, ps := range par {
					n, _ := strconv.Atoi(ps)
					time.Sleep(10 * time.Second)
					ds, err := runTogether(ctx, e.Path, args, n)
					if err != "" {
						fmt.Printf("PARALLEL %-24s %4dp  n=%d FAILED %s | %s\n", rel, h, n, err, chain)
						break
					}
					slowest := slices.Max(ds)
					fmt.Printf("PARALLEL %-24s %4dp  n=%-2d slowest %5.2fx  each %s  %s\n", rel, h, n, secs/slowest.Seconds(), speeds(secs, ds), chain)
					if secs/slowest.Seconds() < 1 {
						break
					}
				}
				continue
			}
			runs, _ := strconv.Atoi(os.Getenv("BANC_RUNS"))
			for i := 0; i < max(runs, 1); i++ {
				time.Sleep(5 * time.Second) // the last run's heat
				ds, err := runTogether(ctx, e.Path, args, 1)
				if err != "" {
					fmt.Printf("RESULT %-24s %4dp  FAILED %s | %s\n", rel, h, err, chain)
					break
				}
				fmt.Printf("RESULT %-24s %4dp  %6.1f s  %5.2fx  %s %s\n", rel, h, ds[0].Seconds(), secs/ds[0].Seconds(), chain, reasons(plan))
			}
		}
	}
}

// softwareOnly: the processor's chain, as Hardware gives it without a card.
func (e Engine) softwareOnly(ctx context.Context, hw transcoding.Hardware) transcoding.Hardware {
	sw := transcoding.Hardware{SoftToneMap: hw.SoftToneMap, ToneTable: hw.ToneTable, ToneFilter: hw.ToneFilter,
		ToneFilterHLG: hw.ToneFilterHLG, ToneFilterDynamic: hw.ToneFilterDynamic, ToneFilterDoVi: hw.ToneFilterDoVi}
	var fps1080 float64
	sw.MaxHeight, fps1080 = e.softwareMaxHeight(ctx)
	sw.SoftwareEncode = fps1080 * 1920 * 1080 * encodeFilmFactor
	if fps1080 > 0 {
		for i := range sw.SoftwareEncodeFaster {
			sw.SoftwareEncodeFaster[i] = e.encodeRate(ctx, i+1) * 1920 * 1080 * encodeFilmFactor
		}
	}
	sw.SoftwareDecode = e.softwareDecode(ctx)
	sw.SoftwareScale, sw.SoftwareTone = e.softwareFilters(ctx, hw.ToneFilterDynamic)
	return sw
}

// runTogether starts n copies of one conversion at once and gives each one's
// time, or the first failure.
func runTogether(ctx context.Context, path string, args []string, n int) ([]time.Duration, string) {
	ds := make([]time.Duration, n)
	errs := make([]string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmd := exec.CommandContext(ctx, path, args...)
			cmd.Env = environment() // the drivers' variables, as playback gives them
			var stderr strings.Builder
			cmd.Stderr = &stderr
			s := time.Now()
			if err := cmd.Run(); err != nil {
				errs[i] = firstLine([]byte(stderr.String() + err.Error()))
			}
			ds[i] = time.Since(s)
		}()
	}
	wg.Wait()
	for _, e := range errs {
		if e != "" {
			return nil, e
		}
	}
	return ds, ""
}

func speeds(secs float64, ds []time.Duration) string {
	var s []string
	for _, d := range ds {
		s = append(s, strconv.FormatFloat(secs/d.Seconds(), 'f', 2, 64))
	}
	return strings.Join(s, " ")
}

func dropOption(a []string, opt string) []string {
	if i := slices.Index(a, opt); i >= 0 && i+1 < len(a) {
		return slices.Delete(slices.Clone(a), i, i+2)
	}
	return a
}

func encoderOf(a []string) string {
	if i := slices.Index(a, "-c:v"); i >= 0 && i+1 < len(a) {
		return a[i+1]
	}
	return "?"
}

func tonesOf(a []string) string {
	for _, x := range a {
		for _, f := range []string{"tonemap_protoflix_vulkan", "tonemap_protoflix_cuda", "tonemap_protoflix", "tonemap_vaapi", "lut3d", "tonemap"} {
			if strings.Contains(x, f) {
				return f
			}
		}
	}
	return "none"
}

func reasons(p playback.Plan) string {
	var r []string
	for _, x := range p.Reasons {
		r = append(r, x.Code)
	}
	if len(r) == 0 {
		return ""
	}
	return "reasons=" + strings.Join(r, ",")
}

// bancSpec is playback's specOf (session.go), which is not exported: keep the
// two alike.
func bancSpec(p playback.Plan, root, rel string) transcoding.Spec {
	spec := transcoding.Spec{Root: root, RelPath: rel, VideoIndex: -1, AudioIndex: -1}
	for _, t := range p.Tracks {
		switch t.Kind {
		case "video":
			spec.VideoIndex, spec.VideoCodec = t.Stream, t.Codec
			if t.Action == "transcode" {
				spec.Encode = &transcoding.VideoEncode{Width: t.OutWidth, Height: t.OutHeight, Bitrate: t.OutBitrate, Deinterlace: t.Deinterlace,
					ToneMap: t.ToneMap, HWDecode: t.HWDecode, SoftToneMap: t.ToneMapSoftware, TonePeakNits: t.TonePeakNits, KeepHDR: t.KeepHDR, HEVC: t.HEVC,
					ToneFilter: t.ToneFilter, ToneHLG: t.ToneHLG, ToneDynamic: t.ToneDynamic,
					ToneDoVi: t.ToneDoVi, Faster: t.FasterEncode, SourceWidth: t.InWidth, SourceHeight: t.InHeight, SliceThreads: t.SliceThreads}
			}
		case "audio":
			spec.AudioIndex, spec.AudioCopy, spec.AudioChannels, spec.AudioDownmix = t.Stream, t.Action == "copy", t.OutChannels, t.Downmix
			spec.AudioBitrate = t.OutBitrate
		}
	}
	return spec
}
