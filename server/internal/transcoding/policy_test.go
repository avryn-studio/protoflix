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
		"nvidia:0":                  {WattsBusy: 9, WattsMeasured: true},
		"vaapi:/dev/dri/renderD129": {WattsBusy: 14, WattsMeasured: true},
	}}
	if eco := Preset(ModeEco, chains, b); !slices.Equal(eco.Disabled, []string{"vaapi:/dev/dri/renderD129"}) {
		t.Fatalf("eco, measured: %+v", eco)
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
