package transcoding

import (
	"context"
	"slices"
)

// Several chains at once (ADR 0061): every hardware chain of the machine is
// found at startup, and, when the administrator turns it on, each conversion
// goes to the chain that suits it.

// ChainProcessor names the processor as a chain: the last one, timed like a
// machine without a card.
const ChainProcessor = "processor"

// Placement is what the administrator chose (ADR 0061 § 6). The zero value is
// one chain only, as before.
type Placement struct {
	// AllCards: every chain at once; off, the first found alone.
	AllCards bool `json:"all_cards"`
	// Disabled: chains left alone, by name.
	Disabled []string `json:"disabled,omitempty"`
	// Order: the preference at equal picture, by name; the chains it leaves
	// out come after, in their default order. Empty: the default.
	Order []string `json:"order,omitempty"`
	// MaxEncodes: at most this many conversions on a chain, by name, in place
	// of its measured capacity.
	MaxEncodes map[string]int `json:"max_encodes,omitempty"`
	// Reserve: a chain that alone does something keeps room for it.
	Reserve bool `json:"reserve"`
	// Hybrid: beyond a card's room, decoded on the processor and encoded by
	// the card, where it allows it (Hardware.HybridDecode). Not chosen here:
	// the conversions' own setting (Manager.SetHybrid), filled in by
	// Manager.Placement.
	Hybrid bool `json:"-"`
	// Processor: when the cards are full, all on the processor, where its
	// forecast says it keeps up.
	Processor bool `json:"processor"`
}

// DefaultPlacement: one chain, the reserve and the processor ready for when
// all cards are turned on.
func DefaultPlacement() Placement {
	return Placement{Reserve: true, Processor: true}
}

// Chain is one chain as found at startup.
type Chain struct {
	Hardware Hardware
	// Kind: nvidia, vaapi, gs101, processor. Driver: the kernel's (amdgpu,
	// i915, xe, nvidia), "" when unknown.
	Kind, Driver string
	// Label names the card for people (Nvidia's name, else driver and node).
	Label string
	// Integrated: the card shares the system's memory and does not sleep.
	Integrated bool
	// Capacity: what it holds, in loads (Load), each conversion keeping at
	// least 1.2 times real time. 0: Hardware.MaxEncodes conversions.
	Capacity float64
	// MemoryBudget: the card's own memory conversions may take, in bytes
	// (0: not counted). SystemMemory: they take the system's instead.
	MemoryBudget int64
	SystemMemory bool
}

// ChainState is a chain as it stands now, for placing and for the
// administration.
type ChainState struct {
	Chain
	// Enabled: the administrator lets conversions go there.
	Enabled bool
	// Exclusives: what this chain alone does among the enabled ones.
	Exclusives []string
	// Room: Capacity, or the administrator's count; MaxRuns: conversions at most.
	Room    float64
	MaxRuns int
	// Load, Memory, Runs: what its conversions take now (Memory: of the card,
	// or of the system for SystemMemory). Hybrid: of which decoded on the
	// processor.
	Load   float64
	Memory int64
	Runs   int
	Hybrid int
	// Awake: used or woken in the last few seconds; a card asleep takes 1.6 s
	// more to its first picture.
	Awake bool
	// FreeSystem: the system's available memory, for SystemMemory (0: unknown).
	FreeSystem int64
	// MaxPlaces: the most conversions the bench measured it holding, the
	// bound of its MaxEncodes (ChainBench.MaxPlaces); 0: not measured.
	MaxPlaces int
	// Sharing, SharingViewers: the bench's verdict on giving places back
	// ahead here (ChainBench.Sharing).
	Sharing        string
	SharingViewers int
}

// ChainDetector is an engine that finds every chain, not only the first.
type ChainDetector interface {
	// Chains lists every chain that works here, the one Hardware would give
	// first. gs101 is alone.
	Chains(ctx context.Context) []Chain
}

// ProcessorTimer times the processor as a chain of its own (ADR 0061 § 1).
type ProcessorTimer interface {
	Processor(ctx context.Context) Hardware
}

// Load is what a conversion asks of a chain: its source's pixels a second
// against a 4K film at 24 images a second, at least loadFloor. Decoding and
// scaling, which follow the source, are what weigh.
func Load(width, height int, fps float64) float64 {
	if fps <= 0 {
		fps = 24
	}
	return max(float64(width*height)*fps/(3840*2160*24), loadFloor)
}

// loadFloor: a small source still takes an encoder's session and time.
const loadFloor = 0.4

// CardMemory is what a conversion holds of a card's memory, measured on the
// RTX 3050 with one decoder thread (engine/ffmpeg/README.md, 2026-11-29, in
// MiB as nvidia-smi gives them): Forrest (3840×1608 coded, 10 bits) 539,
// Interstellar (3840×2160) 630. That is about 295 MiB for the CUDA context,
// NVENC and the filters, and some 14 decoded pictures at the coded size.
// Counted 15 % above what was measured: on that card, a sixth conversion ran
// out of memory after its first segment, though six of these would fit. With
// the margin the card keeps (400 MiB), five 4K films fit there, six do not.
// Decoded on the processor, 157 MiB, the card only encoding.
//
// lean: FFmpeg has engine/ffmpeg patches 0093 to 0097 (Hardware.LeanCard),
// and the server passes -frame_queue_size 1 and NVENC's -delay 0. Measured on
// the same card (2026-12-05, in MiB, highest of two runs): Interstellar and
// L'Odyssée 448, Forrest 368, Heart (8 bits) 274, Parfaits (1080p H.264) 202.
// That is about 163 MiB and 12 pictures at the coded size; eight conversions
// at once took 452 each of Interstellar at the card's peak, counted 2.5 %
// above what one alone takes: on the 4 GB card with its 400 MiB kept, eight
// 4K films fit, a ninth does not, which lost pictures when tried.
func CardMemory(width, height, bitDepth int, hwDecode, lean bool) int64 {
	if !hwDecode {
		return 157 << 20
	}
	bytes := int64(1)
	if bitDepth > 8 {
		bytes = 2
	}
	coded := int64(height+7) / 8 * 8
	picture := int64(width) * coded * 3 / 2 * bytes
	if lean {
		return (163<<20 + 12*picture) * 1025 / 1000
	}
	return (295<<20 + 14*picture) * 115 / 100
}

// SharedMemory is what a conversion on an iGPU takes of the system's memory,
// its decoded pictures and the card's GTT included. An Interstellar
// (3840×2160, 10 bits) on the Vega of a Ryzen 5 5600H, Vulkan from end to end
// with one decoder thread: MemAvailable down 546 to 563 MB over three passes,
// the GTT up 636 to 664 MB, FFmpeg's own only 112 MB (2026-11-29). About
// 180 MiB and 16 pictures of the source: 560 MiB for that film.
func SharedMemory(width, height, bitDepth int) int64 {
	bytes := int64(1)
	if bitDepth > 8 {
		bytes = 2
	}
	coded := int64(height+7) / 8 * 8
	return 180<<20 + 16*int64(width)*coded*3/2*bytes
}

// exclusiveProbes: the sources a chain may decode alone, by name.
var exclusiveProbes = []struct {
	name string
	src  Source
}{
	{"decode_h264", Source{Codec: "h264", Profile: "High", PixFmt: "yuv420p", BitDepth: 8, Width: 1920, Height: 1080}},
	{"decode_hevc", Source{Codec: "hevc", Profile: "Main", PixFmt: "yuv420p", BitDepth: 8, Width: 3840, Height: 2160}},
	{"decode_hevc10", Source{Codec: "hevc", Profile: "Main 10", PixFmt: "yuv420p10le", BitDepth: 10, Width: 3840, Height: 2160}},
	// HEVC Main 12 and Main 4:2:2 10: ffprobe says "Rext" for both.
	{"decode_hevc12", Source{Codec: "hevc", Profile: "Rext", PixFmt: "yuv420p12le", BitDepth: 12, Width: 3840, Height: 2160}},
	{"decode_hevc422", Source{Codec: "hevc", Profile: "Rext", PixFmt: "yuv422p10le", BitDepth: 10, Width: 3840, Height: 2160}},
	{"decode_av1", Source{Codec: "av1", Profile: "Main", PixFmt: "yuv420p10le", BitDepth: 10, Width: 3840, Height: 2160}},
	{"decode_vp9", Source{Codec: "vp9", Profile: "Profile 0", PixFmt: "yuv420p", BitDepth: 8, Width: 3840, Height: 2160}},
	{"decode_vp9_10", Source{Codec: "vp9", Profile: "Profile 2", PixFmt: "yuv420p10le", BitDepth: 10, Width: 3840, Height: 2160}},
	{"decode_mpeg2", Source{Codec: "mpeg2video", Profile: "Main", PixFmt: "yuv420p", BitDepth: 8, Width: 720, Height: 576}},
	{"decode_interlaced", Source{Codec: "h264", Profile: "High", PixFmt: "yuv420p", BitDepth: 8, Width: 1920, Height: 1080, Interlaced: true}},
}

// Abilities: what a chain does that another may not, by name.
func Abilities(hw Hardware) []string {
	var out []string
	for _, p := range exclusiveProbes {
		if hw.Decodes != nil && hw.Decodes(p.src) {
			out = append(out, p.name)
		}
	}
	if hw.KeepsHDR10 {
		out = append(out, "keep_hdr10")
	}
	if hw.ToneFilterCUDA || hw.ToneFilterVulkan || hw.ToneFilterVulkanVAAPI || hw.ToneMap {
		out = append(out, "card_tones")
	}
	if hw.CardToneDoVi {
		out = append(out, "card_tones_dovi")
	}
	if hw.ToneFilterP010 {
		out = append(out, "card_tones_10bit")
	}
	if hw.EncodesHEVC {
		out = append(out, "encode_hevc")
		if hw.HEVCMaxBitrate == 0 {
			out = append(out, "encode_hevc_any_rate")
		}
	}
	return out
}

// Exclusives: for each chain, what it alone does among them.
func Exclusives(chains []Hardware) [][]string {
	all := make([][]string, len(chains))
	for i, hw := range chains {
		all[i] = Abilities(hw)
	}
	out := make([][]string, len(chains))
	for i := range chains {
		for _, a := range all[i] {
			alone := true
			for j := range chains {
				if j != i && slices.Contains(all[j], a) {
					alone = false
					break
				}
			}
			if alone {
				out[i] = append(out[i], a)
			}
		}
	}
	return out
}

// ErrChainFull: the chain a plan was made for has no room left (two
// playbacks placed at once). The playback chooses again (ADR 0061 § 3).
var ErrChainFull = &Error{"resources_exhausted", 503, "the chosen conversion chain has no room left"}
