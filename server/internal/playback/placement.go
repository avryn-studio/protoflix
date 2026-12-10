package playback

import (
	"context"
	"slices"
	"unicode/utf8"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/transcoding"
)

// The administrator's choices for several chains (ADR 0061 § 6): kept in the
// database, given to the runner at startup and on each change.

// placementSetter is a runner whose placement can be changed.
type placementSetter interface {
	SetPlacement(transcoding.Placement)
}

// PlacementView is what the administration shows: the choices, and every
// chain as it stands.
type PlacementView struct {
	// Saved: chosen in the administration; false: the defaults.
	Saved    bool                  `json:"saved"`
	Settings transcoding.Placement `json:"settings"`
	// DefaultOrder: the preference at equal picture without a choice.
	DefaultOrder []string    `json:"default_order"`
	Chains       []ChainView `json:"chains"`
}

// ChainView is one chain for the administration.
type ChainView struct {
	Name       string   `json:"name"`
	Label      string   `json:"label"`
	Kind       string   `json:"kind"`
	Driver     string   `json:"driver,omitempty"`
	Integrated bool     `json:"integrated"`
	Enabled    bool     `json:"enabled"`
	Abilities  []string `json:"abilities"`
	Exclusives []string `json:"exclusives"`
	// Capacity in loads (a 4K film at 24 images a second is 1); null when
	// the administrator set a count of conversions instead.
	Capacity *float64 `json:"capacity"`
	MaxRuns  int      `json:"max_runs"`
	// MeasuredMaxEncodes: the count measured for this kind of card.
	MeasuredMaxEncodes int     `json:"measured_max_encodes"`
	Load               float64 `json:"load"`
	Runs               int     `json:"runs"`
	Hybrid             int     `json:"hybrid"`
	MemoryUsedBytes    int64   `json:"memory_used_bytes"`
	MemoryBudgetBytes  int64   `json:"memory_budget_bytes,omitempty"`
	SystemMemory       bool    `json:"system_memory"`
	FreeSystemBytes    int64   `json:"free_system_bytes,omitempty"`
	Awake              bool    `json:"awake"`
	HybridDecode       bool    `json:"hybrid_decode"`
	// MaxPlaces: the most conversions the quick bench measured it holding,
	// the most max_encodes may give it (ADR 0062); 0: not measured.
	MaxPlaces int `json:"max_places"`
	// Sharing: the bench's verdict on giving places back ahead here, helps or
	// no_gain ("": not measured); SharingViewers: the viewers it adds.
	Sharing        string `json:"sharing,omitempty"`
	SharingViewers int    `json:"sharing_viewers,omitempty"`
}

var errBadPlacement = &Error{"bad_request", 400, "placement: at most 16 chains named, of 1 to 128 characters, and 1 to 64 conversions each"}

// LoadPlacement gives the runner what the administrator chose, at startup.
func (s *Service) LoadPlacement(ctx context.Context) error {
	if s.policy != nil {
		return nil // given with the power mode (ApplyPolicy, ADR 0062)
	}
	ps, ok := s.runner.(placementSetter)
	if !ok {
		return nil
	}
	p, err := s.store.TranscodePlacement(ctx)
	if err != nil || p == nil {
		return err
	}
	ps.SetPlacement(*p)
	return nil
}

// PlacementSettings returns the choices and the chains (admin).
func (s *Service) PlacementSettings(ctx context.Context, p identity.Principal) (PlacementView, error) {
	if !p.IsAdmin() {
		return PlacementView{}, ErrForbidden
	}
	if s.policy != nil {
		// Saved: chosen by hand, the power mode custom (ADR 0062).
		return s.placementView(s.policy.Policy().Mode == transcoding.ModeCustom), nil
	}
	saved, err := s.store.TranscodePlacement(ctx)
	if err != nil {
		return PlacementView{}, err
	}
	return s.placementView(saved != nil), nil
}

// SetPlacementSettings keeps new choices and applies them from the next
// conversion on (admin).
func (s *Service) SetPlacementSettings(ctx context.Context, p identity.Principal, set transcoding.Placement) (PlacementView, error) {
	if !p.IsAdmin() {
		return PlacementView{}, ErrForbidden
	}
	if !validPlacement(set) {
		return PlacementView{}, errBadPlacement
	}
	if s.policy != nil {
		if err := s.withinBench(ctx, set); err != nil {
			return PlacementView{}, err
		}
		// Through the power mode (ADR 0062): a change makes it custom.
		if err := s.changePolicy(ctx, p, func(pol *transcoding.Policy) {
			pol.Placement = set
			pol.Placement.Hybrid = false
		}); err != nil {
			return PlacementView{}, err
		}
		return s.placementView(true), nil
	}
	if err := s.store.SetTranscodePlacement(ctx, set, p.AccountID, s.now().UTC()); err != nil {
		return PlacementView{}, err
	}
	if ps, ok := s.runner.(placementSetter); ok {
		ps.SetPlacement(set)
	}
	return s.placementView(true), nil
}

func validPlacement(p transcoding.Placement) bool {
	name := func(n string) bool { return n != "" && utf8.RuneCountInString(n) <= 128 }
	if len(p.Disabled) > 16 || len(p.Order) > 16 || len(p.MaxEncodes) > 16 {
		return false
	}
	for _, n := range append(slices.Clone(p.Disabled), p.Order...) {
		if !name(n) {
			return false
		}
	}
	for n, v := range p.MaxEncodes {
		if !name(n) || v < 1 || v > 64 {
			return false
		}
	}
	return true
}

func (s *Service) placementView(saved bool) PlacementView {
	pl, ok := s.runner.(Placer)
	if !ok {
		return PlacementView{Saved: saved, Chains: []ChainView{}, DefaultOrder: []string{}}
	}
	set := pl.Placement()
	chains := pl.Chains()
	def := set
	def.Order = nil
	v := PlacementView{Saved: saved, Settings: set, DefaultOrder: preference(chains, def), Chains: make([]ChainView, 0, len(chains))}
	for _, c := range chains {
		name := c.Hardware.Name
		if c.Kind == transcoding.ChainProcessor {
			name = transcoding.ChainProcessor
		}
		cv := ChainView{Name: name, Label: c.Label, Kind: c.Kind, Driver: c.Driver, Integrated: c.Integrated, Enabled: c.Enabled,
			Abilities: nonNil(transcoding.Abilities(c.Hardware)), Exclusives: nonNil(c.Exclusives), MaxRuns: c.MaxRuns,
			MeasuredMaxEncodes: c.Hardware.MaxEncodes, Load: c.Load, Runs: c.Runs, Hybrid: c.Hybrid, MemoryUsedBytes: c.Memory,
			MemoryBudgetBytes: c.MemoryBudget, SystemMemory: c.SystemMemory, FreeSystemBytes: c.FreeSystem, Awake: c.Awake,
			HybridDecode: c.Hardware.HybridDecode, MaxPlaces: c.MaxPlaces, Sharing: c.Sharing, SharingViewers: c.SharingViewers}
		if c.Room < 1e300 {
			r := c.Room
			cv.Capacity = &r
		}
		v.Chains = append(v.Chains, cv)
	}
	return v
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
