package sqlstore_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/transcoding"
)

// fakePolicy stands for the conversions' Manager: it keeps what it is given.
// mu, as the Manager's: a mode's values are applied in the background.
type fakePolicy struct {
	mu      sync.Mutex
	p       transcoding.Policy
	bench   *transcoding.Bench
	sets    int
	fp      string
	benched int
	running bool
}

// RunBench measures a machine with one chain holding 5 places.
func (f *fakePolicy) RunBench(context.Context) (*transcoding.Bench, error) {
	f.benched++
	return &transcoding.Bench{Fingerprint: f.Fingerprint(), At: time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC),
		Chains: map[string]transcoding.ChainBench{"nvidia": {Viewers4K: 5, Viewers1080: 5, MaxPlaces: 5}}}, nil
}
func (f *fakePolicy) Fingerprint() string {
	if f.fp == "" {
		return "ffmpeg 9.1 | cpu test ×8 | nvidia"
	}
	return f.fp
}
func (f *fakePolicy) Benching() bool { return f.running }

func (f *fakePolicy) Policy() transcoding.Policy {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.p
}
func (f *fakePolicy) SetPolicy(p transcoding.Policy) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.p = p
	f.sets++
}

// waitSet returns once the policy has been given n times.
func (f *fakePolicy) waitSet(t *testing.T, n int) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		f.mu.Lock()
		done := f.sets >= n
		f.mu.Unlock()
		if done {
			return
		}
	}
	t.Fatal("the mode never reached the conversions")
}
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
func (f *fakePolicy) SetHybrid(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.p.Hybrid = on
}
func (f *fakePolicy) HybridState() (bool, bool)   { return f.Policy().Hybrid, true }
func (f *fakePolicy) ReleaseAhead() time.Duration { return f.Policy().ReleaseAhead }
func (f *fakePolicy) SetReleaseAhead(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.p.ReleaseAhead = d
}

func (e *env) withPolicy(f *fakePolicy) *playback.Service {
	return playback.NewService(e.store, e.cat.Playable, e.signer, playback.Options{AllowExperimental: true, Now: e.clk.now, Policy: f, Hybrid: f})
}

// The quick bench (ADR 0062 § 4): due until a bench of this machine is kept,
// then not until the machine changes; kept, it reaches the conversions, a
// named mode takes it, and a custom mode beyond its places is refused.
func TestTheQuickBenchIsKeptAndBounds(t *testing.T) {
	e := newEnv(t)
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	f := &fakePolicy{p: transcoding.DefaultPolicy()}
	svc := e.withPolicy(f)
	if err := svc.ApplyTranscodeSettings(e.ctx); err != nil {
		t.Fatal(err)
	}
	f.waitSet(t, 1)
	if due, err := svc.BenchDue(e.ctx); err != nil || !due {
		t.Fatalf("never measured, not due: %v %v", due, err)
	}
	v, err := svc.PolicySettings(e.ctx, admin)
	if err != nil || !v.BenchDue || v.BenchAt != nil || v.BenchRunning {
		t.Fatalf("before: %+v, %v", v, err)
	}
	sets := f.sets
	if err := svc.RunBench(e.ctx); err != nil {
		t.Fatal(err)
	}
	if f.benched != 1 || f.bench == nil || f.bench.Chains["nvidia"].MaxPlaces != 5 || f.sets == sets {
		t.Fatalf("not given to the conversions: %+v", f)
	}
	if kept, err := e.store.TranscodeBench(e.ctx); err != nil || kept == nil || kept.Fingerprint != f.Fingerprint() {
		t.Fatalf("not kept: %+v, %v", kept, err)
	}
	if due, err := svc.BenchDue(e.ctx); err != nil || due {
		t.Fatalf("measured, still due: %v %v", due, err)
	}
	f.running = true
	if v, err = svc.PolicySettings(e.ctx, admin); err != nil || v.BenchDue || v.BenchAt == nil || !v.BenchRunning {
		t.Fatalf("after: %+v, %v", v, err)
	}
	// Places beyond the bench's: refused; within: kept.
	over := playback.PolicySettings{Mode: transcoding.ModeCustom, AllCards: true, MaxEncodes: map[string]int{"nvidia": 6}, Release: true, ReleaseAheadMinutes: 10}
	var perr *playback.Error
	if _, err := svc.SetPolicySettings(e.ctx, admin, over); !errors.As(err, &perr) || perr.Status != 422 {
		t.Fatalf("beyond the bench: %v", err)
	}
	if _, err := svc.SetPlacementSettings(e.ctx, admin, transcoding.Placement{AllCards: true, MaxEncodes: map[string]int{"nvidia": 6}}); !errors.As(err, &perr) || perr.Status != 422 {
		t.Fatalf("beyond the bench, by the older route: %v", err)
	}
	over.MaxEncodes["nvidia"] = 5
	if _, err := svc.SetPolicySettings(e.ctx, admin, over); err != nil {
		t.Fatalf("within the bench: %v", err)
	}
	// The share of each chain the mode uses (ADR 0062): 50 to 100 %.
	over.BudgetPercent = 40
	if _, err := svc.SetPolicySettings(e.ctx, admin, over); !errors.As(err, &perr) || perr.Status != 422 {
		t.Fatalf("budget 40 %%: %v", err)
	}
	over.BudgetPercent = 80
	if v, err := svc.SetPolicySettings(e.ctx, admin, over); err != nil || v.Settings.BudgetPercent != 80 {
		t.Fatalf("budget 80 %%: %+v, %v", v.Settings, err)
	}
	if v, err := svc.SetPolicySettings(e.ctx, admin, playback.PolicySettings{Mode: transcoding.ModeEco}); err != nil || v.Settings.BudgetPercent != transcoding.EcoBudget {
		t.Fatalf("eco's budget: %+v, %v", v.Settings, err)
	}
	// Another FFmpeg or driver: due again.
	f.fp = "ffmpeg 9.2 | cpu test ×8 | nvidia"
	if due, err := svc.BenchDue(e.ctx); err != nil || !due {
		t.Fatalf("machine changed, not due: %v %v", due, err)
	}
}

// "Remesurer" queues the bench: administrators only, and a queue needed.
func TestStartBench(t *testing.T) {
	e := newEnv(t)
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	f := &fakePolicy{p: transcoding.DefaultPolicy()}
	if _, err := e.withPolicy(f).StartBench(e.ctx, admin); err == nil {
		t.Fatal("queued without a queue")
	}
	queued := 0
	svc := playback.NewService(e.store, e.cat.Playable, e.signer, playback.Options{Now: e.clk.now, Policy: f, Hybrid: f,
		EnqueueBench: func(context.Context) (string, error) { queued++; return "job_1", nil }})
	if _, err := svc.StartBench(e.ctx, e.alice); err == nil || queued != 0 {
		t.Fatal("an adult started the bench")
	}
	if j, err := svc.StartBench(e.ctx, admin); err != nil || j != "job_1" || queued != 1 {
		t.Fatalf("start: %q %v", j, err)
	}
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
