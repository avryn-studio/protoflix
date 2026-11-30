package ffmpeg

import (
	"strconv"

	"protoflix/server/internal/transcoding"
)

// QSV, Intel's own driving of the card's encoder (oneVPL, libvpl in this
// FFmpeg, Intel's runtime beside it). The decoder, the scaling and the tones
// stay VAAPI's (and Vulkan's): only the encoding changes, after hwmap. On an
// Intel N100, one conversion alone is as fast (4K HDR10 to 1080p, 6.43x
// against 6.49x; SDR 7.94x against 7.28x), but several are 6 to 9 % faster
// each: 7 at 1.06x real time against 1.00x with h264_vaapi (2026-11-28,
// engine/ffmpeg/README.md).

// qsvEncode: this conversion encodes through QSV, its picture on the card
// to the end (H.264 only: HEVC and HDR kept stay VAAPI's).
func qsvEncode(e transcoding.VideoEncode) bool {
	return e.QSV && !e.HEVC && !e.KeepHDR && (vaapiGPUFrames(e) || vulkanVAAPITones(e))
}

// qsvFilters: VAAPI's surfaces handed to QSV's encoder. hwmap derives QSV's
// device from VAAPI's itself: a device named beside it (-init_hw_device
// qsv=qs@va) was a second session, never used, opened before the first
// picture (Intel N100, 2026-11-30, engine/ffmpeg/README.md, « N100 : la
// chaîne Intel sur la carte, profilée »).
var qsvFilters = []string{"hwmap=derive_device=qsv", "format=qsv"}

// qsvFiltersFor: the same, after the chain of e. After our Vulkan filter
// (vaapi_out), the link between the two hwmap must be told VAAPI's, or it
// stays Vulkan's ("Unsupported formats for hwmap: from vulkan (vaapi) to
// qsv", Intel N100, 2026-11-28). The scale_vaapi=format=nv12 put there before
// did only that: same size, same format, it passes the surfaces through
// untouched (no copy; the same stream to the bit, 2026-11-30).
func qsvFiltersFor(e transcoding.VideoEncode) []string {
	if vulkanVAAPITones(e) && e.CardTonesVAAPIDirect {
		return append([]string{"format=vaapi"}, qsvFilters...)
	}
	return qsvFilters
}

func qsvCodec(e transcoding.VideoEncode) []string {
	// A maximum rate above the rate: QSV makes it VBR (equal, it would be
	// CBR), as Jellyfin does. forced_idr: each forced frame is an IDR, so
	// each segment starts on one. async_depth 2 (FFmpeg's default 4): the same
	// stream to the bit, each packet out two pictures sooner, and fewer of
	// the runtime's buffers; on an Intel N100, the first segment 29 ms sooner
	// on Forrest, 4 to 11 MB less of the card's memory (2026-11-30).
	rate := strconv.FormatInt(e.Bitrate, 10)
	codec := []string{"-c:v", "h264_qsv", "-profile:v", "high", "-preset", "veryfast"}
	if e.LowPower {
		codec = append(codec, "-low_power", "1")
	}
	return append(codec, "-b:v", rate, "-maxrate", strconv.FormatInt(e.Bitrate+1, 10),
		"-bufsize", strconv.FormatInt(e.Bitrate*2, 10), "-async_depth", "2", "-forced_idr", "1", "-force_key_frames", keyFrames)
}
