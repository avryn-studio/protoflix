package ffmpeg

import (
	"slices"
	"strconv"

	"protoflix/server/internal/transcoding"
)

// Hybrid conversions on a VAAPI card (transcoding.VideoEncode.Hybrid): the
// card's video engine both decodes and encodes, and on an Intel N100 decoding
// 4K HEVC is half its time; once it holds all it can, the next conversion is
// decoded on the processor and its picture uploaded (hwupload), the rest of
// the card's chain unchanged: scaling, tones, encoder. The stream is the same
// to the bit as the card's own decoding gives (2026-11-30,
// engine/ffmpeg/README.md, « N100 : décoder sur le processeur quand la carte
// est pleine »).

// hybridUpload: the decoded picture to the card, in 10 bits when it has them
// (the negotiation takes the format that loses nothing).
const hybridUpload = "format=nv12|p010le,hwupload"

// hybridCard: for a hybrid conversion on a VAAPI card, the encode as the
// card's own decoder would have run it, and whether its chain takes an
// uploaded picture. The chains that decode through Vulkan (AMD's tones) do
// not: those, and every other case, keep the processor's filters before the
// encoder.
func hybridCard(e transcoding.VideoEncode) (transcoding.VideoEncode, bool) {
	if !e.Hybrid || e.HWDecode {
		return e, false
	}
	if e.Hardware == hardwareNVIDIA {
		// The same on a Nvidia card: its chain on CUDA frames (scale_cuda, the
		// tones, NVENC) after the upload. The processor then only decodes, where
		// it scaled and mapped the 4K picture too. On the GTX 1080, whose one
		// NVDEC is full first, this is what adds viewers (engine/ffmpeg/README.md,
		// « Windows : la GTX 1080 face à la RTX 3050 », 2026-12-06).
		g := e
		g.HWDecode, g.Hybrid = true, false
		if !nvidiaGPUFrames(g) {
			return e, false
		}
		return g, true
	}
	if _, ok := vaapiDevice(e.Hardware); !ok {
		return e, false
	}
	g := e
	g.HWDecode, g.Hybrid = true, false
	if vulkanCardTones(g) || !(vaapiGPUFrames(g) || vulkanVAAPITones(g)) {
		return e, false
	}
	return g, true
}

// hybridEncodeArgs: the card's chain with the upload before it.
func hybridEncodeArgs(g transcoding.VideoEncode) []string {
	a := encodeArgs(g)
	a[1] = hybridUpload + "," + a[1] // after "-vf"
	return a
}

// hybridDecoderArgs: the card's devices without its decoder (its -hwaccel
// options come last), and the processor's decoder with the threads of a
// conversion on the processor.
func hybridDecoderArgs(g transcoding.VideoEncode) []string {
	if g.Hardware == hardwareNVIDIA {
		return []string{"-init_hw_device", "cuda=cu", "-filter_hw_device", "cu", "-threads", strconv.Itoa(decodeThreads())}
	}
	a := vaapiDecoderArgs(g)
	if i := slices.Index(a, "-hwaccel"); i >= 0 {
		a = a[:i:i]
	}
	return append(a, "-threads", strconv.Itoa(decodeThreads()))
}
