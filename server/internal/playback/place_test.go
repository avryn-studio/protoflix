package playback

import (
	"slices"
	"testing"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/transcoding"
)

// The hybrid laptop of engine/ffmpeg/README.md, as its detection finds it.
func laptopChains() []transcoding.ChainState {
	soft := func(h *transcoding.Hardware) {
		h.SoftToneMap, h.ToneFilter, h.ToneFilterDynamic, h.ToneFilterDoVi, h.ToneFilterHLG = true, true, true, true, true
	}
	rtx := transcoding.Hardware{Name: "nvidia", Encoder: "h264_nvenc", EncodesHEVC: true, EncoderHEVC: "hevc_nvenc", KeepsHDR10: true,
		ToneFilterCUDA: true, CardToneDoVi: true, DecodesBeforeSoftToneMap: true, MaxEncodes: 4, HybridDecode: true,
		Decodes: func(s transcoding.Source) bool { return (s.Codec == "hevc" || s.Codec == "h264") && !s.Interlaced }}
	soft(&rtx)
	vega := transcoding.Hardware{Name: "vaapi:/dev/dri/renderD129", Encoder: "h264_vaapi", EncodesHEVC: true, EncoderHEVC: "hevc_vaapi",
		HEVCMaxBitrate: 6e6, KeepsHDR10: true, ToneFilterVulkan: true, CardToneDoVi: true, DecodesBeforeSoftToneMap: true, MaxEncodes: 4, HybridDecode: true,
		Decodes: func(s transcoding.Source) bool { return s.Codec == "hevc" || s.Codec == "h264" || s.Codec == "vp9" }}
	soft(&vega)
	hws := []transcoding.Hardware{rtx, vega}
	excl := transcoding.Exclusives(hws)
	return []transcoding.ChainState{
		{Chain: transcoding.Chain{Hardware: rtx, Kind: "nvidia", Label: "RTX 3050", MemoryBudget: 3880 << 20}, Enabled: true, Exclusives: excl[0], Room: 4, MaxRuns: 8},
		{Chain: transcoding.Chain{Hardware: vega, Kind: "vaapi", Label: "AMD", Integrated: true, SystemMemory: true}, Enabled: true, Exclusives: excl[1], Room: 4, MaxRuns: 8, Awake: true},
	}
}

var forrest = ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main 10", PixFmt: "yuv420p10le", Width: 3840, Height: 1604, BitDepth: 10,
	HDR: ma.HDR10, ColorTransfer: "smpte2084", HDRPeakNits: 1000, BitRate: 40e6, FrameRate: "24000/1001"}

func browser(v ma.Stream) Input {
	return Input{Container: "matroska", Streams: []ma.Stream{v, aac(2)}, CanConvert: true, CanEncodeVideo: true,
		AllowExperimental: true, Client: ClientCaps{Profile: "web-chromium@1"}}
}

func hdrTV(v ma.Stream) Input {
	in := browser(v)
	in.Client = ClientCaps{Profile: "androidtv@1", MaxBitrate: 20e6, Video: []VideoDecl{{Codec: "h264", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8}},
		{Codec: "hevc", MaxWidth: 3840, MaxHeight: 2160, BitDepths: []int{8, 10}, HDR: []string{"hdr10"}}}}
	return in
}

func on(cands []candidate) []string {
	var out []string
	for _, c := range cands {
		n := c.plan.Placement.Chain
		if c.plan.Placement.Hybrid {
			n += "+hybrid"
		}
		out = append(out, n)
	}
	return out
}

func TestEqualPicturesGoToTheIGPUFirst(t *testing.T) {
	pol := hybridPlacement(true)
	pol.AllCards = true
	cands := place(browser(forrest), laptopChains(), pol)
	got := on(cands)
	if len(got) < 3 || got[0] != "vaapi:/dev/dri/renderD129" || got[1] != "nvidia" || got[2] != "nvidia+hybrid" {
		t.Fatalf("order: %v", got)
	}
	p := cands[0].plan
	if p.Placement.Reason != "preferred" || p.Placement.Load < 0.74 || p.Placement.Load > 0.75 { // a scope film: 3840×1604
		t.Fatalf("first: %+v", p.Placement)
	}
	// Each plan is its chain's own: the encoder of that chain.
	if v := videoTranscode(cands[0].plan); v.Encoder != "h264_vaapi" {
		t.Fatalf("vega's plan: %+v", v)
	}
	if v := videoTranscode(cands[1].plan); v.Encoder != "h264_nvenc" || cands[1].plan.Placement.Memory < 615<<20 || cands[1].plan.Placement.Memory > 630<<20 {
		t.Fatalf("rtx's plan: %+v %+v", v, cands[1].plan.Placement)
	}
	if v := videoTranscode(cands[2].plan); v.HWDecode {
		t.Fatalf("hybrid decodes on the card: %+v", v)
	}
	// Never hybrid on the iGPU, even where its driver could: its room is the
	// whole chip's.
	if slices.Contains(got, "vaapi:/dev/dri/renderD129+hybrid") {
		t.Fatalf("hybrid on the iGPU: %v", got)
	}
}

// HEVC at any rate is the RTX's alone: an HDR TV over a 20 Mb/s link gets
// HDR10 kept from either, but the 8-bit TV gets HEVC only from the RTX.
func TestTheBetterPictureWinsOverThePreference(t *testing.T) {
	pol := hybridPlacement(false)
	pol.AllCards = true
	in := hdrTV(ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main", PixFmt: "yuv420p", Width: 3840, Height: 1600, BitDepth: 8,
		HDR: ma.SDR, BitRate: 60e6, FrameRate: "24/1"})
	cands := place(in, laptopChains(), pol)
	if got := on(cands); got[0] != "nvidia" || cands[0].plan.Placement.Reason != "only_chain" || !videoTranscode(cands[0].plan).HEVC {
		t.Fatalf("hevc: %v %+v", got, cands[0].plan.Placement)
	}
	if videoTranscode(cands[1].plan).HEVC {
		t.Fatal("the iGPU's plan has HEVC above its rate")
	}
}

// The RTX keeps a 4K film's room for what it alone does: a browser's film
// goes there after every other card, but before the hybrid, which fell
// behind real time beside busy cards on the laptop.
func TestTheReserveIsKeptForWhatOnlyThatChainDoes(t *testing.T) {
	pol := hybridPlacement(true)
	pol.AllCards = true
	chains := laptopChains()
	chains[0].Load, chains[0].Runs, chains[0].Memory = 3, 3, 3*803<<20
	chains[1].Load, chains[1].Runs = 4, 4
	cands := place(browser(forrest), chains, pol)
	got := on(cands)
	if !slices.Equal(got, []string{"vaapi:/dev/dri/renderD129", "nvidia", "nvidia+hybrid"}) || cands[1].tier != 1 || cands[2].tier != 2 {
		t.Fatalf("reserve not kept: %v", got)
	}
	// The film that needs the RTX takes it.
	tv := hdrTV(ma.Stream{Index: 0, Kind: ma.Video, Codec: "hevc", Profile: "Main", PixFmt: "yuv420p", Width: 3840, Height: 1600, BitDepth: 8,
		HDR: ma.SDR, BitRate: 60e6, FrameRate: "24/1"})
	if c := place(tv, chains, pol); c[0].plan.Placement.Chain != "nvidia" || c[0].tier != 0 {
		t.Fatalf("needs it: %v", on(c))
	}
	// Without the reserve, the RTX comes before the hybrid.
	pol.Reserve = false
	if c := place(browser(forrest), chains, pol); on(c)[0] != "vaapi:/dev/dri/renderD129" || on(c)[1] != "nvidia" {
		t.Fatalf("no reserve: %v", on(c))
	}
}

func TestTheAdministratorsOrderAndChoices(t *testing.T) {
	pol := hybridPlacement(false)
	pol.AllCards, pol.Order = true, []string{"nvidia"}
	if got := on(place(browser(forrest), laptopChains(), pol)); got[0] != "nvidia" {
		t.Fatalf("order: %v", got)
	}
	chains := laptopChains()
	chains[0].Enabled = false
	if got := on(place(browser(forrest), chains, pol)); !slices.Equal(got, []string{"vaapi:/dev/dri/renderD129"}) {
		t.Fatalf("disabled: %v", got)
	}
}

// The processor comes last, and only where it keeps up.
func TestTheProcessorComesLast(t *testing.T) {
	pol := hybridPlacement(true)
	pol.AllCards = true
	chains := laptopChains()
	cpu := transcoding.Hardware{SoftToneMap: true, ToneFilter: true, ToneFilterDynamic: true, SoftwareEncode: 400e6,
		SoftwareDecode: map[string]float64{"hevc": 900e6, "h264": 900e6}, SoftwareScale: 2e9, SoftwareTone: 2e9}
	chains = append(chains, transcoding.ChainState{Chain: transcoding.Chain{Hardware: cpu, Kind: transcoding.ChainProcessor, Integrated: true},
		Enabled: true, Room: 1, MaxRuns: 1, Awake: true})
	got := on(place(browser(forrest), chains, pol))
	if got[len(got)-1] != transcoding.ChainProcessor {
		t.Fatalf("processor: %v", got)
	}
	// Holding enough already that one more would not keep up: not at all.
	chains[2].Runs = 20
	if got := on(place(browser(forrest), chains, pol)); slices.Contains(got, transcoding.ChainProcessor) {
		t.Fatalf("busy: %v", got)
	}
	chains[2].Runs = 0
	// Too slow: not at all.
	chains[2].Hardware.SoftwareEncode = 1e6
	if got := on(place(browser(forrest), chains, pol)); slices.Contains(got, transcoding.ChainProcessor) {
		t.Fatalf("too slow: %v", got)
	}
	// Turned off by the administrator.
	chains[2].Hardware.SoftwareEncode = 400e6
	pol.Processor = false
	if got := on(place(browser(forrest), chains, pol)); slices.Contains(got, transcoding.ChainProcessor) {
		t.Fatalf("off: %v", got)
	}
}

// Nothing to encode, nothing to place: the single plan stands.
func TestACopyIsNotPlaced(t *testing.T) {
	pol := hybridPlacement(false)
	pol.AllCards = true
	h264 := ma.Stream{Index: 0, Kind: ma.Video, Codec: "h264", Profile: "High", PixFmt: "yuv420p", Width: 1920, Height: 1080, BitDepth: 8, FrameRate: "24/1"}
	in := browser(h264)
	in.Container = "mp4"
	if c := place(in, laptopChains(), pol); c != nil {
		t.Fatalf("placed a copy: %v", on(c))
	}
}

func TestLoadAndMemory(t *testing.T) {
	if l := transcoding.Load(3840, 2160, 60); l < 2.49 || l > 2.51 {
		t.Fatalf("4K60: %v", l)
	}
	if l := transcoding.Load(1920, 1080, 24); l != 0.4 {
		t.Fatalf("1080p: %v", l)
	}
	if m := transcoding.CardMemory(3840, 1604, 10, true, false) >> 20; m < 615 || m > 630 { // Forrest, measured 539, +15 %
		t.Fatalf("Forrest: %d MB", m)
	}
	if m := transcoding.CardMemory(3840, 2160, 10, true, false) >> 20; m < 715 || m > 730 { // Interstellar, measured 630, +15 %
		t.Fatalf("Interstellar: %d MB", m)
	}
	// Five 4K films fit the RTX 3050 (4096 MiB, 400 kept), six Forrest do not.
	if f, i := transcoding.CardMemory(3840, 1604, 10, true, false), transcoding.CardMemory(3840, 2160, 10, true, false); 5*i > 3696<<20 || 6*f <= 3696<<20 {
		t.Fatalf("five %d, six %d MiB", 5*i>>20, 6*f>>20)
	}
	// With 0093 to 0097 (Hardware.LeanCard): Interstellar measured 448 MiB
	// alone, 452 each eight at once; eight fit the 4 GB card, nine do not.
	if m := transcoding.CardMemory(3840, 2160, 10, true, true) >> 20; m < 455 || m > 461 {
		t.Fatalf("Interstellar, lean: %d MB", m)
	}
	if m := transcoding.CardMemory(3840, 1608, 10, true, true) >> 20; m < 368 || m > 400 { // Forrest, measured 368
		t.Fatalf("Forrest, lean: %d MB", m)
	}
	if m := transcoding.CardMemory(1920, 1080, 8, true, true) >> 20; m < 202 || m > 220 { // Parfaits, measured 202
		t.Fatalf("Parfaits, lean: %d MB", m)
	}
	if i := transcoding.CardMemory(3840, 2160, 10, true, true); 8*i > 3688<<20 || 9*i <= 3688<<20 {
		t.Fatalf("lean: eight %d, nine %d MiB", 8*i>>20, 9*i>>20)
	}
	if m := transcoding.SharedMemory(3840, 2160, 10) >> 20; m < 550 || m > 570 { // the Vega, measured 546 to 563 MB
		t.Fatalf("iGPU: %d MB", m)
	}
	if m := transcoding.CardMemory(3840, 2160, 10, false, false) >> 20; m != 157 {
		t.Fatalf("hybrid: %d MB", m)
	}
}

// The conversion started is the plan's, on the plan's chain: a seek of the
// session starts the same.
func TestAPlacedPlanStartsOnItsChain(t *testing.T) {
	pol := hybridPlacement(true)
	pol.AllCards = true
	cands := place(browser(forrest), laptopChains(), pol)
	for _, c := range cands {
		spec := specOf(c.plan, "/films", "forrest.mkv", 0)
		if spec.Chain != c.plan.Placement.Chain || spec.Hybrid != c.plan.Placement.Hybrid || spec.Load != c.plan.Placement.Load ||
			spec.Memory != c.plan.Placement.Memory || spec.Encode == nil || spec.Encode.HWDecode == spec.Hybrid {
			t.Fatalf("spec of %+v: %+v", c.plan.Placement, spec)
		}
	}
}

// hybridPlacement: the defaults, with hybrid conversions on or off (their own
// setting, which Manager.Placement fills in).
func hybridPlacement(on bool) transcoding.Placement {
	p := transcoding.DefaultPlacement()
	p.Hybrid = on
	return p
}

// The laptop's processor decodes 4K HDR10 HEVC at 680 Mpx/s: beside nine
// conversions on a dedicated card, one Interstellar decoded there keeps up, a
// second does not; a Forrest (3840×1604) takes two. Beside its busy iGPU, none
// (2026-12-01).
func TestAHybridCountsOnlyTheDecoding(t *testing.T) {
	hw := &transcoding.Hardware{SoftwareDecode: map[string]float64{"hevc": 680e6}, SoftwareEncode: 184e6}
	inter := ma.Stream{Codec: "hevc", Width: 3840, Height: 2160, BitDepth: 10, FrameRate: "24000/1001"}
	forrest := ma.Stream{Codec: "hevc", Width: 3840, Height: 1604, BitDepth: 10, FrameRate: "24000/1001"}
	cards := 9 * hybridCardShare
	if !hybridKeepsUp(hw, inter, cards) || hybridKeepsUp(hw, inter, cards+1) {
		t.Fatalf("Interstellar: %v then %v", hybridKeepsUp(hw, inter, cards), hybridKeepsUp(hw, inter, cards+1))
	}
	if !hybridKeepsUp(hw, forrest, cards+1) || hybridKeepsUp(hw, forrest, cards+2) {
		t.Fatal("Forrest: two hybrids, not three")
	}
	// Beside a busy iGPU (four on it, five on the RTX), none.
	if busy := 4*hybridIGPUShare + 5*hybridCardShare; hybridKeepsUp(hw, forrest, busy) {
		t.Fatal("a hybrid beside a full iGPU")
	}
}
