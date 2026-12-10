package ffmpeg

import (
	"sync"
	"sync/atomic"

	"protoflix/server/internal/platform/mediaexec"
	"protoflix/server/internal/transcoding"
)

// running counts the conversions under way (Start), paused ones included.
var running atomic.Int32

// fastCPUs: the processors without the slowest cores (mediaexec.FastCPUs).
var fastCPUs = mediaexec.FastCPUs

// claimCPUs: where a run about to start goes, and what to call once it has
// ended. A run whose picture the processor does not make (soundOnly), started
// while nothing else runs, is kept off the slowest cores where they are at
// most half as fast as the fastest. On the Pixel 6 (A76 and X1, 4-7), the
// same output bit for bit (engine/ffmpeg/README.md, 2026-11-30):
//   - 30 s of 5.1 to AAC, the picture copied: 10 to 28 % less time, 25 to
//     40 % less processor; at playback pace, 18 % less, no warmer. Our FFmpeg
//     keeps the AAC encoder's helpers there (patch 0032), this its own thread;
//   - 4K to 1080p on the MFC and the G2D: as fast, 6 to 16 % less processor,
//     no warmer, three at once included.
//
// Not a picture made by the processor: x264 on those four cores used 35 % less
// processor time but ran 3 °C warmer at playback pace, and two conversions held
// there fell behind real time. A run that started alone keeps its cores.
func claimCPUs(spec transcoding.Spec) ([]int, func()) {
	alone := running.Add(1) == 1
	var once sync.Once
	release := func() { once.Do(func() { running.Add(-1) }) }
	if !alone || !soundOnly(spec) {
		return nil, release
	}
	return fastCPUs(), release
}

// soundOnly: the processor carries no more than the sound of this run, the
// picture being copied, absent, or decoded, scaled and encoded by the hardware.
func soundOnly(spec transcoding.Spec) bool {
	e := spec.Encode
	return e == nil || (e.Hardware != "" && e.HWDecode && !e.SoftToneMap && !e.Deinterlace && (e.BurnSubtitle == nil || cardBurn(*e)))
}
