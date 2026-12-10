package transcoding

import (
	"context"
	"math"
	"strings"
	"testing"

	"protoflix/server/internal/platform/id"
)

// near: within 5 %.
func near(got, want float64) bool { return math.Abs(got-want) <= 0.05*math.Abs(want) }

// testModel: a chain whose decoder costs 0.2 + bits ms a million pixels,
// measured at the bench's two 4K bitrates, and whose encoder 1 ms (1.5 with
// the tones).
func testModel() *CostModel {
	lo, hi := 12e6/(24*3840*2160), 40e6/(24*3840*2160)
	return &CostModel{
		Decode: []DecodeCost{{Codec: "hevc", HW: true, LoBits: lo, Lo: 0.2 + lo, HiBits: hi, Hi: 0.2 + hi},
			{Codec: "h264", HW: true, LoBits: 0.12, Lo: 0.32, HiBits: 0.4, Hi: 0.6}},
		Encode: 1, EncodeTone: 1.5}
}

func spec4K(chain string, rate int64) Spec {
	return Spec{Chain: chain, VideoCodec: "hevc", Load: Load(3840, 2160, 24), Encode: &VideoEncode{Width: 1920, Height: 1080,
		SourceWidth: 3840, SourceHeight: 2160, SourceFrameRate: 24, SourceBitDepth: 10, SourceBitrate: rate,
		ToneMap: true, HWDecode: true, Hardware: chain}}
}

func TestDecodeCostAt(t *testing.T) {
	d := DecodeCost{LoBits: 0.1, Lo: 1, HiBits: 0.3, Hi: 2}
	for _, c := range []struct{ bits, want float64 }{
		{0, 2},     // unknown: the heavier
		{0.05, 1},  // never below the lighter one
		{0.2, 1.5}, // between
		{0.5, 3},   // beyond, on the same line
	} {
		if got := d.at(c.bits); !near(got, c.want) {
			t.Fatalf("at %g: %g, want %g", c.bits, got, c.want)
		}
	}
}

func TestCostModelShare(t *testing.T) {
	cm := testModel()
	s, ok := cm.Share(spec4K("igpu", 40e6))
	// 24 × (0.4009 × 8.29 + 1.5 × 2.07) / 1000
	if want := 24 * ((0.2+40e6/(24*3840*2160))*8.2944 + 1.5*2.0736) / 1000; !ok || !near(s, want) {
		t.Fatalf("4K at 40 Mb/s: %g %v, want %g", s, ok, want)
	}
	light, _ := cm.Share(spec4K("igpu", 15e6))
	unknown, _ := cm.Share(spec4K("igpu", 0))
	if light >= s || unknown < s {
		t.Fatalf("light %g, heavy %g, rate unknown %g", light, s, unknown)
	}
	h := spec4K("igpu", 40e6)
	h.Encode.HWDecode, h.Encode.Hybrid = false, true
	if hs, ok := cm.Share(h); !ok || !near(hs, 24*1.5*2.0736/1000) {
		t.Fatalf("hybrid: the encoding only, %g %v", hs, ok)
	}
	for name, change := range map[string]func(*Spec){
		"another codec":            func(s *Spec) { s.VideoCodec = "av1" },
		"decoded on the processor": func(s *Spec) { s.Encode.HWDecode = false },
		"tones on the processor":   func(s *Spec) { s.Encode.SoftToneMap = true },
		"interlaced":               func(s *Spec) { s.Encode.Deinterlace = true },
		"HEVC made":                func(s *Spec) { s.Encode.HEVC = true },
		"no card":                  func(s *Spec) { s.Encode.Hardware = "" },
	} {
		sp := spec4K("igpu", 40e6)
		enc := *sp.Encode
		sp.Encode = &enc
		change(&sp)
		if _, ok := cm.Share(sp); ok {
			t.Fatalf("%s: known", name)
		}
	}
}

// igpuChain: an iGPU whose detection counts 4 places, one engine for its
// decoder and encoder.
var igpuChain = Chain{Hardware: Hardware{Name: "igpu", MaxEncodes: 4, Decodes: decodesAll, ToneMap: true}, Kind: "vaapi", Driver: "iHD",
	Integrated: true, Label: "Intel · renderD128"}

// modelCost is the chain's time a conversion takes per second of source, as
// testModel says; decode: its decoding alone.
func modelCost(s Spec, decode bool) float64 {
	e := s.Encode
	src := float64(e.SourceWidth*e.SourceHeight) / 1e6
	bits := float64(e.SourceBitrate) / (e.SourceFrameRate * src * 1e6)
	dec := 0.2 + bits
	if s.VideoCodec == "h264" {
		dec = 0.2 + bits
	}
	enc := 1.0
	if e.ToneMap {
		enc = 1.5
	}
	if decode {
		enc = 0
	}
	out := float64(e.Width*e.Height) / 1e6
	return e.SourceFrameRate * (dec*src + enc*max(out, src/4)) / 1000
}

func TestTheBenchMeasuresTheCost(t *testing.T) {
	e := &benchFake{chains: []Chain{igpuChain}, cpus: 16, cpuPer: 0.2, cost: modelCost,
		tput: map[string]map[int]float64{"": {2160: 0.8, 1080: 6}}}
	m := benchManager(t, e)
	m.release.Store(false) // its places are kept: 1.1 times real time
	// As playback's: the lighter 1080p sample would be copied, not converted.
	m.SetBenchPlanner(func(hw Hardware, src BenchSource, root, rel string) (Spec, bool) {
		if strings.HasSuffix(src.Name, "_light") {
			return Spec{}, false
		}
		return defaultBenchPlan(hw, src, root, rel)
	})
	b, err := m.RunBench(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cb := b.Chains["igpu"]
	cm := cb.Cost
	if cm == nil || len(cm.Decode) != 2 {
		t.Fatalf("no model: %+v", cb)
	}
	hevc, _ := cm.decode("hevc", true)
	h264, _ := cm.decode("h264", true)
	b4h, b4l := 40e6/(24*8.2944e6), 12e6/(24*8.2944e6)
	b1h, b1l := 20e6/(24*2.0736e6), 6e6/(24*2.0736e6)
	if !near(hevc.Hi, 0.2+b4h) || !near(hevc.Lo, 0.2+b4l) || !near(h264.Hi, 0.2+b1h) || !near(h264.Lo, 0.2+b1l) {
		t.Fatalf("decoding: %+v %+v", hevc, h264)
	}
	if !near(cm.EncodeTone, 1.5) || !near(cm.Encode, 1) || cm.ToneSoft {
		t.Fatalf("encoding: %+v", cm)
	}
	// 4K at 40 Mb/s: 0.1543 of the chain each, 5 at 1.1 times real time;
	// its time ran out before its places: sharing them adds nobody.
	if cb.Viewers4K != 5 || cb.Sharing != SharingNoGain {
		t.Fatalf("4K count: %+v", cb)
	}
	// A typical film costs less: more places than the pattern's, its runs
	// (twice the detection's count) at most.
	if cb.MaxPlaces <= cb.Viewers4K || cb.MaxPlaces > 8 {
		t.Fatalf("max places: %+v", cb)
	}
	m.SetBench(b)
	est := m.Estimate(Policy{Placement: DefaultPlacement()})
	if !est.Measured || est.Viewers4KTypical <= est.Viewers4K || est.Viewers1080Typical < est.Viewers1080 {
		t.Fatalf("estimate: %+v", est)
	}
}

// admit holds a conversion of spec on its chain if there is room for it,
// as the Manager would under mu.
func admit(m *Manager, spec Spec) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ok, _ := m.roomFor(spec, nil, nil); !ok {
		return false
	}
	m.sessions[id.New()] = &entry{encode: true, chain: spec.Chain, load: spec.Load, mshare: m.entryShare(spec), ccost: m.chainCost(spec)}
	return true
}

func TestAdmissionByMeasuredCost(t *testing.T) {
	e := &benchFake{chains: []Chain{igpuChain}, cpus: 16}
	m := benchManager(t, e)
	count := func(rate int64) int {
		m.mu.Lock()
		clear(m.sessions)
		m.mu.Unlock()
		n := 0
		for admit(m, spec4K("igpu", rate)) {
			n++
			if n > 20 {
				break
			}
		}
		return n
	}
	// Without a bench: the detection's room, 4 of 4K.
	if n := count(15e6); n != 4 {
		t.Fatalf("no bench: %d", n)
	}
	m.SetBench(&Bench{Chains: map[string]ChainBench{"igpu": {Viewers4K: 4, Viewers1080: 6, MaxPlaces: 8, Cost: testModel()}}})
	// 15 Mb/s: 0.1294 of the chain each; with places given back, each at
	// 1.2 times real time: 6; kept, at 1.1: 7.
	if n := count(15e6); n != 6 {
		t.Fatalf("released, typical film: %d", n)
	}
	m.release.Store(false)
	if n := count(15e6); n != 7 {
		t.Fatalf("kept, typical film: %d", n)
	}
	// A heavy remux: never fewer than the detection's room.
	if n := count(200e6); n != 4 {
		t.Fatalf("heavy remux: %d", n)
	}
	// One the model does not know: the detection's room, and none more by
	// the model while it runs.
	m.mu.Lock()
	clear(m.sessions)
	m.mu.Unlock()
	odd := spec4K("igpu", 15e6)
	odd.VideoCodec = "av1"
	if !admit(m, odd) {
		t.Fatal("unknown codec refused")
	}
	n := 0
	for admit(m, spec4K("igpu", 15e6)) {
		n++
	}
	if n != 3 {
		t.Fatalf("beside an unknown one: %d", n)
	}
}

// On an iGPU whose hybrid ones slow everything (the N100, 2026-12-10), the
// bench measures none beside the full card, and the server then takes none.
func TestHybridBoundedByTheBench(t *testing.T) {
	igpu := igpuChain
	igpu.Hardware.HybridDecode = true
	e := &benchFake{chains: []Chain{igpu}, cpus: 16, cpuPer: 0.2, cost: modelCost, hybridSpeed: 0.8,
		tput: map[string]map[int]float64{"": {2160: 0.8, 1080: 6}}}
	m := benchManager(t, e)
	if m.hybridCap() == 0 {
		t.Fatal("no hybrid before the bench")
	}
	b, err := m.RunBench(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cb := b.Chains["igpu"]
	if !cb.HybridMeasured || cb.Hybrid4K != 0 {
		t.Fatalf("hybrid on the iGPU: %+v", cb)
	}
	m.SetBench(b)
	if n := m.hybridCap(); n != 0 {
		t.Fatalf("one card: %d hybrid places", n)
	}
	m.hybrid.Store(true)
	h := spec4K("igpu", 15e6)
	h.Hybrid, h.Encode.Hybrid, h.Encode.HWDecode = true, true, false
	m.mu.Lock()
	ok, why := m.roomFor(h, nil, nil)
	m.mu.Unlock()
	if ok || why != "hybrid_measured" {
		t.Fatalf("a chain's hybrid one: %v %q", ok, why)
	}
	// A bench from before, which did not measure them, bounds nothing.
	m.SetBench(&Bench{Chains: map[string]ChainBench{"igpu": {Viewers4K: 3}}})
	if m.hybridCap() == 0 {
		t.Fatal("an older bench bounded hybrid ones")
	}
}

// A chain whose card says what each conversion costs (the N100) is full by
// those costs with every chain too, not by loads: max took 9 there by loads,
// every viewer then waiting (2026-12-10).
func TestACostedChainIsFullByItsCosts(t *testing.T) {
	n100 := igpuChain
	n100.Hardware.MaxEncodes = 8
	n100.Hardware.EncodeCost = func(Spec) float64 { return 0.2 }
	m := benchManager(t, &benchFake{chains: []Chain{n100}, cpus: 16})
	n := 0
	for admit(m, spec4K("igpu", 15e6)) {
		n++
		if n > 20 {
			break
		}
	}
	if n != 5 {
		t.Fatalf("admitted %d, its costs hold 5", n)
	}
	m.mu.Lock()
	ok, why := m.roomFor(spec4K("igpu", 15e6), nil, nil)
	m.mu.Unlock()
	if ok || why != "load" {
		t.Fatalf("sixth: %v %q", ok, why)
	}
}

// Sharing places (release, lending) helps a chain bound by its count, its
// conversions still well ahead there (the RTX 3050: 8 at 1.56×, 12 viewers);
// it adds nobody where the engine's time runs out first (the N100).
func TestSharingVerdict(t *testing.T) {
	for _, c := range []struct {
		n, most int
		speed   float64
		costed  bool
		want    string
		gain    int
	}{
		{8, 8, 1.56, false, SharingHelps, 4}, // sessions, well ahead
		{8, 8, 1.1, false, SharingNoGain, 0}, // sessions, but each barely keeps up
		{4, 8, 1.4, false, SharingNoGain, 0}, // the decoder ran out first
		{8, 8, 1.56, true, SharingNoGain, 0}, // one engine for all (EncodeCost)
		{0, 8, 0, false, "", 0},
	} {
		if v, g := sharingOf(c.n, c.most, c.speed, c.costed); v != c.want || g != c.gain {
			t.Fatalf("%+v: %q %d", c, v, g)
		}
	}
	rtx := ChainState{Chain: Chain{Hardware: Hardware{Name: "rtx", MaxEncodes: 8}, Kind: "nvidia"}}
	n100 := ChainState{Chain: Chain{Hardware: Hardware{Name: "n100", MaxEncodes: 8}, Kind: "vaapi", Integrated: true}}
	b := &Bench{Chains: map[string]ChainBench{
		"rtx":  {Viewers4K: 8, Viewers1080: 8, Speed4K: 1.56, Speed1080: 2, MaxPlaces: 8, Sharing: SharingHelps, SharingViewers: 4},
		"n100": {Viewers4K: 4, Viewers1080: 6, Speed4K: 1.11, Speed1080: 1.11, MaxPlaces: 8, Sharing: SharingNoGain},
	}}
	// The N100 alone: every mode leaves sharing off.
	for _, mode := range Modes {
		if p := Preset(mode, []ChainState{n100}, b); p.Release {
			t.Fatalf("%s on the N100: release on", mode)
		}
	}
	// With the RTX, on, and counted there only.
	p := Preset(ModeMax, []ChainState{rtx, n100}, b)
	if !p.Release {
		t.Fatal("max with the RTX: release off")
	}
	est := estimate(p, []ChainState{rtx, n100}, b, 16)
	if est.Viewers4K != 12+4 || len(est.SharingNoGain) != 1 || est.SharingNoGain[0] != "n100" {
		t.Fatalf("estimate: %+v", est)
	}
	// Custom, on where it adds nobody: said, not counted.
	custom := Preset(ModeBalanced, []ChainState{n100}, b)
	custom.Mode, custom.Release = ModeCustom, true
	if est := estimate(custom, []ChainState{n100}, b, 16); est.Viewers4K != 4 || len(est.SharingNoGain) != 1 {
		t.Fatalf("custom: %+v", est)
	}
	// Without a bench: as before, on.
	if p := Preset(ModeBalanced, []ChainState{n100}, nil); !p.Release {
		t.Fatal("no bench: release off")
	}
}

// Eco uses a share of each chain (Policy.Budget): it refuses viewers the
// chain could still take, and its estimate says so.
func TestEcoBudgetRefusesBeyondItsShare(t *testing.T) {
	n100 := igpuChain
	n100.Hardware.MaxEncodes = 8
	n100.Hardware.EncodeCost = func(Spec) float64 { return 0.2 }
	m := benchManager(t, &benchFake{chains: []Chain{n100}, cpus: 16})
	count := func() int {
		m.mu.Lock()
		clear(m.sessions)
		m.mu.Unlock()
		n := 0
		for n <= 20 && admit(m, spec4K("igpu", 15e6)) {
			n++
		}
		return n
	}
	m.SetPolicy(Preset(ModeEco, m.Chains(), nil))
	if p := m.Policy(); p.Budget != EcoBudget {
		t.Fatalf("eco: budget %d", p.Budget)
	}
	if n := count(); n != 3 { // 0.2 each within 0.7
		t.Fatalf("eco: %d", n)
	}
	m.SetPolicy(Preset(ModeBalanced, m.Chains(), nil))
	if n := count(); n != 5 {
		t.Fatalf("balanced: %d", n)
	}
	// An administrator's count is theirs, budget or not.
	p := Preset(ModeEco, m.Chains(), nil)
	p.Mode, p.MaxEncodes = ModeCustom, map[string]int{"igpu": 4}
	m.SetPolicy(p)
	if n := count(); n != 4 {
		t.Fatalf("custom count 4 at 70 %%: %d", n)
	}
	// The estimate within the budget: 8 places by loads, 5 at 70 %.
	rtx := ChainState{Chain: Chain{Hardware: Hardware{Name: "rtx", MaxEncodes: 8}, Kind: "nvidia"}}
	b := &Bench{Chains: map[string]ChainBench{"rtx": {Viewers4K: 8, Viewers1080: 8, Speed4K: 1.56, MaxPlaces: 8, Sharing: SharingNoGain}}}
	eco := Preset(ModeEco, []ChainState{rtx}, b)
	if est := estimate(eco, []ChainState{rtx}, b, 16); est.Viewers4K != 5 {
		t.Fatalf("eco estimate: %+v", est)
	}
	if est := estimate(Preset(ModeBalanced, []ChainState{rtx}, b), []ChainState{rtx}, b, 16); est.Viewers4K != 8 {
		t.Fatalf("balanced estimate: %+v", est)
	}
}

// Release on, a chain the bench found it adds nobody to keeps its places:
// the laptop's Vega beside its RTX.
func TestNoReleaseWhereTheBenchSaysNoGain(t *testing.T) {
	m := benchManager(t, &benchFake{chains: []Chain{gtxChain, igpuChain}, cpus: 16})
	p := Preset(ModeMax, m.Chains(), nil)
	p.Release = true
	m.SetPolicy(p)
	m.SetBench(&Bench{Chains: map[string]ChainBench{
		"gtx":  {Viewers4K: 8, Viewers1080: 8, Speed4K: 1.65, MaxPlaces: 8, Sharing: SharingHelps, SharingViewers: 4},
		"igpu": {Viewers4K: 2, Viewers1080: 6, Speed4K: 1.1, MaxPlaces: 4, Sharing: SharingNoGain},
	}})
	m.mu.Lock()
	gtx, igpu := m.releases("gtx"), m.releases("igpu")
	m.mu.Unlock()
	if !gtx || igpu {
		t.Fatalf("gtx %v igpu %v", gtx, igpu)
	}
	// Without a bench, as before: release where it is on.
	m.SetBench(nil)
	m.mu.Lock()
	igpu = m.releases("igpu")
	m.mu.Unlock()
	if !igpu {
		t.Fatal("no bench: igpu keeps its places")
	}
}
