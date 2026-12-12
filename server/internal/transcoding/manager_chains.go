package transcoding

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"protoflix/server/internal/platform/id"
)

// The Manager's side of several chains at once (ADR 0061): it keeps every
// chain found, counts what each holds, and starts a placed conversion on its
// chain or not at all. Choosing the chain is the playback decision's.

// chainRun is a chain and when it was last used.
type chainRun struct {
	Chain
	woken atomic.Int64 // last use or wake, in Unix nanoseconds
}

func (c *chainRun) used() { c.woken.Store(time.Now().UnixNano()) }

// awakeFor: a laptop's Nvidia card sleeps 5 s after its last use.
const awakeFor = 5 * time.Second

func (c *chainRun) awake() bool {
	return c.Integrated || time.Since(time.Unix(0, c.woken.Load())) < awakeFor
}

// applyHardware sets what a chain does on an encode planned for it.
func applyHardware(enc *VideoEncode, hw Hardware) {
	enc.Hardware = hw.Name
	enc.ZScale = hw.SoftToneMap // the filters it tried are zscale's
	enc.CardTones = hw.ToneFilterCUDA || hw.ToneFilterVulkan || hw.ToneFilterVulkanVAAPI
	enc.CardTonesVAAPI = hw.ToneFilterVulkanVAAPI && !hw.ToneFilterVulkan
	enc.CardTonesVAAPIDirect = enc.CardTonesVAAPI && hw.ToneFilterVulkanVAAPIDirect
	enc.LowPower, enc.LowPowerHEVC = hw.LowPower, hw.LowPowerHEVC
	enc.CardDeinterlace = hw.DeinterlaceCard
	enc.CardOverlay = hw.OverlayCard
	enc.QSV = hw.EncoderQSV
	enc.CardTonesDoVi = hw.CardToneDoVi
	enc.CardTonesP010 = hw.ToneFilterP010
	enc.NVENC11 = hw.NVENC11
	enc.HEVCBFrames = hw.HEVCBFrames
	enc.FrameQueue1 = hw.FrameQueue1
	enc.MFCDeviceOnly = hw.MFCDeviceOnly
	enc.G2DDeviceOnly = hw.G2DDeviceOnly
	if hw.HEVCHeight16 && (enc.HEVC || enc.KeepHDR) {
		enc.Height -= enc.Height % 16 // Hardware.HEVCHeight16
	}
}

// chainNamed finds a chain by name, the processor included once timed.
func (m *Manager) chainNamed(name string) (*chainRun, Hardware, bool) {
	if name == ChainProcessor {
		if p := m.proc.Load(); p != nil {
			return nil, *p, true
		}
		return nil, Hardware{}, false
	}
	if c := m.chainRunNamed(name); c != nil {
		return c, c.Hardware, true
	}
	return nil, Hardware{}, false
}

func (m *Manager) chainRunNamed(name string) *chainRun {
	if name == "" {
		return nil
	}
	for _, c := range m.chains {
		if c.Hardware.Name == name {
			return c
		}
	}
	return nil
}

// processorShare: conversions decoded on the processor (hybrid or all
// there), a quarter of its logical processors, at least one.
func processorShare() int { return max(runtime.NumCPU()/4, 1) }

// maxRuns: sessions with a run, copies included. With every chain, room for
// each chain's own, the processor's and two copies.
func (m *Manager) maxRuns() int {
	n := m.o.MaxRuns
	if !m.autoRuns {
		return n
	}
	n = max(n, m.o.MaxEncodes+m.hybridMax()+2)
	if m.costModel("") != nil {
		n = max(n, m.singleMost()+m.hybridMax()+2)
	}
	if m.place.AllCards {
		all := processorShare() + 2
		for _, c := range m.chains {
			all += m.runsOf(c)
		}
		n = max(n, all)
	}
	return n
}

// runsOf: conversions a chain takes at most.
func (m *Manager) runsOf(c *chainRun) int {
	if n := m.place.MaxEncodes[c.Hardware.Name]; n > 0 {
		return n
	}
	// NVENC holds 8 sessions on a consumer card; twice the measured count
	// lets small sources share what large ones use up.
	return 2 * max(c.Hardware.MaxEncodes, 1)
}

// roomOf: what a chain holds, in loads; +Inf when the administrator set a
// count of conversions instead.
func (m *Manager) roomOf(c *chainRun) float64 {
	if m.place.MaxEncodes[c.Hardware.Name] > 0 {
		return math.Inf(1)
	}
	if c.Capacity > 0 {
		return c.Capacity
	}
	return float64(max(c.Hardware.MaxEncodes, 1))
}

func (m *Manager) enabled(name string) bool {
	return !slices.Contains(m.place.Disabled, name)
}

// roomFor says, under mu, whether a placed conversion fits its chain now,
// self (the session's run it replaces, or the one going on) left out. A seek
// or a track change on the chain it already holds always does. A run over,
// or stopped ahead, holds no place (release.go).
func (m *Manager) roomFor(spec Spec, self, prev *entry) (ok bool, why string) {
	if prev != nil && prev.chain == spec.Chain && prev.encode && !prev.released {
		return true, ""
	}
	if spec.Encode == nil {
		return true, "" // a copy: no chain to hold
	}
	onProcessor := spec.Chain == ChainProcessor || spec.Hybrid
	if !m.enabled(spec.Chain) || (spec.Chain == ChainProcessor && !m.place.Processor) || (spec.Hybrid && !m.hybrid.Load()) {
		return false, "not_allowed"
	}
	if !spec.Hybrid && m.chainSlow(spec.Chain) {
		return false, "slow" // short of time now (pace.go)
	}
	var load, cost float64
	var mem, coming int64
	runs, proc := 0, 0
	for _, e := range m.sessions {
		if e == self || !e.encode || e.released || e.ended() {
			continue
		}
		if e.chain == spec.Chain {
			runs++
			load += e.load
			cost += e.ccost
			mem += e.mem
		}
		if !e.shown && time.Since(e.started) < settling {
			coming += e.sys
		}
		if e.hybrid || e.chain == ChainProcessor {
			proc++
		}
	}
	if onProcessor && proc >= processorShare() {
		return false, "processor_share"
	}
	// Every conversion takes some of the system's memory, on a card too: a
	// conversion killed for want of it is a viewer lost.
	if free := memAvailable(); free > 0 && free-coming-m.systemCost(spec) < systemSpare {
		return false, "system_memory"
	}
	if spec.Chain == ChainProcessor {
		return true, ""
	}
	c := m.chainRunNamed(spec.Chain)
	if c == nil || (spec.Hybrid && !c.Hardware.HybridDecode) {
		return false, "no_such_chain"
	}
	if spec.Hybrid {
		if most, ok := m.benchHybrid(spec.Chain); ok && m.hybridOn(spec.Chain, self) >= most {
			return false, "hybrid_measured"
		}
	}
	share := 1.0
	if m.place.MaxEncodes[c.Hardware.Name] <= 0 {
		share = m.share() // the mode's budget of the chain (Policy.Budget)
	}
	if runs >= scaled(m.runsOf(c), share) {
		return false, "conversions"
	}
	// A hybrid one leaves the card's decoder alone: only its memory counts.
	full := load+spec.Load > m.roomOf(c)*share+1e-9
	if c.Hardware.EncodeCost != nil && m.place.MaxEncodes[c.Hardware.Name] == 0 {
		// A card that says what each conversion costs it (the N100) is full
		// by those costs, as with one card (Manager.start), its own count at
		// most: by loads, max took 9 there, every viewer then waiting
		// (2026-12-10).
		full = runs >= scaled(max(c.Hardware.MaxEncodes, 1), share) || cost+m.chainCost(spec) > share+costSlack
	}
	if !spec.Hybrid && full && !m.measuredRoom(spec, self, runs, c.Kind == "nvidia") {
		// Beyond the detection's room, and the bench's model (CostModel)
		// measured none either.
		return false, "load"
	}
	if c.MemoryBudget > 0 && mem+spec.Memory > c.MemoryBudget {
		return false, "card_memory"
	}
	return true, ""
}

// systemSpare: the system memory a conversion on an iGPU leaves to the rest.
const systemSpare = 1 << 30

// systemCost: what a placed conversion takes of the system's memory. On an
// iGPU, its estimate (SharedMemory); on a card, FFmpeg's own with one decoder
// thread (maxrss 249 MB, 4K HDR10 on the RTX 3050, 2026-11-29); decoded on the
// processor, a 4K film's pictures as well (741 to 914 MB measured).
func (m *Manager) systemCost(spec Spec) int64 {
	switch c := m.chainRunNamed(spec.Chain); {
	case spec.Chain == ChainProcessor || spec.Hybrid:
		return 900 << 20
	case c != nil && c.SystemMemory:
		return spec.Memory
	}
	return 250 << 20
}

// settling: a conversion that has not made its first segment yet counts by
// its estimate, at most this long: its memory does not show in the system's
// before (four placed in 0.6 s on the live laptop, 2026-11-29, ran it out of
// memory), and counting it twice after refused viewers the memory could hold.
const settling = 20 * time.Second

// StartFirst starts the first of these conversions, each planned for its
// chain, that its chain has room for, and says which (ADR 0061 § 3): the
// room is checked and taken at once, so two playbacks placed together never
// both take the last place.
//
// The cards first as they are, then, before a lesser picture (another card's
// plan, the hybrid ones, the processor), the cards giving the best picture
// again with a run far ahead lending its place (release_pool.go): it costs
// that run nothing it will not make up. On the laptop, the RTX alone keeps
// each scene's peak in HDR10 films: with it full, a new viewer took the
// iGPU's lesser tones before a place lent there (2026-12-06).
func (m *Manager) StartFirst(ctx context.Context, sessionID id.ID, specs []Spec) (int, error) {
	lendTried := false
	lend := func(upTo int) (int, error, bool) {
		lendTried = true
		for j, s := range specs[:upTo] {
			if !poolable(s) && !hybridPoolable(s) {
				continue
			}
			err := m.start(ctx, sessionID, s, startOpts{lend: true, alts: alternatives(specs, j)})
			if !errors.Is(err, ErrChainFull) {
				return j, err, true
			}
		}
		return -1, nil, false
	}
	for i, spec := range specs {
		if !lendTried && (!poolable(spec) || !samePicture(spec.Encode, specs[0].Encode)) {
			if j, err, done := lend(i); done {
				return j, err
			}
		}
		err := m.start(ctx, sessionID, spec, startOpts{alts: alternatives(specs, i)})
		if errors.Is(err, ErrChainFull) {
			continue
		}
		return i, err
	}
	if !lendTried {
		if j, err, done := lend(len(specs)); done {
			return j, err
		}
	} else {
		// The hybrid ones last: a run far ahead lends its encoder and its
		// share of the processor (ADR 0062), the cards' own having lent first.
		for j, s := range specs {
			if !hybridPoolable(s) {
				continue
			}
			err := m.start(ctx, sessionID, s, startOpts{lend: true, alts: alternatives(specs, j)})
			if !errors.Is(err, ErrChainFull) {
				return j, err
			}
		}
	}
	return -1, m.refused(ctx, "every_chain_full", slog.Int("specs", len(specs)))
}

// Placement is the administrator's choice in force.
func (m *Manager) Placement() Placement {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := clonePlacement(m.place)
	p.Hybrid = m.hybrid.Load()
	return p
}

// SetPlacement changes it: from the next conversion on, what runs is not
// touched. A chain's MaxEncodes beyond what the bench measured it holding
// is brought down to it (Bound). With every chain and the processor, it is
// timed once, in the background.
func (m *Manager) SetPlacement(p Placement) {
	m.mu.Lock()
	bp, over := Bound(Policy{Placement: p}, m.bench)
	m.place = clonePlacement(bp.Placement)
	m.mu.Unlock()
	if len(over) > 0 {
		m.o.Logger.Warn("transcoding: places beyond the bench brought down", slog.Any("chains", over))
		p = bp.Placement
	}
	hybrid := m.hybrid.Load()
	if p.AllCards && (p.Processor || hybrid) {
		m.timeProcessor() // the hybrid ones ask it too
	}
	m.o.Logger.Info("transcoding: placement set", slog.Bool("all_cards", p.AllCards), slog.Any("disabled", p.Disabled), slog.Any("order", p.Order),
		slog.Any("max_encodes", p.MaxEncodes), slog.Bool("reserve", p.Reserve), slog.Bool("hybrid", hybrid), slog.Bool("processor", p.Processor))
}

func clonePlacement(p Placement) Placement {
	p.Disabled = slices.Clone(p.Disabled)
	p.Order = slices.Clone(p.Order)
	if p.MaxEncodes != nil {
		mx := make(map[string]int, len(p.MaxEncodes))
		for k, v := range p.MaxEncodes {
			mx[k] = v
		}
		p.MaxEncodes = mx
	}
	return p
}

// timeProcessor times the processor once, after the detection.
func (m *Manager) timeProcessor() {
	t, ok := m.engine.(ProcessorTimer)
	if !ok || !m.procTiming.CompareAndSwap(false, true) {
		return
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		select {
		case <-m.ready:
		case <-m.ctx.Done():
			return
		}
		if len(m.chains) == 0 {
			return // the processor is already the one chain
		}
		ctx, cancel := context.WithTimeout(m.ctx, time.Minute)
		defer cancel()
		hw := t.Processor(ctx)
		if hw.SoftwareEncode <= 0 {
			m.o.Logger.Warn("transcoding: the processor could not be timed: it takes no conversion beside the cards")
			m.procTiming.Store(false)
			return
		}
		m.proc.Store(&hw)
		m.o.Logger.Info("transcoding: processor timed as a chain", slog.Int("max_height", hw.MaxHeight),
			slog.Float64("encode_mpx_s", math.Round(hw.SoftwareEncode/1e5)/10),
			slog.Float64("decode_h264_mpx_s", math.Round(hw.SoftwareDecode["h264"]/1e5)/10),
			slog.Float64("decode_hevc_mpx_s", math.Round(hw.SoftwareDecode["hevc"]/1e5)/10),
			slog.Float64("decode_hevc8_mpx_s", math.Round(hw.SoftwareDecode["hevc8"]/1e5)/10))
	}()
}

// Chains: every chain as it stands, the processor last once timed. Waits
// for the detection.
func (m *Manager) Chains() []ChainState {
	<-m.ready
	m.mu.Lock()
	defer m.mu.Unlock()
	var hws []Hardware
	for _, c := range m.chains {
		if m.enabled(c.Hardware.Name) {
			hws = append(hws, c.Hardware)
		}
	}
	excl := Exclusives(hws)
	free := memAvailable()
	out := make([]ChainState, 0, len(m.chains)+1)
	k := 0
	for _, c := range m.chains {
		st := ChainState{Chain: c.Chain, Enabled: m.enabled(c.Hardware.Name), Room: m.roomOf(c), MaxRuns: m.runsOf(c), Awake: c.awake()}
		if st.Enabled {
			st.Exclusives = excl[k]
			k++
		}
		if c.SystemMemory {
			st.FreeSystem = free
		}
		st.MaxPlaces = m.bench.MaxPlaces(c.Hardware.Name)
		if cb, ok := benchOf(m.bench, c.Hardware.Name); ok {
			st.Sharing, st.SharingViewers = cb.Sharing, cb.SharingViewers
		}
		m.usage(&st)
		out = append(out, st)
	}
	if p := m.proc.Load(); p != nil {
		n := processorShare()
		st := ChainState{Chain: Chain{Hardware: *p, Kind: ChainProcessor, Label: ChainProcessor, Integrated: true}, Enabled: m.place.Processor,
			Room: float64(n), MaxRuns: n, Awake: true, MaxPlaces: m.bench.MaxPlaces(ChainProcessor)}
		m.usage(&st)
		out = append(out, st)
	}
	return out
}

// usage counts, under mu, what a chain's conversions hold: one over, or
// stopped ahead (release.go), holds nothing.
func (m *Manager) usage(st *ChainState) {
	name := st.Hardware.Name
	if st.Kind == ChainProcessor {
		name = ChainProcessor
	}
	for _, e := range m.sessions {
		if !e.encode || m.chainOf(e) != name || e.released || e.ended() {
			continue
		}
		st.Runs++
		st.Load += e.load
		st.Memory += e.mem
		if e.hybrid {
			st.Hybrid++
		}
		st.Awake = true
	}
	if name == ChainProcessor {
		// Hybrid conversions take the processor's share too.
		for _, e := range m.sessions {
			if e.hybrid && !e.released && !e.ended() && m.chainOf(e) != ChainProcessor {
				st.Hybrid++
			}
		}
	}
}

// chainOf: the chain a conversion runs on. Not placed (one card, e.chain
// ""), the card in use, or the processor when it went there; before, the
// administration showed 0 conversions while 8 ran (N100, 2026-12-10).
// Called under mu.
func (m *Manager) chainOf(e *entry) string {
	switch {
	case e.chain != "":
		return e.chain
	case e.cpu || (e.soft && !e.hybrid):
		return ChainProcessor
	}
	return m.hardware.Name
}

// CardRoom says whether the chain named name has room for bytes more of its
// card's memory beside the conversions on it: the engine's reserve waiting
// there takes nothing a conversion would need (ffmpeg.SetReserveGate). A
// chain without a known budget has room; none has before the detection.
func (m *Manager) CardRoom(name string, bytes int64) bool {
	select {
	case <-m.ready:
	default:
		return false // still detecting: no budget known yet
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.chainRunNamed(name)
	if c == nil {
		return false
	}
	if c.MemoryBudget <= 0 {
		return true
	}
	var mem int64
	for _, e := range m.sessions {
		if e.encode && !e.released && !e.ended() && e.chain == name {
			mem += e.mem
		}
	}
	return mem+bytes <= c.MemoryBudget
}

// WakeChain wakes one chain ahead of a playback planned for it (ADR 0061
// § 4): the one the plan chose, and it alone.
func (m *Manager) WakeChain(name string) {
	w, ok := m.engine.(Waker)
	if !ok {
		return
	}
	select {
	case <-m.ready:
	default:
		return
	}
	c := m.chainRunNamed(name)
	if c == nil || c.Integrated {
		return
	}
	now, last := time.Now().UnixNano(), c.woken.Load()
	if now-last < int64(wakeEvery) || !c.woken.CompareAndSwap(last, now) {
		return
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		defer cancel()
		w.Wake(ctx, name)
	}()
}

// logChains writes one line per chain found.
func (m *Manager) logChains() {
	var hws []Hardware
	for _, c := range m.chains {
		hws = append(hws, c.Hardware)
	}
	excl := Exclusives(hws)
	for i, c := range m.chains {
		m.o.Logger.Info("transcoding: chain found", slog.String("name", c.Hardware.Name), slog.String("label", c.Label),
			slog.String("driver", c.Driver), slog.Bool("integrated", c.Integrated), slog.Int("max_encodes", c.Hardware.MaxEncodes),
			slog.Float64("capacity", c.Capacity), slog.Int64("memory_budget_mb", c.MemoryBudget>>20),
			slog.String("abilities", strings.Join(Abilities(c.Hardware), ",")), slog.String("exclusives", strings.Join(excl[i], ",")))
	}
}

// memAvailable: the system's available memory (MemAvailable), 0 when unknown.
var memAvailable = func() int64 {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "MemAvailable:"); ok {
			kb, err := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "kB")), 10, 64)
			if err != nil {
				return 0
			}
			return kb << 10
		}
	}
	return 0
}
