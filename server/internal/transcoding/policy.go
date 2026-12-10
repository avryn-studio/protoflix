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
}

// Estimate is what a policy gives and costs on this machine (ADR 0062 § 3).
type Estimate struct {
	// Viewers4K: playbacks "4K HDR10 HEVC → 1080p" served together without
	// waiting; Viewers1080: "1080p H.264 → 1080p at a lower bitrate".
	Viewers4K   int `json:"viewers_4k"`
	Viewers1080 int `json:"viewers_1080"`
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
	// MaxPlaces: the most conversions the chain held together at 1.2 times
	// real time or more, of either source, hybrid ones included, never above
	// a consumer Nvidia card's 8 sessions: the most Placement.MaxEncodes may
	// give it. 0 when it converts nothing.
	MaxPlaces int `json:"max_places"`
}

// maxPlaces: what ChainBench.MaxPlaces says for a chain of this kind.
func (cb ChainBench) maxPlaces(kind string) int {
	n := max(cb.Viewers1080, cb.Viewers4K+cb.Hybrid4K)
	if kind == "nvidia" {
		n = min(n, nvidiaSessions)
	}
	return n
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
	case ModeMax:
		p.Mode = ModeMax
		p.Placement = Placement{AllCards: true, Reserve: true, Processor: true}
		p.Hybrid = true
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
	if bp, over := Bound(Policy{Placement: m.place}, b); len(over) > 0 {
		m.place.MaxEncodes = bp.MaxEncodes
	}
	m.mu.Unlock()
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
			if p.Hybrid && c.Hardware.HybridDecode {
				cb.Hybrid4K = max(cpus/8, 1)
				cb.CPUShare = float64(cb.Hybrid4K*4) / float64(max(cpus, 1))
			}
		}
		n4 := cb.Viewers4K
		switch {
		case !measured && p.Hybrid:
			n4 += cb.Hybrid4K
			est.CPUShare += cb.CPUShare
		case measured && p.Hybrid && cb.Hybrid4K > 0:
			n4 += cb.Hybrid4K
			est.CPUShare += cb.HybridCPUShare
		case measured:
			est.CPUShare += cb.CPUShare
		}
		n10 := cb.Viewers1080
		if most := p.MaxEncodes[c.Hardware.Name]; most > 0 {
			// The administrator's count of places, the bench's at most.
			if measured && cb.MaxPlaces > 0 && most > cb.MaxPlaces {
				est.OverMeasured = append(est.OverMeasured, c.Hardware.Name)
				most = cb.MaxPlaces
			}
			n4, n10 = min(n4, most), min(n10, most)
		}
		if p.Release {
			// Stopped ahead, they hold no place: as many playbacks a place as
			// times real time the slowest kept, measured, parkedShare at most.
			shared := c.Hardware.EncodeCost != nil
			n4 = released(n4, cb.Speed4K, shared)
			n10 = released(n10, cb.Speed1080, shared)
		}
		est.Viewers4K += n4
		est.Viewers1080 += n10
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
