package playback

import (
	"cmp"
	"context"
	"slices"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// Placing a conversion on one of several chains (ADR 0061 § 3): a plan is
// made for each chain, the best picture wins, and among equal pictures the
// chain that leaves room where it will be needed. The plan stays the one made
// for its chain: it runs there or not at all.

// Placer is a runner that uses every chain (transcoding.Manager).
type Placer interface {
	Placement() transcoding.Placement
	Chains() []transcoding.ChainState
	StartFirst(ctx context.Context, sessionID id.ID, specs []transcoding.Spec) (int, error)
	WakeChain(name string)
}

// Placed says where a plan runs, when every chain is used.
type Placed struct {
	// Chain: the chain's name (transcoding.ChainProcessor for the processor);
	// Label: its name for people.
	Chain string `json:"chain"`
	Label string `json:"label,omitempty"`
	// Hybrid: decoded on the processor, encoded by that card.
	Hybrid bool `json:"hybrid,omitempty"`
	// Load and Memory: what it takes there (transcoding.Load, CardMemory).
	Load   float64 `json:"load"`
	Memory int64   `json:"memory,omitempty"`
	// Reason: why there (only_chain, best_picture, preferred, awake,
	// least_loaded, best_chain_full, cards_full_hybrid, cards_full_processor).
	Reason string `json:"reason"`
}

// candidate is one chain's plan.
type candidate struct {
	plan  Plan
	state transcoding.ChainState
	g     grade
	// tier 1: it would take a card's reserve, kept for what that card alone
	// does; tier 2: decoded on the processor (hybrid); tier 3: all on the
	// processor. On the laptop, hybrid conversions beside busy cards fell to
	// 0.5 times real time (2026-11-29): a card's last place comes first.
	tier, rank int
	free       float64 // room left after it, as a share of the chain's
}

// grade ranks a plan's result, the picture first (ADR 0061 § 3, 2). Larger
// is better, field after field.
type grade struct {
	plays, keepHDR, tones, height, hevc, speed int
}

func (a grade) cmp(b grade) int {
	return cmp.Or(cmp.Compare(a.plays, b.plays), cmp.Compare(a.keepHDR, b.keepHDR), cmp.Compare(a.tones, b.tones),
		cmp.Compare(a.height, b.height), cmp.Compare(a.hevc, b.hevc), cmp.Compare(a.speed, b.speed))
}

// Where the work runs, from all on the card (5) to all on the processor too
// slow (0).
const (
	speedTooSlow = iota
	speedProcessor
	speedHybrid
	speedCardToneProcessor
	speedCard
)

func videoTranscode(p Plan) *Track {
	for i := range p.Tracks {
		if p.Tracks[i].Kind == "video" && p.Tracks[i].Action == "transcode" {
			return &p.Tracks[i]
		}
	}
	return nil
}

func gradeOf(p Plan, hw transcoding.Hardware, processor bool) grade {
	t := videoTranscode(p)
	if p.Blocked != "" || t == nil {
		return grade{}
	}
	g := grade{plays: 1, height: max(t.OutHeight, t.OutWidth*9/16)}
	if t.KeepHDR {
		g.keepHDR = 1
	}
	if !t.ToneMap || t.KeepHDR || t.ToneDynamic || t.ToneDoVi {
		g.tones = 1
	}
	if t.HEVC {
		g.hevc = 1
	}
	cardTones := !t.ToneMap || !t.ToneMapSoftware ||
		(t.ToneFilter && (hw.ToneFilterCUDA || hw.ToneFilterVulkan || hw.ToneFilterVulkanVAAPI) && (!t.ToneDoVi || hw.CardToneDoVi))
	switch {
	case slices.ContainsFunc(p.Reasons, func(r Reason) bool { return r.Code == "server_too_slow" }):
		g.speed = speedTooSlow
	case processor:
		g.speed = speedProcessor
	case !t.HWDecode:
		g.speed = speedHybrid
	case !cardTones:
		g.speed = speedCardToneProcessor
	default:
		g.speed = speedCard
	}
	return g
}

// place makes a plan for each enabled chain and orders them, the one to try
// first at the head. Nil: nothing to place (no video encoded, or every plan
// blocked): the single plan stands.
func place(in Input, chains []transcoding.ChainState, pol transcoding.Placement) []candidate {
	v := first(in.Streams, ma.Video, nil)
	if v == nil {
		return nil
	}
	load := transcoding.Load(v.Width, v.Height, frameRate(v.FrameRate))
	// What the processor already does: its own conversions and the hybrid
	// ones in full, a quarter of each on a card (demuxing, sound, segments).
	// For a hybrid one, a dedicated card's own conversions weigh less
	// (hybridCardShare), an iGPU's more (hybridIGPUShare).
	var procHW *transcoding.Hardware
	busy, busyHybrid := 0.0, 0.0
	for i, c := range chains {
		if c.Kind == transcoding.ChainProcessor {
			procHW = &chains[i].Hardware
			busy += float64(c.Runs)
			busyHybrid += float64(c.Runs)
		} else {
			busy += float64(c.Hybrid) + cardShare*float64(c.Runs-c.Hybrid)
			share := hybridCardShare
			if c.Integrated {
				share = hybridIGPUShare
			}
			busyHybrid += float64(c.Hybrid) + share*float64(c.Runs-c.Hybrid)
		}
	}
	var cands []candidate
	for i, c := range chains {
		if !c.Enabled {
			continue
		}
		processor := c.Kind == transcoding.ChainProcessor
		if processor && !pol.Processor {
			continue
		}
		name := c.Hardware.Name
		if processor {
			name = transcoding.ChainProcessor
		}
		in := in
		in.Hardware, in.Chain = c.Hardware, name
		p := Decide(in)
		t := videoTranscode(p)
		if t == nil {
			return nil // nothing to encode: no chain to choose
		}
		g := gradeOf(p, c.Hardware, processor)
		if g.plays == 0 || (processor && g.speed == speedTooSlow) {
			continue
		}
		// The processor's forecast is for one conversion on an idle machine:
		// it must cover those it already holds, hybrid ones included, with a
		// margin for what the cards ask of it. Three beside busy cards fell
		// to 0.3 times real time on the laptop (2026-11-29).
		if processor && !keepsUp(procHW, *v, t, busy) {
			continue
		}
		mem := int64(0)
		switch {
		case processor:
		case c.SystemMemory:
			mem = transcoding.SharedMemory(v.Width, v.Height, v.BitDepth)
		case c.MemoryBudget > 0:
			mem = transcoding.CardMemory(v.Width, v.Height, v.BitDepth, t.HWDecode, c.Hardware.LeanCard)
		}
		p.Placement = &Placed{Chain: name, Label: c.Label, Load: load, Memory: mem}
		tier := 0
		if processor {
			tier = 3
		}
		cands = append(cands, candidate{plan: p, state: c, g: g, rank: i, tier: tier})
		// Beyond the card's room, decoded on the processor and encoded there,
		// when the processor keeps up (or is not timed: as with one chain).
		// Not on an iGPU: its room is the whole chip's, not its decoder's. On
		// the laptop's full Vega, two more decoded on the processor ran at 0.48
		// to 0.59 times real time, and slowed its own (2026-12-01).
		if pol.Hybrid && !c.Integrated && c.Hardware.HybridDecode && t.HWDecode && burnless(p) && (procHW == nil || hybridKeepsUp(procHW, *v, busyHybrid)) {
			h := clonePlan(p)
			ht := videoTranscode(h)
			ht.HWDecode = false
			h.Placement = &Placed{Chain: name, Label: c.Label, Hybrid: true, Load: load, Memory: transcoding.CardMemory(v.Width, v.Height, v.BitDepth, false, c.Hardware.LeanCard)}
			cands = append(cands, candidate{plan: h, state: c, g: gradeOf(h, c.Hardware, false), rank: i, tier: 2})
		}
	}
	if len(cands) == 0 {
		return nil
	}
	best := grade{}
	for _, c := range cands {
		if c.g.cmp(best) > 0 {
			best = c.g
		}
	}
	// Who alone reaches the best picture, on its card.
	var bestChains []string
	for _, c := range cands {
		if c.g.cmp(best) == 0 && !c.plan.Placement.Hybrid && !slices.Contains(bestChains, c.plan.Placement.Chain) {
			bestChains = append(bestChains, c.plan.Placement.Chain)
		}
	}
	order := preference(chains, pol)
	for i := range cands {
		c := &cands[i]
		st := c.state
		if p := slices.Index(order, c.plan.Placement.Chain); p >= 0 {
			c.rank = p
		}
		if room := st.Room; room > 0 && room < 1e300 {
			c.free = (room - st.Load - c.plan.Placement.Load) / room
		} else {
			c.free = 1 - float64(st.Runs+1)/float64(max(st.MaxRuns, 1))
		}
		// The reserve: a chain that alone does something keeps one 4K film's
		// room for it, unless this conversion needs it alone.
		needs := len(bestChains) == 1 && bestChains[0] == c.plan.Placement.Chain && c.g.cmp(best) == 0
		if pol.Reserve && len(st.Exclusives) > 0 && !needs && !c.plan.Placement.Hybrid {
			short := st.Room-st.Load-c.plan.Placement.Load < 1-1e-9
			if st.MemoryBudget > 0 && st.MemoryBudget-st.Memory-c.plan.Placement.Memory < transcoding.CardMemory(3840, 2160, 10, true, st.Hardware.LeanCard) {
				short = true
			}
			if short {
				c.tier = 1
			}
		}
	}
	slices.SortStableFunc(cands, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(a.tier, b.tier), b.g.cmp(a.g), cmp.Compare(a.rank, b.rank),
			-cmp.Compare(rankBool(a.state.Awake), rankBool(b.state.Awake)), -cmp.Compare(a.free, b.free))
	})
	for i := range cands {
		cands[i].plan.Placement.Reason = reasonFor(cands, i, best, bestChains)
	}
	return cands
}

// processorMargin: the forecast speed each conversion on the processor must
// keep, what it already does counted (cardShare).
const processorMargin = 1.5

// cardShare: what a conversion on a card asks of the processor, against one
// all on it. On the laptop beside eight conversions on its cards, one on the
// processor forecast at 2.2 times ran at 0.7 to 0.8 (2026-11-29).
const cardShare = 0.25

// keepsUp: one more conversion on the processor, beside what it does
// already, keeps its margin.
func keepsUp(hw *transcoding.Hardware, v ma.Stream, t *Track, busy float64) bool {
	alone := softwareSpeed(*hw, v, t.OutWidth, t.OutHeight, t.ToneFilter, t.FasterEncode)
	return alone > 0 && alone/(1+busy) >= processorMargin
}

// hybridKeepsUp: one more conversion decoded on the processor, the card doing
// the rest, keeps the margin: the processor's decoding alone is what it asks.
func hybridKeepsUp(hw *transcoding.Hardware, v ma.Stream, busy float64) bool {
	alone := decodeSpeed(*hw, v)
	return alone > 0 && alone/(1+busy) >= processorMargin
}

// hybridCardShare: what a conversion on a card takes from a hybrid one's
// decoding. On the laptop (Ryzen 5 5600H, 4K HDR10 HEVC decoded at 680 Mpx/s,
// 3.4 to 4.6 times real time alone), one hybrid beside five on the RTX ran at
// 2.5 times, three at 0.9 to 1.1 (engine/ffmpeg/README.md, 2026-12-01).
const hybridCardShare = 0.1

// hybridIGPUShare: what a conversion on an iGPU takes from a hybrid one's
// decoding: both draw on the same memory. On the laptop, with four on its
// Vega and five on its RTX, two hybrids on the RTX ran at 0.47 to 0.56 times
// real time, where 3.4 to 4.6 alone (2026-12-01): about one each.
const hybridIGPUShare = 1.0

// decodeSpeed: how many times real time the processor decodes this source
// alone; 0 when not timed.
func decodeSpeed(hw transcoding.Hardware, v ma.Stream) float64 {
	dec := hw.SoftwareDecode[v.Codec]
	if d := hw.SoftwareDecode[v.Codec+"8"]; d > 0 && v.BitDepth == 8 {
		dec = d
	}
	if dec <= 0 || v.Width <= 0 || v.Height <= 0 {
		return 0
	}
	return dec / (float64(v.Width*v.Height) * frameRate(v.FrameRate))
}

// preference: the administrator's order, then the default for the others:
// a chain that shares the system's memory and does not sleep first, then
// the one that alone does the least, then as found (ADR 0061 § 3, 3).
func preference(chains []transcoding.ChainState, pol transcoding.Placement) []string {
	names := make([]string, 0, len(chains))
	idx := map[string]int{}
	for i, c := range chains {
		n := c.Hardware.Name
		if c.Kind == transcoding.ChainProcessor {
			n = transcoding.ChainProcessor
		}
		names = append(names, n)
		idx[n] = i
	}
	slices.SortStableFunc(names, func(a, b string) int {
		ca, cb := chains[idx[a]], chains[idx[b]]
		pa, pb := slices.Index(pol.Order, a), slices.Index(pol.Order, b)
		if pa >= 0 || pb >= 0 {
			if pa < 0 {
				return 1
			}
			if pb < 0 {
				return -1
			}
			return cmp.Compare(pa, pb)
		}
		return cmp.Or(-cmp.Compare(rankBool(ca.Integrated), rankBool(cb.Integrated)), cmp.Compare(len(ca.Exclusives), len(cb.Exclusives)))
	})
	return names
}

// reasonFor says why the i-th candidate would be the one, for the journal.
func reasonFor(cands []candidate, i int, best grade, bestChains []string) string {
	c := cands[i]
	switch {
	case c.plan.Placement.Hybrid:
		return "cards_full_hybrid"
	case c.state.Kind == transcoding.ChainProcessor && c.g.cmp(best) < 0:
		return "cards_full_processor"
	case c.g.cmp(best) < 0:
		return "best_chain_full"
	case len(bestChains) == 1:
		return "only_chain"
	}
	// Equal pictures: what set it before the next one at the same grade.
	for _, o := range cands[i+1:] {
		if o.g.cmp(c.g) != 0 || o.plan.Placement.Hybrid {
			continue
		}
		switch {
		case c.rank != o.rank:
			return "preferred"
		case c.state.Awake != o.state.Awake:
			return "awake"
		default:
			return "least_loaded"
		}
	}
	return "best_picture"
}

func burnless(p Plan) bool {
	return !slices.ContainsFunc(p.Tracks, func(t Track) bool { return t.Kind == "subtitle" && t.Action == "burn_in" })
}

func clonePlan(p Plan) Plan {
	p.Tracks = slices.Clone(p.Tracks)
	p.Reasons = slices.Clone(p.Reasons)
	return p
}

func rankBool(b bool) int {
	if b {
		return 1
	}
	return 0
}
