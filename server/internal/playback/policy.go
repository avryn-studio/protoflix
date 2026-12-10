package playback

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// The power modes of the conversions (ADR 0062): one setting, a mode whose
// values this machine decides (transcoding.Preset) or "custom" with every
// detail chosen by hand. It holds what were three settings (hybrid, the
// release's lead, the placement of ADR 0061), whose routes stay.

// PolicyRunner is a runner with power modes (transcoding.Manager).
type PolicyRunner interface {
	Policy() transcoding.Policy
	SetPolicy(transcoding.Policy)
	// Chains waits for the detection at startup.
	Chains() []transcoding.ChainState
	Estimate(transcoding.Policy) transcoding.Estimate
	SetBench(*transcoding.Bench)
	// RunBench measures this machine (ADR 0062 § 4): long, it waits while
	// someone watches. Fingerprint says what it measured; Benching, that
	// it is under way.
	RunBench(ctx context.Context) (*transcoding.Bench, error)
	Fingerprint() string
	Benching() bool
}

// PolicySettings is the setting as the administration reads and sends it.
type PolicySettings struct {
	// Mode: eco, balanced, max, or custom.
	Mode string `json:"mode"`
	// The placement (ADR 0061 § 6).
	AllCards   bool           `json:"all_cards"`
	Disabled   []string       `json:"disabled"`
	Order      []string       `json:"order"`
	MaxEncodes map[string]int `json:"max_encodes"`
	Reserve    bool           `json:"reserve"`
	Processor  bool           `json:"processor"`
	// Hybrid: beyond a card's room, decoded on the processor and encoded by it.
	Hybrid bool `json:"hybrid"`
	// Release: a conversion far ahead of its player stops and gives its
	// place back; off, each keeps its place to the end.
	Release             bool `json:"release"`
	ReleaseAheadMinutes int  `json:"release_ahead_minutes"`
	// BudgetPercent: the share of what each chain holds this mode uses,
	// transcoding.MinBudget to 100 (transcoding.Policy.Budget); 0 is read as
	// 100.
	BudgetPercent int `json:"budget_percent"`
}

// ModeView is one of the three modes as it would be on this machine.
type ModeView struct {
	Mode     string               `json:"mode"`
	Settings PolicySettings       `json:"settings"`
	Estimate transcoding.Estimate `json:"estimate"`
}

// PolicyView is what the administration shows: the setting in force and
// what it gives, the three modes, and the chains.
type PolicyView struct {
	Settings PolicySettings       `json:"settings"`
	Estimate transcoding.Estimate `json:"estimate"`
	Modes    []ModeView           `json:"modes"`
	Chains   []ChainView          `json:"chains"`
	// DefaultOrder: the preference at equal picture without a choice.
	DefaultOrder []string `json:"default_order"`
	// HybridAvailable: a card here can encode what the processor decodes.
	HybridAvailable bool `json:"hybrid_available"`
	// BenchAt: when the quick bench last measured this machine; nil: never,
	// the figures are estimated from the kind of card.
	BenchAt *time.Time `json:"bench_at"`
	// BenchRunning: the bench is under way (measuring, or waiting for no one
	// to watch). BenchDue: none kept, or the chains, their drivers, FFmpeg or
	// the processor changed since: a new one is coming.
	BenchRunning bool `json:"bench_running"`
	BenchDue     bool `json:"bench_due"`
}

var (
	errBadMode   = &Error{"validation_failed", 422, "mode must be eco, balanced, max or custom"}
	errBadBudget = &Error{"validation_failed", 422, "budget_percent must be between 50 and 100"}
	errNoRunners = &Error{"unavailable", 503, "no conversions on this server"}
)

func settingsOf(p transcoding.Policy) PolicySettings {
	return PolicySettings{Mode: p.Mode, AllCards: p.AllCards, Disabled: nonNil(p.Disabled), Order: nonNil(p.Order), MaxEncodes: nonNilMap(p.MaxEncodes),
		Reserve: p.Reserve, Processor: p.Processor, Hybrid: p.Hybrid, Release: p.Release, ReleaseAheadMinutes: int(p.ReleaseAhead / time.Minute),
		BudgetPercent: budgetPercent(p.Budget)}
}

// budgetPercent: a policy's budget as shown, 100 for all.
func budgetPercent(b int) int {
	if b <= 0 || b >= 100 {
		return 100
	}
	return b
}

func (ps PolicySettings) policy() transcoding.Policy {
	return transcoding.Policy{Mode: ps.Mode, Placement: transcoding.Placement{AllCards: ps.AllCards, Disabled: slices.Clone(ps.Disabled), Order: slices.Clone(ps.Order),
		MaxEncodes: maps.Clone(ps.MaxEncodes), Reserve: ps.Reserve, Processor: ps.Processor},
		Hybrid: ps.Hybrid, Release: ps.Release, ReleaseAhead: time.Duration(ps.ReleaseAheadMinutes) * time.Minute,
		Budget: ps.budget()}
}

// budget: as transcoding.Policy keeps it, 0 for all.
func (ps PolicySettings) budget() int {
	if ps.BudgetPercent <= 0 || ps.BudgetPercent >= 100 {
		return 0
	}
	return ps.BudgetPercent
}

func nonNilMap(m map[string]int) map[string]int {
	if m == nil {
		return map[string]int{}
	}
	return m
}

// samePolicy: the same detail, whatever the mode's name.
func samePolicy(a, b transcoding.Policy) bool {
	x, y := settingsOf(a), settingsOf(b)
	x.Mode, y.Mode = "", ""
	return slices.Equal(x.Disabled, y.Disabled) && slices.Equal(x.Order, y.Order) && maps.Equal(x.MaxEncodes, y.MaxEncodes) &&
		x.AllCards == y.AllCards && x.Reserve == y.Reserve && x.Processor == y.Processor && x.Hybrid == y.Hybrid &&
		x.Release == y.Release && x.ReleaseAheadMinutes == y.ReleaseAheadMinutes && x.BudgetPercent == y.BudgetPercent
}

// resolvePolicy: a named mode is worth what it is on this machine now; a
// custom one, what was chosen.
func resolvePolicy(saved transcoding.Policy, chains []transcoding.ChainState, b *transcoding.Bench) transcoding.Policy {
	if saved.Mode == transcoding.ModeCustom {
		return saved
	}
	return transcoding.Preset(saved.Mode, chains, b)
}

// ApplyPolicy gives the conversions the recorded power mode, at startup. The
// first time, the older settings are carried into it: a server that had
// changed none of them gets the default mode, which is what it had.
func (s *Service) ApplyPolicy(ctx context.Context) error {
	if s.policy == nil {
		return nil
	}
	saved, err := s.store.TranscodePolicy(ctx)
	if err != nil {
		return err
	}
	if saved == nil {
		p, err := s.legacyPolicy(ctx)
		if err != nil {
			return err
		}
		if err := s.store.SetTranscodePolicy(ctx, p, id.ID{}, s.now().UTC()); err != nil {
			return err
		}
		s.log.InfoContext(ctx, "transcoding: power mode set from the older settings", slog.String("mode", p.Mode))
		saved = &p
	}
	bench, err := s.store.TranscodeBench(ctx)
	if err != nil {
		return err
	}
	s.policy.SetBench(bench)
	if saved.Mode == transcoding.ModeCustom {
		s.policy.SetPolicy(*saved)
		return nil
	}
	// A mode's values depend on the chains, known once the detection is done;
	// a choice made meanwhile in the administration wins.
	gen := s.policyGen.Load()
	go func(p transcoding.Policy) {
		resolved := resolvePolicy(p, s.policy.Chains(), bench)
		if s.policyGen.Load() == gen {
			s.policy.SetPolicy(resolved)
		}
	}(*saved)
	return nil
}

// legacyPolicy: the three older settings as one. Unchanged, the default mode.
func (s *Service) legacyPolicy(ctx context.Context) (transcoding.Policy, error) {
	p := transcoding.DefaultPolicy()
	if on, err := s.store.TranscodeHybrid(ctx); err != nil {
		return p, err
	} else if on != nil {
		p.Hybrid = *on
	} else {
		p.Hybrid = s.policy.Policy().Hybrid // as the server's configuration says
	}
	if n, err := s.store.ReleaseAhead(ctx); err != nil {
		return p, err
	} else if n != nil {
		p.ReleaseAhead = time.Duration(*n) * time.Minute
	}
	if pl, err := s.store.TranscodePlacement(ctx); err != nil {
		return p, err
	} else if pl != nil {
		p.Placement = *pl
		p.Placement.Hybrid = false
	}
	if !samePolicy(p, transcoding.DefaultPolicy()) {
		p.Mode = transcoding.ModeCustom
	}
	return p, nil
}

// PolicySettings returns the power mode, what each mode gives here, and the
// chains (admin).
func (s *Service) PolicySettings(ctx context.Context, p identity.Principal) (PolicyView, error) {
	if !p.IsAdmin() {
		return PolicyView{}, ErrForbidden
	}
	if s.policy == nil {
		return PolicyView{}, errNoRunners
	}
	bench, err := s.store.TranscodeBench(ctx)
	if err != nil {
		return PolicyView{}, err
	}
	chains := s.policy.Chains()
	cur := s.policy.Policy()
	pv := s.placementView(true)
	v := PolicyView{Settings: settingsOf(cur), Estimate: s.policy.Estimate(cur), Modes: make([]ModeView, 0, len(transcoding.Modes)),
		Chains: pv.Chains, DefaultOrder: pv.DefaultOrder}
	for _, m := range transcoding.Modes {
		mp := transcoding.Preset(m, chains, bench)
		v.Modes = append(v.Modes, ModeView{Mode: m, Settings: settingsOf(mp), Estimate: s.policy.Estimate(mp)})
	}
	if s.hybrid != nil {
		_, v.HybridAvailable = s.hybrid.HybridState()
	}
	if bench != nil && !bench.At.IsZero() {
		at := bench.At
		v.BenchAt = &at
	}
	v.BenchRunning = s.policy.Benching()
	v.BenchDue = benchDue(bench, s.policy.Fingerprint())
	return v, nil
}

// SetPolicySettings changes the power mode (admin): a mode by its name takes
// this machine's values for it; "custom" takes every detail as sent.
func (s *Service) SetPolicySettings(ctx context.Context, p identity.Principal, set PolicySettings) (PolicyView, error) {
	if !p.IsAdmin() {
		return PolicyView{}, ErrForbidden
	}
	if s.policy == nil {
		return PolicyView{}, errNoRunners
	}
	var next transcoding.Policy
	switch {
	case set.Mode == transcoding.ModeCustom:
		next = set.policy()
		if !validPlacement(next.Placement) {
			return PolicyView{}, errBadPlacement
		}
		if next.ReleaseAhead < transcoding.MinReleaseAhead || next.ReleaseAhead > transcoding.MaxReleaseAhead {
			return PolicyView{}, errBadReleaseAhead
		}
		if set.BudgetPercent != 0 && (set.BudgetPercent < transcoding.MinBudget || set.BudgetPercent > 100) {
			return PolicyView{}, errBadBudget
		}
		if err := s.withinBench(ctx, next.Placement); err != nil {
			return PolicyView{}, err
		}
	case slices.Contains(transcoding.Modes, set.Mode):
		bench, err := s.store.TranscodeBench(ctx)
		if err != nil {
			return PolicyView{}, err
		}
		next = transcoding.Preset(set.Mode, s.policy.Chains(), bench)
	default:
		return PolicyView{}, errBadMode
	}
	if err := s.savePolicy(ctx, p, next); err != nil {
		return PolicyView{}, err
	}
	return s.PolicySettings(ctx, p)
}

// changePolicy applies a change made through an older route: the detail
// changed, the mode becomes custom.
func (s *Service) changePolicy(ctx context.Context, p identity.Principal, change func(*transcoding.Policy)) error {
	cur := s.policy.Policy()
	next := cur
	next.Placement.Disabled, next.Placement.Order, next.Placement.MaxEncodes = slices.Clone(cur.Disabled), slices.Clone(cur.Order), maps.Clone(cur.MaxEncodes)
	change(&next)
	if samePolicy(next, cur) {
		return nil
	}
	next.Mode = transcoding.ModeCustom
	return s.savePolicy(ctx, p, next)
}

func (s *Service) savePolicy(ctx context.Context, p identity.Principal, next transcoding.Policy) error {
	if err := s.store.SetTranscodePolicy(ctx, next, p.AccountID, s.now().UTC()); err != nil {
		return err
	}
	s.policyGen.Add(1)
	s.policy.SetPolicy(next)
	s.log.InfoContext(ctx, "transcoding: power mode changed", slog.String("by", id.Encode(id.Account, p.AccountID)), slog.String("mode", next.Mode),
		slog.Bool("all_cards", next.AllCards), slog.Bool("hybrid", next.Hybrid), slog.Bool("release", next.Release))
	return nil
}
