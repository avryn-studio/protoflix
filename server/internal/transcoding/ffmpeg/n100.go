package ffmpeg

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"protoflix/server/internal/transcoding"
)

// On an Intel N100 the limit is the video engine, its only one (vcs0): it
// decodes and encodes, and at the number of viewers the N100 holds it is busy
// 97 to 98 %, the render engine at 75 % only. Its time per viewer does not
// change from 1 to 7 at once, so the viewers it holds follow the film: 30 s of
// Forrest (3840×1604, HDR10) take it 3.69-3.80 s, Interstellar (3840×2160,
// HDR10) 5.14-5.29 s, Heart (3840×1600, 8-bit SDR) 3.53-3.56 s, each to 1080p,
// at 23.976 pictures a second; it held 7, 5 and 8 of them in real time, where
// a fixed count allowed 5 (engine/ffmpeg/README.md, "N100 : la chaîne Intel
// sur la carte, profilée", 2026-11-30).
//
// So a conversion's share of the card is its video-engine time: the decoder's
// by the source's pixels (half of it on 4K HEVC), the encoder's by the
// output's. Fitted on those three, rounded up:
//   - n100Decode10: Interstellar decoded alone, 2.74-2.78 s for 30 s of
//     8.29 Mpx pictures, 0.466 ms per megapixel (Forrest 0.43);
//   - n100Decode8: Heart decoded alone, 1.79-1.80 s, 0.408 ms;
//   - n100Encode: the whole chain less the decoder, per megapixel out: Forrest
//     1.74, Interstellar 1.71, Heart 1.60 ms; 1.72.
//
// The model gives 3.97 s for 30 s of Forrest, 5.35 of Interstellar and 3.70 of
// Heart, 1 to 4 % above what was measured. n100Budget is eight of Heart's
// (29.6 s for 30 s, measured 28.4 and holding 1.04×): seven Forrest (27.8, an
// eighth 31.8 ran at 0.96×), five Interstellar (26.7, a sixth 32.1 fell
// behind), eight Heart.
const (
	n100Decode10 = 0.466 // ms of the video engine per source megapixel, 10 bits
	n100Decode8  = 0.408 // the same, 8 bits
	n100Encode   = 1.72  // per output megapixel, QSV's low-power encoder
	// VAAPI's low-power encoder drives the same block 5 to 7 % slower than
	// QSV (2026-11-28): its share counted 7 % higher.
	n100EncodeVAAPI = n100Encode * 1.07
	// n100EncodeHEVC10: VAAPI's HEVC Main 10 encoder after the tones in
	// 10 bits (SDR10, CardTonesP010). 30 s of Forrest to 1080p took the video
	// engine 4.23 s against 3.68 with QSV's H.264, 0.50 ms more per output
	// megapixel; it held 6 in real time (1.13×), a seventh fell behind
	// (0.966×), where H.264 holds 7 (README, "N100, matin", 2026-12-11).
	n100EncodeHEVC10 = n100Encode + 0.50
	// n100Budget: the video engine's seconds per second of film that still
	// hold real time (29.7 for 30).
	n100Budget = 0.99
	// n100MaxEncodes: the most viewers measured in real time on the card
	// (Heart, 8); the share then decides below it.
	n100MaxEncodes = 8
)

// alderLakeN: the PCI devices of Intel's Alder Lake-N and Twin Lake graphics
// (N50, N95, N97, N100, N150, N200, N250, i3-N300, i3-N305; Linux's
// INTEL_ADLN_IDS): one video engine, the N100's. The faster ones clock it
// higher: the N100's figures are on their safe side.
var alderLakeN = []string{"0x46d0", "0x46d1", "0x46d2", "0x46d3", "0x46d4"}

// drmDevice reads a render node's PCI device ("0x46d1"), "" if unknown.
var drmDevice = func(dev string) string {
	b, err := os.ReadFile(filepath.Join("/sys/class/drm", filepath.Base(dev), "device", "device"))
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(string(b)))
}

// isAlderLakeN: the render node is such an Intel card.
func isAlderLakeN(dev string) bool {
	return drmVendor(dev) == "0x8086" && slices.Contains(alderLakeN, drmDevice(dev))
}

// n100Cost: a conversion's share of the N100's video engine
// (Hardware.EncodeCost), QSV's encoder or VAAPI's. What was not
// measured (another source codec, HEVC out other than Main 10 after the
// card's tones, HDR kept, interlaced, subtitles
// drawn, tones not on the card through Vulkan, hybrid, a source not
// described) counts at least a fifth, as the fixed count of five did: it never
// gets more than before.
func n100Cost(s transcoding.Spec) float64 {
	e := s.Encode
	if e == nil {
		return 0
	}
	w, h, fps, depth := e.SourceWidth, e.SourceHeight, e.SourceFrameRate, e.SourceBitDepth
	// HEVC out measured only as Main 10 after the card's tones in 10 bits.
	hevc10 := e.HEVC && e.SDR10 && e.CardTonesP010 && e.ToneMap
	measured := w > 0 && h > 0 && fps > 0 && depth > 0 && s.VideoCodec == "hevc" && e.HWDecode &&
		(!e.HEVC || hevc10) && !e.KeepHDR && !e.Deinterlace && e.BurnSubtitle == nil && (!e.ToneMap || vulkanVAAPITones(*e))
	if w <= 0 || h <= 0 {
		w, h = 3840, 2160
	}
	if fps <= 0 {
		fps = 30
	}
	src := float64(w) * float64(h) / 1e6
	out := float64(max(e.Width, 1)) * float64(max(e.Height, 1)) / 1e6
	dec := n100Decode10
	if depth > 0 && depth <= 8 {
		dec = n100Decode8
	}
	enc := n100EncodeVAAPI
	switch {
	case hevc10:
		enc = n100EncodeHEVC10
	case e.QSV:
		enc = n100Encode
	}
	// The encoder's part never under a quarter of the source's pixels, the
	// reduction measured (4K to 1080p): a smaller picture out is not counted
	// lighter than what was seen.
	perSecond := fps * (dec*src + enc*max(out, src/4)) / 1000
	share := perSecond / n100Budget
	if !measured {
		share = max(share, 1.0/vaapiMaxEncodesLowPower)
	}
	return share
}
