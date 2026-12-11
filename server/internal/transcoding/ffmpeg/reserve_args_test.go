package ffmpeg

// The command this server would give each chain for a seek, for measuring a
// reserve outside it (engine/ffmpeg/bench). Skipped unless RESERVE_ARGS_CLIP
// is set: RESERVE_ARGS_CLIP=dir/file.mkv RESERVE_FFMPEG=… RESERVE_FFPROBE=…
// ./reserve.test -test.run TestReserveArgs -test.v; prints "ARGS <chain> <args…>",
// the arguments NUL-free, separated by tabs, the input as {IN}, without output.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/mediaanalysis/ffprobe"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/storage"
)

func TestReserveArgs(t *testing.T) {
	clip := os.Getenv("RESERVE_ARGS_CLIP")
	if clip == "" {
		t.Skip("RESERVE_ARGS_CLIP not set")
	}
	ctx := context.Background()
	e := Engine{Path: os.Getenv("RESERVE_FFMPEG")}
	root, err := storage.OpenRoot(filepath.Dir(clip))
	if err != nil {
		t.Fatal(err)
	}
	a, err := ffprobe.New(ctx, os.Getenv("RESERVE_FFPROBE")).Probe(ctx, root, filepath.Base(clip))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range e.Chains(ctx) {
		hw := c.Hardware
		plan := playback.Decide(playback.Input{Container: a.Container, BitRate: a.BitRate, Streams: a.Streams,
			Client: playback.ClientCaps{Profile: "web-chromium@1"}, MaxHeight: 1080, MaxHeightSource: "quality",
			AllowExperimental: true, CanConvert: true, CanEncodeVideo: true, Hardware: hw})
		spec := bancSpec(plan, filepath.Dir(clip), filepath.Base(clip))
		if spec.Encode == nil {
			continue
		}
		enc := *spec.Encode
		enc.Hardware = hw.Name
		enc.CardTones = hw.ToneFilterCUDA || hw.ToneFilterVulkan || hw.ToneFilterVulkanVAAPI
		enc.CardTonesVAAPI = hw.ToneFilterVulkanVAAPI && !hw.ToneFilterVulkan
		enc.CardTonesVAAPIDirect = enc.CardTonesVAAPI && hw.ToneFilterVulkanVAAPIDirect
		enc.LowPower, enc.LowPowerHEVC = hw.LowPower, hw.LowPowerHEVC
		enc.CardTonesDoVi = hw.CardToneDoVi
		spec.Encode = &enc
		spec.AudioIndex = -1 // the picture's chain alone
		before := dropOption(dropOption(withoutReadRate(prefix(spec)), "-progress"), "-stats_period")
		var after []string
		for _, x := range Args(spec) {
			if x == "-f" {
				break
			}
			after = append(after, x)
		}
		args := append(append(before, "{IN}"), after...)
		fmt.Printf("ARGS %s\t%s\n", c.Label, strings.Join(args, "\t"))
	}
}
