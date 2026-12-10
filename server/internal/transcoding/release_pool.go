package transcoding

import (
	"math"
	"slices"
	"time"
)

// With every chain (ADR 0061), the cards' places are shared by all their
// playbacks. A conversion all on a card gives its place back far ahead of
// its player, or lends it, as with one card (release.go); when its player
// comes near, it goes on on its own card, or on another giving the same
// picture, whichever has a place first, free or lent. So a laptop's RTX and
// its iGPU serve as many viewers as their places together allow, rather
// than the iGPU idle while the RTX refuses.
//
// The picture does not change: a card is another's alternative only when
// the plans made for each (playback.place) give the same size, bitrate,
// codec, HDR and tones; the hardware H.264 and HEVC encoders count as equal,
// as when placing (ADR 0061 § 3). The next part is numbered and timed on from
// the last (Part), its own init segment marked by a discontinuity, as when
// it goes on on its own card. A conversion that only one card does (HDR10
// kept in HEVC on the RTX, VP9 on the iGPU) goes on there only.

// chainPlan is one card's plan for a conversion, as playback made it.
type chainPlan struct {
	chain string
	enc   VideoEncode
	load  float64
	mem   int64
}

// poolable: a placed plan that may share the cards' places, before its
// chain's hardware is applied (releasable says it after).
func poolable(s Spec) bool {
	enc := s.Encode
	return s.Chain != "" && s.Chain != ChainProcessor && !s.Hybrid && s.Follow == nil && enc != nil && enc.HWDecode && !enc.Hybrid
}

// samePicture: two plans give the same picture, whatever card makes it.
func samePicture(a, b *VideoEncode) bool {
	if a == nil || b == nil {
		return false
	}
	burn := func(p *int) int {
		if p == nil {
			return -1
		}
		return *p
	}
	return a.Width == b.Width && a.Height == b.Height && a.Bitrate == b.Bitrate && a.HEVC == b.HEVC && a.KeepHDR == b.KeepHDR &&
		a.ToneMap == b.ToneMap && a.SoftToneMap == b.SoftToneMap && a.TonePeakNits == b.TonePeakNits && a.ToneFilter == b.ToneFilter &&
		a.ToneHLG == b.ToneHLG && a.ToneDynamic == b.ToneDynamic && a.ToneDoVi == b.ToneDoVi && a.Deinterlace == b.Deinterlace &&
		burn(a.BurnSubtitle) == burn(b.BurnSubtitle) && a.Faster == b.Faster
}

// hybridPoolable: a placed plan decoded on the processor and encoded by a
// card, that may share the hybrid places (ADR 0062): an encoder's session on
// its card and a share of the processor.
func hybridPoolable(s Spec) bool {
	enc := s.Encode
	return s.Chain != "" && s.Chain != ChainProcessor && s.Hybrid && s.Follow == nil && enc != nil
}

// alternatives: for specs[i], the cards' plans among specs giving the same
// picture, its own first, then in the order of preference; nil when it
// does not share the places. A hybrid one's are the cards' plans decoded
// there, its own card's first: stopped ahead, it goes on decoded on a card
// where there is room, else hybrid again.
func alternatives(specs []Spec, i int) []chainPlan {
	own := specs[i]
	var out []chainPlan
	switch {
	case poolable(own):
		out = []chainPlan{{chain: own.Chain, enc: *own.Encode, load: own.Load, mem: own.Memory}}
	case hybridPoolable(own):
		for _, s := range specs {
			if s.Chain == own.Chain && poolable(s) && samePicture(own.Encode, s.Encode) {
				out = []chainPlan{{chain: s.Chain, enc: *s.Encode, load: s.Load, mem: s.Memory}}
				break
			}
		}
	default:
		return nil
	}
	for _, s := range specs {
		if !poolable(s) || slices.ContainsFunc(out, func(p chainPlan) bool { return p.chain == s.Chain }) || !samePicture(own.Encode, s.Encode) {
			continue
		}
		out = append(out, chainPlan{chain: s.Chain, enc: *s.Encode, load: s.Load, mem: s.Memory})
	}
	return out
}

// chainsOf: the cards a conversion may run on.
func (e *entry) chainsOf() []string {
	if len(e.alts) == 0 {
		return []string{e.chain}
	}
	out := make([]string, len(e.alts))
	for i, p := range e.alts {
		out[i] = p.chain
	}
	return out
}

func chainsOfPlans(chain string, alts []chainPlan) []string {
	return (&entry{chain: chain, alts: alts}).chainsOf()
}

// onto is spec on this card: its plan there, at the size and bitrate the
// run has now ("never pause" may have lowered them), with the card's
// hardware; false when the card would make another picture.
func (m *Manager) onto(spec Spec, p chainPlan) (Spec, bool) {
	_, hw, ok := m.chainNamed(p.chain)
	if !ok || spec.Encode == nil {
		return spec, false
	}
	enc := p.enc
	enc.Width, enc.Height, enc.Bitrate = spec.Encode.Width, spec.Encode.Height, spec.Encode.Bitrate
	applyHardware(&enc, hw)
	if enc.Width != spec.Encode.Width || enc.Height != spec.Encode.Height {
		return spec, false // Hardware.HEVCHeight16 would crop it
	}
	if spec.Encode.CardTones && !enc.CardTones || spec.Encode.BurnSubtitle != nil && spec.Encode.CardOverlay && !enc.CardOverlay {
		// The same picture, but its tones on the processor: slower, beside
		// the cards' other conversions.
		return spec, false
	}
	spec.Encode = &enc
	spec.Chain, spec.Load, spec.Memory, spec.Hybrid = p.chain, p.load, p.mem, false
	return spec, true
}

// onItsChain: a seek's spec, planned for the card the session started on,
// on the card its conversion went on to, under mu.
// Decoded where it was too: on the card, or on the processor (hybrid).
func (m *Manager) onItsChain(prev *entry, spec Spec) Spec {
	if !prev.encode || prev.chain == "" || prev.chain == ChainProcessor || (prev.chain == spec.Chain && prev.hybrid == spec.Hybrid) {
		return spec
	}
	for _, p := range prev.alts {
		if p.chain == prev.chain && samePicture(spec.Encode, &p.enc) {
			s, enc := spec, p.enc // as planned: Start applies the card's hardware
			s.Encode = &enc
			s.Chain, s.Load, s.Memory, s.Hybrid = p.chain, p.load, p.mem, false
			if prev.hybrid {
				if h, ok := m.hybridOnto(s); ok {
					return h
				}
				return spec
			}
			return s
		}
	}
	return spec
}

// placeShort: a refusal a run lending its place may lift; for a hybrid one,
// the processor's share too.
func placeShort(why string, hybrid bool) bool {
	return why == "conversions" || why == "load" || why == "card_memory" || (hybrid && why == "processor_share")
}

// mayLend: e's place, lent, may make room for spec: on spec's card, or a
// hybrid's share of the processor for a hybrid one.
func mayLend(e *entry, spec Spec) bool {
	return e.chain == spec.Chain || (spec.Hybrid && e.hybrid && e.chain != "" && e.chain != ChainProcessor)
}

// lendFor finds, under mu, the lightest run far ahead whose place, lent,
// lets spec in (roomFor, self and prev as there), and claims it; nil: none.
// The lightest that is not enough goes on, and the next lightest is tried.
func (m *Manager) lendFor(self, prev *entry, spec Spec) *entry {
	tried := map[*entry]bool{}
	for {
		l := m.lenderWhere(self, func(e *entry) bool { return !tried[e] && mayLend(e, spec) })
		if l == nil {
			return nil
		}
		if ok, _ := m.roomFor(spec, self, prev); ok {
			return l
		}
		l.unlend()
		tried[l] = true
	}
}

// hybridPoolFull says, under mu, whether a new hybrid playback with every
// chain would make more than parkedShare times the processor's share of
// them, working or stopped ahead, or come before a stopped one waiting for
// a place again (as poolFull for the cards' places).
func (m *Manager) hybridPoolFull() bool {
	n := 0
	for _, e := range m.sessions {
		if !e.encode || !e.hybrid || e.cpu || e.chain == "" || e.chain == ChainProcessor || e.ended() {
			continue
		}
		if e.released && e.due {
			return true
		}
		n++
	}
	return float64(n) >= parkedShare*float64(processorShare())
}

// poolFull says, under mu, whether a new playback sharing the cards' places
// would make more than each card's share of them (shareLocked), working or
// stopped ahead, or
// come before a stopped one waiting for a place it could take. Places are
// counted in loads (Load), or in conversions on a card the administrator
// gave a count. Those only one card does count against that card too.
func (m *Manager) poolFull(spec Spec, alts []chainPlan) bool {
	room := map[string]float64{}
	counted := map[string]bool{}
	total := 0.0
	for _, c := range m.chains {
		name := c.Hardware.Name
		if !m.enabled(name) {
			continue
		}
		r := m.roomOf(c)
		if math.IsInf(r, 1) {
			r, counted[name] = float64(m.runsOf(c)), true
		}
		room[name] = r
		if counted[name] {
			total += parkedShare * r
		} else {
			total += m.shareLocked(name) * r
		}
	}
	weight := func(chain string, load float64) float64 {
		if counted[chain] {
			return 1
		}
		return load
	}
	mine := chainsOfPlans(spec.Chain, alts)
	used := 0.0
	pinned := map[string]float64{}
	for _, e := range m.sessions {
		if !e.encode || e.hybrid || e.cpu || e.chain == "" || e.chain == ChainProcessor || e.ended() {
			continue
		}
		can := e.chainsOf()
		if e.released && e.due && slices.ContainsFunc(can, func(c string) bool { return slices.Contains(mine, c) }) {
			return true
		}
		w := weight(e.chain, e.load)
		used += w
		if _, hybrid := m.hybridOnto(e.spec); len(can) == 1 && !hybrid {
			// One that may go on hybrid on its card is not held to its decoder.
			pinned[can[0]] += w
		}
	}
	w := weight(spec.Chain, spec.Load)
	if used+w > total+1e-9 {
		return true
	}
	share := m.shareLocked(mine[0])
	if counted[mine[0]] {
		share = parkedShare
	}
	return len(mine) == 1 && pinned[mine[0]]+w > share*room[mine[0]]+1e-9
}

// A card's places serve parkedShare times their number at most: each FFmpeg
// reads 1.5 times real time at most (-readrate). A card whose conversions are
// slower when it is full serves fewer: the laptop's RTX kept 1.56 times real
// time with 8 at once, its Vega iGPU 1.14 to 1.42. Counted at 1.5 both, the
// two cards let 20 viewers in, and 7 of them waited, up to 55 s; 16 never
// waited more than a second (engine/ffmpeg/README.md, 2026-12-06). So each
// card's share is the speed its conversions keep while it is full, as
// measured since the server started: a moving average of every run's speed
// on it, sampled while its places are all taken, after speedSettle. Before
// any such measure, parkedShare. Never below one: a card serves its places.
var (
	speedSettle = 20 * time.Second
	speedWeight = 0.02
)

// noteSpeedLocked samples, under mu, the speed of e's run if its card is
// full, for the card's share.
func (m *Manager) noteSpeedLocked(e *entry, run Run) {
	if !e.releasable || e.released || e.hybrid || e.chain == "" || e.chain == ChainProcessor || time.Since(e.runAt) < speedSettle {
		return
	}
	sp := run.Speed()
	if sp <= 0 || math.IsNaN(sp) {
		return
	}
	var c *chainRun
	for _, ch := range m.chains {
		if ch.Hardware.Name == e.chain {
			c = ch
		}
	}
	if c == nil {
		return
	}
	room := m.roomOf(c)
	if math.IsInf(room, 1) {
		return
	}
	used := 0.0
	for _, o := range m.sessions {
		if o.encode && o.chain == e.chain && !o.released && !o.ended() {
			used += o.load
		}
	}
	if used < 0.9*room {
		return
	}
	if m.fullSpeed == nil {
		m.fullSpeed = map[string]float64{}
	}
	if old, ok := m.fullSpeed[e.chain]; ok {
		sp = old + speedWeight*(sp-old)
	}
	m.fullSpeed[e.chain] = sp
}

// shareLocked: how many times its places a card serves, under mu.
func (m *Manager) shareLocked(chain string) float64 {
	if sp, ok := m.fullSpeed[chain]; ok {
		return min(max(sp, 1), parkedShare)
	}
	return parkedShare
}

// reclaimSpot finds, under mu, where a stopped conversion goes on: decoded
// on its own card, then on the others giving the same picture, with a place
// free; then decoded on the processor and encoded by one of those cards
// (hybrid, ADR 0062), with a session and the processor's share free; else
// a place lent for one of these, the lightest run lending first. The spec
// is its next run's, the lender claimed.
func (m *Manager) reclaimSpot(e *entry) (Spec, *entry, bool) {
	var cards []Spec
	if !e.spec.Hybrid {
		cards = append(cards, e.spec)
	}
	for _, p := range e.alts {
		if p.chain == e.chain && !e.spec.Hybrid {
			continue
		}
		if s, ok := m.onto(e.spec, p); ok {
			cards = append(cards, s)
		}
	}
	var hybrids []Spec
	if e.spec.Hybrid {
		hybrids = append(hybrids, e.spec)
	}
	for _, s := range cards {
		if h, ok := m.hybridOnto(s); ok && !slices.ContainsFunc(hybrids, func(o Spec) bool { return o.Chain == h.Chain }) {
			hybrids = append(hybrids, h)
		}
	}
	specs := append(cards, hybrids...)
	for _, s := range specs {
		if ok, _ := m.roomFor(s, e, nil); ok {
			return s, nil, true
		}
	}
	for _, s := range specs {
		if l := m.lendFor(e, nil, s); l != nil {
			return s, l, true
		}
	}
	return Spec{}, nil, false
}

// hybridOnto: s, decoded on a card, decoded on the processor instead and
// encoded by the same card, where playback would place a hybrid one there
// (playback.place): hybrid conversions on, a card of its own that allows
// them, decoded there, no subtitle drawn. The picture is the same.
func (m *Manager) hybridOnto(s Spec) (Spec, bool) {
	c := m.chainRunNamed(s.Chain)
	if !m.hybrid.Load() || c == nil || c.Integrated || !c.Hardware.HybridDecode || s.Encode == nil || !s.Encode.HWDecode ||
		s.Encode.BurnSubtitle != nil || s.Follow != nil {
		return s, false
	}
	h := hybridSpec(s)
	h.Hybrid = true
	if c.MemoryBudget > 0 {
		h.Memory = CardMemory(0, 0, 0, false, c.Hardware.LeanCard)
	}
	return h, true
}

// moveTo puts a stopped conversion, under mu, on the card of its next run,
// decoded there or on the processor.
func (m *Manager) moveTo(e *entry, s Spec) {
	e.hybrid = s.Hybrid
	if s.Chain == e.chain {
		e.mem, e.sys = s.Memory, m.systemCost(s)
		return
	}
	e.chain, e.load, e.mem, e.sys = s.Chain, s.Load, s.Memory, m.systemCost(s)
	if c := m.chainRunNamed(s.Chain); c != nil {
		c.used()
	}
}
