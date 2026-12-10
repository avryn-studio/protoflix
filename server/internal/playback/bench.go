package playback

import (
	"fmt"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/transcoding"
)

// BenchPlan is the conversion the quick bench times for a source on a chain
// (transcoding.BenchPlanner, ADR 0062 § 4): the plan a browser's playback
// makes, so that the bench measures the chain exactly as viewers use it.
// The 4K HDR10 film to 1080p, its tones mapped; the 1080p H.264 one held to
// 6 Mb/s by its client, so converted at 1080p to a lower bitrate.
func BenchPlan(hw transcoding.Hardware, src transcoding.BenchSource, root, rel string) (transcoding.Spec, bool) {
	v := ma.Stream{Index: 0, Kind: ma.Video, Codec: src.Codec, Profile: src.Profile, PixFmt: src.PixFmt, Width: src.Width, Height: src.Height,
		BitDepth: src.BitDepth, BitRate: src.BitRate, FrameRate: fmt.Sprintf("%g/1", src.FPS)}
	if src.HDR10 {
		v.HDR, v.ColorTransfer, v.HDRPeakNits = ma.HDR10, "smpte2084", 1000
	}
	in := Input{Container: "matroska", Streams: []ma.Stream{v}, CanConvert: true, CanEncodeVideo: true, Hardware: hw, AllowExperimental: true,
		Client: ClientCaps{Profile: "web-chromium@1"}, MaxHeight: 1080, MaxHeightSource: "quality"}
	if !src.HDR10 {
		in.Client.MaxBitrate = 6e6
	}
	p := Decide(in)
	if !p.Executable() || videoTranscode(p) == nil {
		return transcoding.Spec{}, false
	}
	s := specOf(p, root, rel, 0)
	return s, s.Encode != nil
}

var _ transcoding.BenchPlanner = BenchPlan
