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

// alternatives: for specs[i], the cards' plans among specs giving the same
// picture, its own first, then in the order of preference; nil when it
// does not share the places.
func alternatives(specs []Spec, i int) []chainPlan {
	if !poolable(specs[i]) {
		return nil
	}
	own := specs[i]
	out := []chainPlan{{chain: own.Chain, enc: *own.Encode, load: own.Load, mem: own.Memory}}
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
	if spec.Encode.CardTones && !enc.CardTones {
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
func (m *Manager) onItsChain(prev *entry, spec Spec) Spec {
	if !prev.encode || prev.chain == spec.Chain || prev.chain == "" || prev.chain == ChainProcessor {
		return spec
	}
	for _, p := range prev.alts {
		if p.chain == prev.chain && samePicture(spec.Encode, &p.enc) {
			s, enc := spec, p.enc // as planned: Start applies the card's hardware
			s.Encode = &enc
			s.Chain, s.Load, s.Memory, s.Hybrid = p.chain, p.load, p.mem, false
			return s
		}
	}
	return spec
}

// placeShort: a refusal a run lending its place may lift.
func placeShort(why string) bool {
	return why == "conversions" || why == "load" || why == "card_memory"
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
		if len(can) == 1 {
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
	if !e.releasable || e.released || e.chain == "" || e.chain == ChainProcessor || time.Since(e.runAt) < speedSettle {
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

// reclaimSpot finds, under mu, where a stopped conversion goes on: its own
// card, then the others giving the same picture, with a place free; else
// one lent there. The spec is its next run's, the lender claimed.
func (m *Manager) reclaimSpot(e *entry) (Spec, *entry, bool) {
	specs := []Spec{e.spec}
	for _, p := range e.alts {
		if p.chain == e.chain {
			continue
		}
		if s, ok := m.onto(e.spec, p); ok {
			specs = append(specs, s)
		}
	}
	for _, s := range specs {
		if ok, _ := m.roomFor(s, e, nil); ok {
			return s, nil, true
		}
	}
	for _, s := range specs {
		if l := m.lender(e, s.Chain); l != nil {
			if ok, _ := m.roomFor(s, e, nil); ok {
				return s, l, true
			}
			l.unlend()
		}
	}
	return Spec{}, nil, false
}

// moveTo puts a stopped conversion, under mu, on the card of its next run.
func (m *Manager) moveTo(e *entry, s Spec) {
	if s.Chain == e.chain {
		return
	}
	e.chain, e.load, e.mem, e.sys = s.Chain, s.Load, s.Memory, m.systemCost(s)
	if c := m.chainRunNamed(s.Chain); c != nil {
		c.used()
	}
}
