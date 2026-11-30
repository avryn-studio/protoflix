package ffmpeg

import "protoflix/server/internal/transcoding"

// decoderThreadType: HEVC with WPP (entropy_coding_sync, found at analysis)
// is decoded by rows of one picture ("-thread_type slice") rather than by
// whole pictures, with as many threads: they share one picture in cache.
// The server's chain to x264, 30 s of 4K HDR10 (engine/ffmpeg/README.md,
// "Les fils du décodeur", 2026-11-30): on a Ryzen 5 5600H (6 threads) 6 to 7 %
// faster with 11 to 12 % less processor, the first segment 10 to 17 % sooner;
// on an N100 (2 threads) as fast (+1 to +3 %) for as much processor, the
// first segment 3 to 8 % sooner. Without WPP, rows of a picture cannot be
// shared out and FFmpeg would decode on one thread (L'Odyssée HDR10: +82 %):
// such a stream keeps whole pictures. Below 4 decoder threads (the N100, an
// old i5) the chain's throughput comes first: those machines convert 4K at or
// under real time, and rows there cost 1 to 3 % of it for an earlier first
// segment. They keep whole pictures too.
func decoderThreadType(e *transcoding.VideoEncode) []string {
	if e != nil && e.SliceThreads && decodeThreads() >= 4 {
		return []string{"-thread_type", "slice"}
	}
	return nil
}
