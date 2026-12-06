package sqlstore_test

import (
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/transcoding"
)

// fakePolicy stands for the conversions' Manager: it keeps what it is given.
type fakePolicy struct {
	p     transcoding.Policy
	bench *transcoding.Bench
	sets  int
}

func (f *fakePolicy) Policy() transcoding.Policy     { return f.p }
func (f *fakePolicy) SetPolicy(p transcoding.Policy) { f.p = p; f.sets++ }
func (f *fakePolicy) Chains() []transcoding.ChainState {
	return []transcoding.ChainState{{Chain: transcoding.Chain{Hardware: transcoding.Hardware{Name: "nvidia", MaxEncodes: 4}, Kind: "nvidia"}, Enabled: true, Room: 4}}
}
func (f *fakePolicy) Estimate(p transcoding.Policy) transcoding.Estimate {
	n := 4
	if p.AllCards {
		n = 6
	}
	return transcoding.Estimate{Viewers4K: n}
}
func (f *fakePolicy) SetBench(b *transcoding.Bench) { f.bench = b }
func (f *fakePolicy) SetHybrid(on bool)             { f.p.Hybrid = on }
func (f *fakePolicy) HybridState() (bool, bool)     { return f.p.Hybrid, true }
func (f *fakePolicy) ReleaseAhead() time.Duration   { return f.p.ReleaseAhead }
func (f *fakePolicy) SetReleaseAhead(d time.Duration) {
	f.p.ReleaseAhead = d
}

func (e *env) withPolicy(f *fakePolicy) *playback.Service {
	return playback.NewService(e.store, e.cat.Playable, e.signer, playback.Options{AllowExperimental: true, Now: e.clk.now, Policy: f, Hybrid: f})
}

// The older settings are carried into the power mode once: unchanged, the
// default mode; changed, a custom one that keeps them (ADR 0062 § 1).
func TestThePowerModeTakesOverTheOlderSettings(t *testing.T) {
	e := newEnv(t)
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	f := &fakePolicy{p: transcoding.DefaultPolicy()}
	svc := e.withPolicy(f)
	if err := svc.ApplyTranscodeSettings(e.ctx); err != nil {
		t.Fatal(err)
	}
	saved, err := e.store.TranscodePolicy(e.ctx)
	if err != nil || saved == nil || saved.Mode != transcoding.ModeBalanced {
		t.Fatalf("untouched server: %+v, %v", saved, err)
	}

	e2 := newEnv(t)
	if err := e2.store.SetReleaseAhead(e2.ctx, 5, admin.AccountID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e2.store.SetTranscodeHybrid(e2.ctx, true, admin.AccountID, time.Now()); err != nil {
		t.Fatal(err)
	}
	f2 := &fakePolicy{p: transcoding.DefaultPolicy()}
	if err := e2.withPolicy(f2).ApplyTranscodeSettings(e2.ctx); err != nil {
		t.Fatal(err)
	}
	if f2.p.Mode != transcoding.ModeCustom || !f2.p.Hybrid || f2.p.ReleaseAhead != 5*time.Minute || !f2.p.Release {
		t.Fatalf("changed server: %+v", f2.p)
	}
}

// A mode takes this machine's values; a detail changed makes it custom, by
// the new route or an older one, which still reads as before (ADR 0062 § 5).
func TestAPowerModeIsChosenOrMadeByHand(t *testing.T) {
	e := newEnv(t)
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	f := &fakePolicy{p: transcoding.DefaultPolicy()}
	svc := e.withPolicy(f)
	if _, err := svc.PolicySettings(e.ctx, e.alice); err == nil {
		t.Fatal("an adult read the power mode")
	}
	v, err := svc.PolicySettings(e.ctx, admin)
	if err != nil || v.Settings.Mode != transcoding.ModeBalanced || len(v.Modes) != 3 || v.Modes[2].Estimate.Viewers4K != 6 || v.BenchAt != nil {
		t.Fatalf("view: %+v, %v", v, err)
	}
	if _, err := svc.SetPolicySettings(e.ctx, admin, playback.PolicySettings{Mode: "turbo"}); err == nil {
		t.Fatal("an unknown mode was taken")
	}
	if _, err := svc.SetPolicySettings(e.ctx, admin, playback.PolicySettings{Mode: transcoding.ModeCustom, Release: true, ReleaseAheadMinutes: 40}); err == nil {
		t.Fatal("a lead of 40 minutes was taken")
	}
	if v, err = svc.SetPolicySettings(e.ctx, admin, playback.PolicySettings{Mode: transcoding.ModeMax}); err != nil || v.Settings.Mode != transcoding.ModeMax || !f.p.AllCards || !f.p.Hybrid {
		t.Fatalf("max: %+v, %+v, %v", v.Settings, f.p, err)
	}
	// An older route: the TV and the phone read hybrid_decode and release_ahead_minutes.
	off := false
	set, err := svc.SetTranscodeSettings(e.ctx, admin, playback.TranscodeChange{HybridDecode: &off})
	if err != nil || set.HybridDecode || f.p.Mode != transcoding.ModeCustom || !f.p.AllCards {
		t.Fatalf("older route: %+v, %+v, %v", set, f.p, err)
	}
	if set.ReleaseAheadMinutes != 10 {
		t.Fatalf("release ahead read back: %d", set.ReleaseAheadMinutes)
	}
	// By hand, everything: release off keeps each conversion's place to the end.
	custom := playback.PolicySettings{Mode: transcoding.ModeCustom, AllCards: true, Disabled: []string{"vaapi:/dev/dri/renderD129"},
		MaxEncodes: map[string]int{"nvidia": 3}, Reserve: false, Processor: false, Hybrid: true, Release: false, ReleaseAheadMinutes: 12}
	if v, err = svc.SetPolicySettings(e.ctx, admin, custom); err != nil || v.Settings.Release || v.Settings.ReleaseAheadMinutes != 12 || v.Settings.MaxEncodes["nvidia"] != 3 {
		t.Fatalf("custom: %+v, %v", v.Settings, err)
	}
	saved, err := e.store.TranscodePolicy(e.ctx)
	if err != nil || saved.Mode != transcoding.ModeCustom || saved.Release || saved.Disabled[0] != "vaapi:/dev/dri/renderD129" {
		t.Fatalf("kept: %+v, %v", saved, err)
	}
	// Restarted, a custom one is given as it was.
	f2 := &fakePolicy{p: transcoding.DefaultPolicy()}
	if err := e.withPolicy(f2).ApplyTranscodeSettings(e.ctx); err != nil || f2.p.Mode != transcoding.ModeCustom || !f2.p.Hybrid || f2.p.Release {
		t.Fatalf("after a restart: %+v, %v", f2.p, err)
	}
}
