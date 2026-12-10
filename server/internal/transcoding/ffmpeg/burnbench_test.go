package ffmpeg

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// The cost of a bitmap subtitle drawn into the picture, on this machine's
// first chain, as the server runs it: the first segment, the whole clip ready
// (a 30 s clip: « 30 s prêtes »), and the processor time of the engine. A
// measurement, not a check:
//
//	go test -c -o burn.test ./internal/transcoding/ffmpeg
//	BURN_FFMPEG=… BURN_CLIPS="heart.mkv:2:hdr parfaits.mkv:2" [BURN_HEIGHT=1080] ./burn.test -test.run TestBurnBench -test.v
//
// Each clip is file:subtitle stream[:hdr]; hdr maps the tones as playback does.
func TestBurnBench(t *testing.T) {
	clips := strings.Fields(os.Getenv("BURN_CLIPS"))
	if len(clips) == 0 {
		t.Skip("BURN_CLIPS not set")
	}
	ff := os.Getenv("BURN_FFMPEG")
	height := 1080
	if h, err := strconv.Atoi(os.Getenv("BURN_HEIGHT")); err == nil && h > 0 {
		height = h
	}
	passes := 3
	if n, err := strconv.Atoi(os.Getenv("BURN_PASSES")); err == nil && n > 0 {
		passes = n
	}
	m, err := transcoding.NewManager(Engine{Path: ff}, transcoding.Options{Dir: filepath.Join(t.TempDir(), "t")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	hw := Engine{Path: ff}.Hardware(context.Background())
	fmt.Printf("CHAIN %q overlay_card=%v tones_cuda=%v\n", hw.Name, hw.OverlayCard, hw.ToneFilterCUDA)
	for _, c := range clips {
		parts := strings.Split(c, ":")
		sub, _ := strconv.Atoi(parts[1])
		hdr := len(parts) > 2 && parts[2] == "hdr"
		for pass := 0; pass <= passes; pass++ { // the first one, cold, is not counted
			enc := transcoding.VideoEncode{Width: height * 16 / 9, Height: height, Bitrate: 12_000_000, HWDecode: hw.Name != "", BurnSubtitle: &sub}
			if hdr {
				enc.ToneMap, enc.SoftToneMap, enc.ToneFilter, enc.ToneDynamic, enc.TonePeakNits = true, true, true, true, 1000
			}
			sid := id.New()
			before := childCPU()
			begin := time.Now()
			if err := m.Start(context.Background(), sid, transcoding.Spec{Root: filepath.Dir(parts[0]), RelPath: filepath.Base(parts[0]),
				VideoIndex: 0, VideoCodec: "", AudioIndex: -1, Encode: &enc}); err != nil {
				t.Fatal(err)
			}
			first := time.Since(begin)
			for {
				if in, ok := m.Info(sid); ok && in.Ended {
					if in.Failed {
						t.Fatalf("%s: failed", c)
					}
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			whole := time.Since(begin)
			cpu := childCPU() - before
			m.Stop(sid)
			if pass > 0 {
				fmt.Printf("BURN %s pass %d: first segment %.2f s, all ready %.2f s, processor %.1f s\n",
					filepath.Base(parts[0]), pass, first.Seconds(), whole.Seconds(), cpu.Seconds())
			}
		}
	}
}
