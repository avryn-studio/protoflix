package transcoding

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// The default mode is the settings before ADR 0062: an update changes nothing.
func TestDefaultPolicyIsTodays(t *testing.T) {
	p := Preset(ModeBalanced, nil, nil)
	if p.Mode != ModeBalanced || p.AllCards || p.Hybrid || !p.Release || p.ReleaseAhead != releaseAhead ||
		!p.Reserve || !p.Processor {
		t.Fatalf("balanced: %+v", p)
	}
	if got := Preset("nonsense", nil, nil); got.Mode != ModeBalanced {
		t.Fatalf("unknown mode: %+v", got)
	}
}

// Eco keeps the thriftiest card alone, an integrated one before a dedicated
// one; max uses everything.
func TestPresetEcoAndMax(t *testing.T) {
	chains := []ChainState{
		{Chain: Chain{Hardware: Hardware{Name: "nvidia:0"}, Kind: "nvidia"}},
		{Chain: Chain{Hardware: Hardware{Name: "vaapi:/dev/dri/renderD129"}, Kind: "vaapi", Integrated: true}},
	}
	eco := Preset(ModeEco, chains, nil)
	if !eco.AllCards || !slices.Equal(eco.Disabled, []string{"nvidia:0"}) || eco.Hybrid || eco.Processor || eco.ReleaseAhead != MinReleaseAhead {
		t.Fatalf("eco: %+v", eco)
	}
	mx := Preset(ModeMax, chains, nil)
	if !mx.AllCards || len(mx.Disabled) != 0 || !mx.Hybrid || !mx.Processor || !mx.Release {
		t.Fatalf("max: %+v", mx)
	}
	// A measured bench changes the choice: the dedicated card, here, costs less.
	b := &Bench{Chains: map[string]ChainBench{
		"nvidia:0":                  {Viewers4K: 4, Viewers1080: 8, WattsBusy: 9, WattsMeasured: true},
		"vaapi:/dev/dri/renderD129": {Viewers4K: 3, Viewers1080: 6, WattsBusy: 14, WattsMeasured: true},
	}}
	if eco := Preset(ModeEco, chains, b); !slices.Equal(eco.Disabled, []string{"vaapi:/dev/dri/renderD129"}) {
		t.Fatalf("eco, measured: %+v", eco)
	}
	// A card the bench found converting nothing is no choice, however thrifty.
	b.Chains["nvidia:0"] = ChainBench{WattsBusy: 9, WattsMeasured: true}
	if eco := Preset(ModeEco, chains, b); !slices.Equal(eco.Disabled, []string{"nvidia:0"}) {
		t.Fatalf("eco, a card converting nothing: %+v", eco)
	}
}

// With a bench, Estimate gives its figures: places times the speed they
// keep when given back ahead, the hybrid ones and their processor share in
// max, the watts measured.
func TestEstimateFromBench(t *testing.T) {
	chains := []ChainState{
		{Chain: Chain{Hardware: Hardware{Name: "nvidia:0", MaxEncodes: 8, HybridDecode: true}, Kind: "nvidia", Capacity: 8}, Room: 8, MaxRuns: 16},
		{Chain: Chain{Hardware: Hardware{Name: "vaapi:1"}, Kind: "vaapi", Integrated: true, Capacity: 3.5}, Room: 3.5, MaxRuns: 4},
	}
	b := &Bench{Chains: map[string]ChainBench{
		"nvidia:0": {Viewers4K: 8, Viewers1080: 8, Speed4K: 1.36, Speed1080: 3, Hybrid4K: 2, CPUShare: 0.1, HybridCPUShare: 0.4,
			WattsIdle: 8, WattsBusy: 70, WattsMeasured: true, Limits: []string{LimitSessions}},
		"vaapi:1":      {Viewers4K: 3, Viewers1080: 6, Speed4K: 1.25, Speed1080: 1.3, CPUShare: 0.05, WattsIdle: 2, WattsBusy: 18, WattsMeasured: true, Limits: []string{LimitDecoder}},
		ChainProcessor: {Viewers4K: 0, Viewers1080: 2, CPUShare: 0.9, WattsBusy: 40, WattsMeasured: true, Limits: []string{LimitCPU}},
	}}
	bal := estimate(Preset(ModeBalanced, chains, b), chains, b, 16)
	// One chain, the first: 8 places, each serving 1.36 viewers.
	if !bal.Measured || bal.Viewers4K != 10 || bal.Viewers1080 != 12 || bal.WattsBusy != 70 || bal.CPUShare != 0.1 ||
		!slices.Equal(bal.Limits, []string{LimitChains, LimitSessions}) {
		t.Fatalf("balanced: %+v", bal)
	}
	mx := estimate(Preset(ModeMax, chains, b), chains, b, 16)
	// (8+2)×1.36 + 3×1.25, and the processor's own two.
	if !mx.Measured || mx.Viewers4K != 13+3 || mx.Viewers1080 != 12+7+2 || mx.WattsBusy != 70+18+40 || mx.WattsIdle != 10 ||
		mx.CPUShare != 1 || slices.Contains(mx.Limits, LimitChains) {
		t.Fatalf("max: %+v", mx)
	}
	off := Preset(ModeMax, chains, b)
	off.Release, off.Processor = false, false
	if est := estimate(off, chains, b, 16); est.Viewers4K != 8+2+3 || est.CPUShare != 0.45 {
		t.Fatalf("max without release nor processor: %+v", est)
	}
}

// A custom count of places beyond the bench's is shown in the estimate,
// counted at the bench's, and Bound brings it down without touching the
// policy given; one within the bench, or a chain not measured, is kept.
func TestPlacesBeyondTheBench(t *testing.T) {
	chains := []ChainState{
		{Chain: Chain{Hardware: Hardware{Name: "nvidia:0", MaxEncodes: 8}, Kind: "nvidia", Capacity: 8}, Room: 8, MaxRuns: 16},
		{Chain: Chain{Hardware: Hardware{Name: "vaapi:1"}, Kind: "vaapi", Integrated: true, Capacity: 3.5}, Room: 3.5, MaxRuns: 4},
	}
	b := &Bench{Chains: map[string]ChainBench{
		"nvidia:0": {Viewers4K: 8, Viewers1080: 8, Speed4K: 1.2, Speed1080: 2, MaxPlaces: 8},
		"vaapi:1":  {Viewers4K: 2, Viewers1080: 6, Speed4K: 1.2, Speed1080: 1.2, MaxPlaces: 6},
	}}
	p := Preset(ModeMax, chains, b)
	p.Mode, p.Release, p.Processor = ModeCustom, false, false
	p.MaxEncodes = map[string]int{"nvidia:0": 12, "vaapi:1": 3, "other": 40}
	est := estimate(p, chains, b, 16)
	if !slices.Equal(est.OverMeasured, []string{"nvidia:0"}) || est.Viewers4K != 8+2 || est.Viewers1080 != 8+3 {
		t.Fatalf("estimate: %+v", est)
	}
	bp, over := Bound(p, b)
	if !slices.Equal(over, []string{"nvidia:0"}) || bp.MaxEncodes["nvidia:0"] != 8 || bp.MaxEncodes["vaapi:1"] != 3 ||
		bp.MaxEncodes["other"] != 40 || p.MaxEncodes["nvidia:0"] != 12 {
		t.Fatalf("bound: %v %v, given %v", over, bp.MaxEncodes, p.MaxEncodes)
	}
	if est := estimate(bp, chains, b, 16); len(est.OverMeasured) != 0 {
		t.Fatalf("bounded, still over: %+v", est)
	}
	if _, over := Bound(p, nil); over != nil {
		t.Fatalf("no bench, bounded: %v", over)
	}
	if got := (ChainBench{Viewers4K: 6, Viewers1080: 5, Hybrid4K: 4}).maxPlaces("nvidia", 3); got != 8 {
		t.Fatalf("nvidia, beyond its sessions: %d", got)
	}
	if got := (ChainBench{Viewers4K: 3, Viewers1080: 5, Hybrid4K: 4}).maxPlaces("vaapi", 2); got != 7 {
		t.Fatalf("vaapi, hybrid ones: %d", got)
	}
	if got := (ChainBench{Viewers4K: 3, Viewers1080: 5}).maxPlaces("vaapi", 8); got != 8 {
		t.Fatalf("below the detection's count: %d", got)
	}
}

// A card whose conversions share one engine gives no place back: its
// places serve as many playbacks, whatever their speed.
func TestReleasedOnASharedEngine(t *testing.T) {
	for _, c := range []struct {
		n      int
		speed  float64
		shared bool
		want   int
	}{
		{8, 1.5, false, 12}, // own encoders: parkedShare
		{8, 1.3, false, 10},
		{4, 1.44, true, 4}, // the N100's iGPU
		{4, 3, true, 4},
		{4, 0, true, 4},
		{4, 0, false, 6}, // unmeasured, its own encoders: parkedShare
	} {
		if got := released(c.n, c.speed, c.shared); got != c.want {
			t.Errorf("released(%d, %v, %v) = %d, want %d", c.n, c.speed, c.shared, got, c.want)
		}
	}
}

// SetPolicy and Policy agree; with Release off, nothing stops ahead, so a
// second playback on a full card is refused rather than lent a place.
func TestSetPolicyRelease(t *testing.T) {
	m, e := releaseManager(t, 1, 1.2, 4*time.Second)
	p := m.Policy()
	if p.Mode != ModeBalanced || !p.Release {
		t.Fatalf("start: %+v", p)
	}
	p.Mode, p.Release, p.ReleaseAhead = ModeCustom, false, 5*time.Minute
	m.SetPolicy(p)
	if got := m.Policy(); got.Mode != ModeCustom || got.Release || got.ReleaseAhead != 5*time.Minute {
		t.Fatalf("after: %+v", got)
	}
	m.SetReleaseAhead(4 * time.Second) // under the bounds only in tests
	m.ahead.Store(int64(4 * time.Second))
	a := id.New()
	if err := m.Start(context.Background(), a, cardSpec()); err != nil {
		t.Fatal(err)
	}
	m.Report(a, 0, false)
	until(t, "no progress", func() bool { in, _ := m.Info(a); return in.Produced >= 3*time.Second })
	if err := m.Start(context.Background(), id.New(), cardSpec()); !errors.Is(err, ErrBusy) {
		t.Fatalf("lent with release off: %v", err)
	}
	if e.run(0).stopped.Load() {
		t.Fatal("stopped ahead with release off")
	}
}

// Estimate without a bench is marked so, and says what bounds it.
func TestEstimateWithoutBench(t *testing.T) {
	chains := []ChainState{{Chain: Chain{Hardware: Hardware{Name: "nvidia:0", MaxEncodes: 8, HybridDecode: true}, Kind: "nvidia", Capacity: 8}, Room: 8, MaxRuns: 16}}
	bal := estimate(Preset(ModeBalanced, chains, nil), chains, nil, 16)
	if bal.Measured || bal.Viewers4K != 12 || !slices.Contains(bal.Limits, LimitSessions) {
		t.Fatalf("balanced: %+v", bal)
	}
	mx := estimate(Preset(ModeMax, chains, nil), chains, nil, 16)
	if mx.Viewers4K <= bal.Viewers4K || mx.CPUShare <= 0 {
		t.Fatalf("max: %+v", mx)
	}
	off := Preset(ModeBalanced, chains, nil)
	off.Release = false
	if est := estimate(off, chains, nil, 16); est.Viewers4K != 8 {
		t.Fatalf("release off: %+v", est)
	}
}

// Before the bench, the estimate adds no hybrid 4K one to a card that counts
// each conversion's share (the N100): the server lets one in only while its
// share still fits, and 4K fills the engine's time first. It showed 9 where
// the server took 8 (2026-12-10).
func TestNoProvisionalHybridOnACostedCard(t *testing.T) {
	cost := func(Spec) float64 { return 0.125 }
	for _, c := range []struct {
		name  string
		cost  func(Spec) float64
		extra int
	}{{"counted", nil, 1}, {"costed", cost, 0}} {
		chains := []ChainState{{Chain: Chain{Hardware: Hardware{Name: "vaapi:0", MaxEncodes: 8, HybridDecode: true, EncodeCost: c.cost},
			Kind: "vaapi", Integrated: true, Capacity: 8}, Room: 8, MaxRuns: 8}}
		p := Preset(ModeMax, chains, nil)
		p.Mode, p.Release, p.Processor, p.Hybrid = ModeCustom, false, false, false
		off := estimate(p, chains, nil, 4)
		p.Hybrid = true
		on := estimate(p, chains, nil, 4)
		if on.Viewers4K != off.Viewers4K+c.extra {
			t.Errorf("%s: %d with hybrid, %d without, want +%d", c.name, on.Viewers4K, off.Viewers4K, c.extra)
		}
		if c.extra == 0 && on.CPUShare != off.CPUShare {
			t.Errorf("%s: processor %.2f with hybrid, %.2f without", c.name, on.CPUShare, off.CPUShare)
		}
	}
}
