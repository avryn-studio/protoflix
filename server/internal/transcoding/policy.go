package transcoding

import (
	"math"
	"runtime"
	"slices"
	"time"
)

// Power modes (ADR 0062): one setting for where conversions run, named by a
// mode whose values this machine's chains and bench decide (Preset), or
// "custom" once a detail is changed by hand. The settings keep the mode's
// name, not its values, so that a version refining a mode applies itself.
const (
	ModeEco      = "eco"
	ModeBalanced = "balanced"
	ModeMax      = "max"
	ModeCustom   = "custom"
)

// Modes are the three a user picks from, in the order shown.
var Modes = []string{ModeEco, ModeBalanced, ModeMax}

// Policy is the administrator's choice in force (ADR 0062 § 3).
type Policy struct {
	Mode string `json:"mode"`
	// Placement: which chains, their order and places, the reserve, the
	// processor alone (ADR 0061). Its own Hybrid is left out: Policy.Hybrid.
	Placement
	// Hybrid: decoded on the processor and encoded by a card, with one card
	// as with all.
	Hybrid bool `json:"hybrid"`
	// Release: a card's conversion far ahead of its player stops and gives
	// its place back, or lends it. Off: each keeps its place to the end.
	Release bool `json:"release"`
	// ReleaseAhead: how far ahead, within MinReleaseAhead and MaxReleaseAhead.
	ReleaseAhead time.Duration `json:"release_ahead"`
	// Budget: the share, in percent, of what each chain holds that this mode
	// uses (MinBudget to 100; 0: all of it). Where the bench measured each
	// conversion's cost, of the chain's time; elsewhere, of its places. A
	// viewer beyond it is refused: what the chain, and the server, consume
	// follows (ADR 0062). The administrator's count of places is not scaled.
	Budget int `json:"budget,omitempty"`
}

// The engine budgets: eco's, and the least one may choose.
const (
	EcoBudget = 70
	MinBudget = 50
)

// budgetShare: a budget as a share, 1 for 0 (all).
func budgetShare(percent int) float64 {
	if percent <= 0 || percent >= 100 {
		return 1
	}
	return float64(max(percent, MinBudget)) / 100
}

// scaled: n places within a budget's share, one at least where there was one.
func scaled(n int, share float64) int {
	if n <= 0 || share >= 1 {
		return n
	}
	return max(int(float64(n)*share+1e-9), 1)
}

// Estimate is what a policy gives and costs on this machine (ADR 0062 § 3).
type Estimate struct {
	// Viewers4K: playbacks "4K HDR10 HEVC → 1080p" served together without
	// waiting; Viewers1080: "1080p H.264 → 1080p at a lower bitrate".
	Viewers4K   int `json:"viewers_4k"`
	Viewers1080 int `json:"viewers_1080"`
	// Viewers4KTypical, Viewers1080Typical: the same of a typical film
	// (typical4KRate, typical1080Rate), where Viewers4K and Viewers1080 are
	// of a heavy one (a 4K remux, heavy4KRate): the range a chain's measured
	// Cost gives. Equal to them without it.
	Viewers4KTypical   int `json:"viewers_4k_typical"`
	Viewers1080Typical int `json:"viewers_1080_typical"`
	// WattsIdle and WattsBusy: the chains in use, idle and at this mode's
	// full load.
	WattsIdle float64 `json:"watts_idle"`
	WattsBusy float64 `json:"watts_busy"`
	// CPUShare: the processor's share taken at full load, 0 to 1.
	CPUShare float64 `json:"cpu_share"`
	// Limits: what bounds the mode (LimitDecoder, LimitSessions…).
	Limits []string `json:"limits,omitempty"`
	// Measured: from this machine's bench; false, from the kind of card.
	Measured bool `json:"measured"`
	// SharingNoGain: the chains, by name, where p gives places back ahead
	// though the bench measured that it adds no viewer there
	// (ChainBench.Sharing).
	SharingNoGain []string `json:"sharing_no_gain,omitempty"`
	// OverMeasured: the chains, by name, whose MaxEncodes goes beyond the
	// places the bench measured them holding (ChainBench.MaxPlaces). SetPolicy
	// brings them back to it.
	OverMeasured []string `json:"over_measured,omitempty"`
}

// What bounds a mode, for Estimate.Limits.
const (
	LimitDecoder  = "decoder"        // the card's video decoder (NVDEC, VCN, VDBOX)
	LimitSessions = "nvenc_sessions" // a consumer Nvidia card opens 8 encoders
	LimitCPU      = "cpu"
	LimitMemory   = "memory" // the system's, for integrated cards
	LimitVRAM     = "vram"
	LimitChains   = "chains" // the mode uses fewer chains than the machine has
)

// Bench is the quick bench's result, kept in the settings with its
// fingerprint (ADR 0062 § 4).
type Bench struct {
	// Fingerprint: chains' names, drivers, our FFmpeg's version, the
	// processor's model and logical count. Another one asks for a new bench.
	Fingerprint string    `json:"fingerprint"`
	At          time.Time `json:"at"`
	// Chains: by chain name (ChainProcessor included).
	Chains map[string]ChainBench `json:"chains"`
}

// ChainBench is one chain as measured: conversions of each reference source
// kept together at 1.2 times real time or more.
type ChainBench struct {
	Viewers4K   int `json:"viewers_4k"`
	Viewers1080 int `json:"viewers_1080"`
	// Hybrid4K: more 4K ones decoded on the processor and encoded here.
	Hybrid4K int `json:"hybrid_4k,omitempty"`
	// WattsIdle and WattsBusy: read on the machine when WattsMeasured.
	WattsIdle     float64 `json:"watts_idle"`
	WattsBusy     float64 `json:"watts_busy"`
	WattsMeasured bool    `json:"watts_measured"`
	// CPUShare: of the processor at Viewers4K; HybridCPUShare: with
	// Hybrid4K beside them.
	CPUShare       float64  `json:"cpu_share"`
	HybridCPUShare float64  `json:"hybrid_cpu_share,omitempty"`
	Limits         []string `json:"limits,omitempty"`
	// Speed4K and Speed1080: the slowest conversion's speed at Viewers4K and
	// Viewers1080, in times real time: how many times its places a chain
	// serves when they are given back ahead (parkedShare at most).
	Speed4K   float64 `json:"speed_4k,omitempty"`
	Speed1080 float64 `json:"speed_1080,omitempty"`
	// MaxPlaces: the most conversions the chain holds together: those it
	// held of either source, hybrid ones included, or of a typical film by
	// its Cost, and never fewer than the detection's count; never above a
	// consumer Nvidia card's 8 sessions. The most Placement.MaxEncodes may
	// give it. 0 when it converts nothing.
	MaxPlaces int `json:"max_places"`
	// Sharing: whether giving places back ahead (Policy.Release) serves
	// more viewers on this chain: SharingHelps when its count is bound by
	// something else than its engine's time (sessions, memory) and each
	// conversion still runs well ahead at that count; SharingNoGain when
	// the engine's time runs out first (the N100: stopped ahead, a
	// conversion still needs all its time later). "" when not measured.
	// SharingViewers: the viewers it adds, at Viewers4K (else Viewers1080).
	Sharing        string `json:"sharing,omitempty"`
	SharingViewers int    `json:"sharing_viewers,omitempty"`
	// HybridMeasured: Hybrid4K was measured, the card full of its own beside
	// them; the chain then takes no more hybrid ones than that, 0 included.
	HybridMeasured bool `json:"hybrid_measured,omitempty"`
	// Most4K, Most1080: what bounds each source's count beside the chain's
	// time (sessions, memory): the model's counts stay within them.
	Most4K   int `json:"most_4k,omitempty"`
	Most1080 int `json:"most_1080,omitempty"`
	// Cost: what each conversion costs the chain, film by film; nil where
	// not measured (the processor, a chain without a card decoder's
	// figures, a bench before 2026-12-10).
	Cost *CostModel `json:"cost,omitempty"`
}

// ChainBench.Sharing's verdicts.
const (
	SharingHelps  = "helps"
	SharingNoGain = "no_gain"
)

// sharingOf: the verdict for a chain that held n conversions of a source, at
// most most, the slowest at speed; costed: its card says what each costs
// (Hardware.EncodeCost), one engine for all.
func sharingOf(n, most int, speed float64, costed bool) (string, int) {
	if n <= 0 {
		return "", 0
	}
	if costed || n < most {
		return SharingNoGain, 0 // its engine's time ran out before its places
	}
	if gain := released(n, speed, false) - n; gain >= 1 {
		return SharingHelps, gain
	}
	return SharingNoGain, 0
}

// sharingHelps: some chain p uses gains viewers by sharing; known: one at
// least was measured.
func sharingHelps(p Policy, chains []ChainState, b *Bench) (helps, known bool) {
	for _, c := range usedChains(p, chains) {
		if cb, ok := benchOf(b, c.Hardware.Name); ok && cb.Sharing != "" {
			known = true
			helps = helps || cb.Sharing == SharingHelps
		}
	}
	return helps, known
}

// A heavy 4K remux and a typical film (ADR 0062 § 3, Estimate's range).
const (
	heavy4KRate     = 50e6
	typical4KRate   = 15e6
	heavy1080Rate   = 20e6
	typical1080Rate = 8e6
)

// maxPlaces: what ChainBench.MaxPlaces says for a chain of this kind whose
// detection counts encodes.
func (cb ChainBench) maxPlaces(kind string, encodes int) int {
	n := max(cb.Viewers1080, cb.Viewers4K+cb.Hybrid4K)
	if n == 0 {
		return 0
	}
	n = max(n, encodes, cb.modelViewers(Bench4K, typical4KRate, keepNoRelease), cb.modelViewers(Bench1080, typical1080Rate, keepNoRelease))
	if kind == "nvidia" {
		n = min(n, nvidiaSessions)
	}
	return n
}

// modelViewers: by its Cost, how many conversions of src at rate the chain
// holds at keep, within what else bounds them (Most4K, Most1080); 0 where
// the model does not know them.
func (cb ChainBench) modelViewers(src BenchSource, rate int64, keep float64) int {
	most := cb.Most4K
	if src.Codec != Bench4K.Codec {
		most = cb.Most1080
	}
	s, ok := cb.Cost.Share(cb.Cost.spec(src, rate))
	if !ok || s <= 0 || most <= 0 {
		return 0
	}
	return min(int(1/(s*keep)+costSlack), most)
}

// MaxPlaces: the places the bench measured a chain holding; 0 when there
// is no bench or the chain was not measured.
func (b *Bench) MaxPlaces(chain string) int {
	cb, ok := benchOf(b, chain)
	if !ok {
		return 0
	}
	return cb.MaxPlaces
}

// Bound keeps a policy within what the bench measured: each chain's
// MaxEncodes at most its MaxPlaces. It returns the chains it brought down.
// Without a bench, or for a chain the bench did not measure, p is kept.
func Bound(p Policy, b *Bench) (Policy, []string) {
	var over []string
	for name, n := range p.MaxEncodes {
		if most := b.MaxPlaces(name); most > 0 && n > most {
			over = append(over, name)
		}
	}
	if len(over) == 0 {
		return p, nil
	}
	slices.Sort(over)
	p.Placement = clonePlacement(p.Placement)
	for _, name := range over {
		p.MaxEncodes[name] = b.MaxPlaces(name)
	}
	return p, over
}

// DefaultPolicy is "balanced": exactly the settings before ADR 0062, so that
// an update changes nothing.
func DefaultPolicy() Policy {
	return Policy{Mode: ModeBalanced, Placement: DefaultPlacement(), Release: true, ReleaseAhead: releaseAhead}
}

// Preset is what a mode is worth on this machine. Pure: no I/O. b may be nil
// (no bench yet). An unknown mode gives the default.
func Preset(mode string, chains []ChainState, b *Bench) Policy {
	p := DefaultPolicy()
	switch mode {
	case ModeEco:
		// One chain, the least hungry at equal picture: an integrated card
		// before a dedicated one; places given back early so the card sleeps.
		p.Mode = ModeEco
		p.Placement = Placement{Reserve: true}
		if c, ok := thriftiest(chains, b); ok {
			p.AllCards = true
			for _, o := range chains {
				if o.Hardware.Name != c && o.Hardware.Name != ChainProcessor && o.Hardware.Name != "" {
					p.Disabled = append(p.Disabled, o.Hardware.Name)
				}
			}
			p.Order = []string{c}
		}
		p.ReleaseAhead = MinReleaseAhead
		p.Budget = EcoBudget
	case ModeMax:
		p.Mode = ModeMax
		p.Placement = Placement{AllCards: true, Reserve: true, Processor: true}
		p.Hybrid = true
	}
	if helps, known := sharingHelps(p, chains, b); known && !helps {
		// Measured: places given back ahead serve nobody more on these
		// chains, they only delay work (ADR 0062).
		p.Release = false
	}
	return p
}

// thriftiest: the hardware chain using the fewest watts at full load,
// measured or by kind; integrated first at equal watts. One the bench found
// converting neither source is no choice.
func thriftiest(chains []ChainState, b *Bench) (string, bool) {
	best, bestW := "", math.Inf(1)
	for _, c := range chains {
		name := c.Hardware.Name
		if name == "" || name == ChainProcessor || c.Kind == ChainProcessor {
			continue
		}
		if cb, ok := benchOf(b, name); ok && cb.Viewers4K == 0 && cb.Viewers1080 == 0 {
			continue
		}
		w := chainWatts(c, b).busy
		if c.Integrated {
			w -= 0.5
		}
		if w < bestW {
			best, bestW = name, w
		}
	}
	return best, best != ""
}

type watts struct{ idle, busy float64 }

// chainWatts: from the bench when measured, else by kind of card
// (provisional figures, replaced by the bench's).
func chainWatts(c ChainState, b *Bench) watts {
	if b != nil {
		if cb, ok := b.Chains[c.Hardware.Name]; ok && cb.WattsMeasured {
			return watts{cb.WattsIdle, cb.WattsBusy}
		}
	}
	switch {
	case c.Kind == ChainProcessor:
		return watts{0, 45}
	case c.Integrated:
		return watts{1, 15}
	case c.Kind == "nvidia":
		return watts{10, 75}
	default:
		return watts{8, 60}
	}
}

// Policy is the choice in force.
func (m *Manager) Policy() Policy {
	m.mu.Lock()
	p := Policy{Mode: m.mode, Placement: clonePlacement(m.place)}
	m.mu.Unlock()
	p.Placement.Hybrid = false
	p.Hybrid = m.hybrid.Load()
	p.Release = m.release.Load()
	p.ReleaseAhead = m.ReleaseAhead()
	p.Budget = int(m.budget.Load())
	return p
}

// SetPolicy changes it at once, for the conversions that start from now on;
// those running are not touched. A chain's MaxEncodes beyond what the bench
// measured it holding is brought down to it (Bound, in SetPlacement).
func (m *Manager) SetPolicy(p Policy) {
	m.mu.Lock()
	m.mode = p.Mode
	m.mu.Unlock()
	m.release.Store(p.Release)
	m.budget.Store(int32(p.Budget))
	m.SetReleaseAhead(p.ReleaseAhead)
	m.hybrid.Store(p.Hybrid)
	pl := p.Placement
	pl.Hybrid = false
	m.SetPlacement(pl) // times the processor when hybrid or the processor asks it
}

// Estimate is what p gives and costs here: from the bench when there is one
// (SetBench), else from each chain's measured capacity and kind.
func (m *Manager) Estimate(p Policy) Estimate {
	m.mu.Lock()
	b := m.bench
	m.mu.Unlock()
	return estimate(p, m.Chains(), b, runtime.NumCPU())
}

// SetBench gives the Manager the bench kept in the settings (nil: none).
// A chain's MaxEncodes in force beyond what it measured is brought down to
// it, as SetPolicy does.
func (m *Manager) SetBench(b *Bench) {
	m.mu.Lock()
	m.bench = b
	m.boundHybrid()
	if bp, over := Bound(Policy{Placement: m.place}, b); len(over) > 0 {
		m.place.MaxEncodes = bp.MaxEncodes
	}
	m.mu.Unlock()
}

// boundHybrid, under mu: the hybrid ones the bench measured on the card. Asked
// for again once the detection has named it: at startup, the bench kept in the
// settings comes first.
func (m *Manager) boundHybrid() {
	m.hybridBench.Store(-1)
	if n, ok := m.benchHybrid(m.hardware.Name); ok {
		m.hybridBench.Store(int32(n))
	}
}

// estimate: provisional, from capacities; the bench's figures where known.
func estimate(p Policy, chains []ChainState, b *Bench, cpus int) Estimate {
	used := usedChains(p, chains)
	est := Estimate{Measured: b != nil && len(used) > 0}
	limits := map[string]bool{}
	hwChains := 0
	for _, c := range chains {
		if c.Hardware.Name != "" && c.Kind != ChainProcessor {
			hwChains++
		}
	}
	nUsed := 0
	for _, c := range used {
		if c.Kind == ChainProcessor {
			continue
		}
		nUsed++
		w := chainWatts(c, b)
		est.WattsIdle += w.idle
		est.WattsBusy += w.busy
		cb, measured := ChainBench{}, false
		if b != nil {
			cb, measured = b.Chains[c.Hardware.Name]
		}
		if !measured {
			est.Measured = false
			room := c.Room
			if room <= 0 {
				room = float64(max(c.Hardware.MaxEncodes, 1))
			}
			cb.Viewers4K = int(room / Load(3840, 2160, 24))
			cb.Viewers1080 = min(int(room/Load(1920, 1080, 24)), max(c.MaxRuns, c.Hardware.MaxEncodes))
			if c.Kind == "nvidia" {
				cb.Limits = []string{LimitDecoder, LimitSessions}
			} else {
				cb.Limits = []string{LimitDecoder}
			}
			if p.Hybrid && c.Hardware.HybridDecode && c.Hardware.EncodeCost == nil {
				// Not on a card that counts each one's share (the N100): 4K
				// ones fill its engine's time before its places, and a hybrid
				// one is let in only while its share still fits (Manager.start),
				// so none beyond them. Measured, the bench says.
				cb.Hybrid4K = max(cpus/8, 1)
				cb.CPUShare = float64(cb.Hybrid4K*4) / float64(max(cpus, 1))
			}
		}
		n4, n10 := cb.Viewers4K, cb.Viewers1080
		t4, t10 := n4, n10
		if measured && cb.Cost != nil {
			// The chain's own cost, film by film (CostModel): a heavy remux
			// and a typical film, at the speed admission keeps them.
			keep := keepNoRelease
			if p.Release && c.Hardware.EncodeCost == nil {
				keep = benchKeep
			}
			n4 = max(n4, cb.modelViewers(Bench4K, heavy4KRate, keep))
			n10 = max(n10, cb.modelViewers(Bench1080, heavy1080Rate, keep))
			t4 = max(n4, cb.modelViewers(Bench4K, typical4KRate, keep))
			t10 = max(n10, cb.modelViewers(Bench1080, typical1080Rate, keep))
		}
		// A card whose places are shared (Hardware.DecodePlaces) puts its
		// hybrid ones in those places: hybrid adds none beyond them (N100,
		// 2026-12-10: 8 places, the 9th refused with hybrid on).
		pooled := c.Hardware.DecodePlaces > 0
		switch {
		case !measured && p.Hybrid && !pooled:
			n4 += cb.Hybrid4K
			t4 += cb.Hybrid4K
			est.CPUShare += cb.CPUShare
		case measured && p.Hybrid && !pooled && cb.Hybrid4K > 0 && (!c.Integrated || hwChains == 1):
			// With several cards, playback sends no hybrid one to an iGPU.
			n4 += cb.Hybrid4K
			t4 += cb.Hybrid4K
			est.CPUShare += cb.HybridCPUShare
		case measured:
			est.CPUShare += cb.CPUShare
		}
		if share := budgetShare(p.Budget); p.MaxEncodes[c.Hardware.Name] <= 0 && share < 1 {
			// Within the mode's budget of the chain.
			n4, n10, t4, t10 = scaled(n4, share), scaled(n10, share), scaled(t4, share), scaled(t10, share)
		}
		if most := p.MaxEncodes[c.Hardware.Name]; most > 0 {
			// The administrator's count of places, the bench's at most.
			if measured && cb.MaxPlaces > 0 && most > cb.MaxPlaces {
				est.OverMeasured = append(est.OverMeasured, c.Hardware.Name)
				most = cb.MaxPlaces
			}
			n4, n10, t4, t10 = min(n4, most), min(n10, most), min(t4, most), min(t10, most)
		}
		if p.Release && measured && cb.Sharing == SharingNoGain {
			est.SharingNoGain = append(est.SharingNoGain, c.Hardware.Name)
		} else if p.Release {
			// Stopped ahead, they hold no place: as many playbacks a place as
			// times real time the slowest kept, measured, parkedShare at most.
			shared := c.Hardware.EncodeCost != nil
			n4 = released(n4, cb.Speed4K, shared)
			n10 = released(n10, cb.Speed1080, shared)
			t4 = released(t4, cb.Speed4K, shared)
			t10 = released(t10, cb.Speed1080, shared)
		}
		est.Viewers4K += n4
		est.Viewers1080 += n10
		est.Viewers4KTypical += t4
		est.Viewers1080Typical += t10
		for _, l := range cb.Limits {
			limits[l] = true
		}
	}
	// The processor alone takes conversions beside the cards with every
	// chain only (Placement.Processor), or when there is no card.
	if (p.Processor && p.AllCards) || nUsed == 0 {
		if cb, ok := benchOf(b, ChainProcessor); ok {
			est.Viewers4K += cb.Viewers4K
			est.Viewers1080 += cb.Viewers1080
			est.Viewers4KTypical += cb.Viewers4K
			est.Viewers1080Typical += cb.Viewers1080
			est.CPUShare += cb.CPUShare
			if cb.WattsMeasured {
				est.WattsIdle += cb.WattsIdle
				est.WattsBusy += cb.WattsBusy
			} else {
				est.WattsBusy += 45
			}
		} else if nUsed == 0 {
			est.Measured = false
			est.Viewers1080 += max(cpus/4, 1)
			est.Viewers1080Typical += max(cpus/4, 1)
			est.CPUShare = 1
			est.WattsBusy += 45
		}
		if nUsed == 0 {
			limits[LimitCPU] = true
		}
	}
	if nUsed < hwChains {
		limits[LimitChains] = true
	}
	est.CPUShare = min(est.CPUShare, 1)
	slices.Sort(est.OverMeasured)
	slices.Sort(est.SharingNoGain)
	for l := range limits {
		est.Limits = append(est.Limits, l)
	}
	slices.Sort(est.Limits)
	return est
}

// released: the playbacks n places serve when given back ahead. A card
// whose conversions share one engine (Hardware.EncodeCost, the N100) gives
// none back (Manager.releases): its places, no more.
func released(n int, speed float64, shared bool) int {
	if shared {
		return n
	}
	return int(float64(n) * placeShare(speed))
}

// placeShare: the playbacks a place serves when places are given back ahead:
// the speed its conversions keep together, between 1 and parkedShare;
// parkedShare when not measured.
func placeShare(speed float64) float64 {
	if speed <= 0 {
		return parkedShare
	}
	return min(max(speed, 1), parkedShare)
}

func benchOf(b *Bench, name string) (ChainBench, bool) {
	if b == nil {
		return ChainBench{}, false
	}
	cb, ok := b.Chains[name]
	return cb, ok
}

// usedChains: the hardware chains p sends conversions to; the first alone
// when it does not use every card.
func usedChains(p Policy, chains []ChainState) []ChainState {
	var out []ChainState
	for _, c := range chains {
		if c.Hardware.Name == "" || c.Kind == ChainProcessor || slices.Contains(p.Disabled, c.Hardware.Name) {
			continue
		}
		out = append(out, c)
	}
	if len(p.Order) > 0 {
		slices.SortStableFunc(out, func(a, b ChainState) int {
			ia, ib := slices.Index(p.Order, a.Hardware.Name), slices.Index(p.Order, b.Hardware.Name)
			if ia < 0 {
				ia = len(p.Order)
			}
			if ib < 0 {
				ib = len(p.Order)
			}
			return ia - ib
		})
	}
	if !p.AllCards && len(out) > 1 {
		out = out[:1]
	}
	return out
}
