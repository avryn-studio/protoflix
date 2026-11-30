package playback

import (
	"math"
	"strconv"
	"strings"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/transcoding"
)

// softwareSpeed forecasts a conversion done all on the processor, in times
// real time: decoding the source, bringing it down to w×h, its tones when
// tone (ProtoFlix's filter), then encoding, one after the other on the same
// cores. A step not timed counts for nothing. 0: not known (the processor was
// not timed, or not on that codec). A small old server decodes 4K HEVC at
// hardly real time: whatever the output, it cannot keep up
// (engine/ffmpeg/README.md, the small old server). faster: with that one of
// x264's faster settings (transcoding.VideoEncode.Faster).
func softwareSpeed(hw transcoding.Hardware, v ma.Stream, w, h int, tone bool, faster int) float64 {
	dec := hw.SoftwareDecode[v.Codec]
	if d := hw.SoftwareDecode[v.Codec+"8"]; d > 0 && v.BitDepth == 8 {
		dec = d // 8-bit HEVC, timed apart
	}
	enc := hw.SoftwareEncode
	if faster > 0 && faster <= len(hw.SoftwareEncodeFaster) {
		enc = hw.SoftwareEncodeFaster[faster-1]
	}
	if dec <= 0 || enc <= 0 || v.Width <= 0 || v.Height <= 0 || w <= 0 || h <= 0 {
		return 0
	}
	src, out := float64(v.Width*v.Height), float64(w*h)
	perFrame := src/dec + out/enc
	if hw.SoftwareScale > 0 && out < src {
		perFrame += src / hw.SoftwareScale
	}
	if tone && hw.SoftwareTone > 0 {
		perFrame += out / hw.SoftwareTone
	}
	return 1 / (frameRate(v.FrameRate) * perFrame)
}

// fastBelow: under this forecast speed, x264 takes a faster setting. Above 1,
// as the forecast may be off by a tenth either way.
const fastBelow = 1.1

// frameRate reads FFmpeg's rational ("24000/1001"); 24 when unknown.
func frameRate(r string) float64 {
	if f := knownFrameRate(r); f > 0 {
		return f
	}
	return 24
}

// knownFrameRate reads FFmpeg's rational; 0 when unknown.
func knownFrameRate(r string) float64 {
	n, d, ok := strings.Cut(r, "/")
	num, err := strconv.ParseFloat(n, 64)
	if err != nil || num <= 0 {
		return 0
	}
	if ok {
		den, err := strconv.ParseFloat(d, 64)
		if err != nil || den <= 0 {
			return 0
		}
		num /= den
	}
	if num > 120 || math.IsNaN(num) {
		return 0
	}
	return num
}
