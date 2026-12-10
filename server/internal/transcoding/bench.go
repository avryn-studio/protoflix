package transcoding

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/platform/id"
)

// The quick bench (ADR 0062 § 4): on each chain, how many conversions of
// each reference source keep 1.2 times real time together, what bounds
// them, the processor's share they take and, where the machine says it,
// the watts. On samples the machine makes itself, as the chains' probe at
// startup does: no film is needed. Each count is found in a few steps of a
// few seconds, each step running that many conversions at once through the
// engine as a playback would; the total speed of one step says where to
// look next.
//
// It never disturbs a viewer: a playback that starts stops the step under
// way at once (Start), and the bench waits for the server to be idle again
// before it goes on, from that step.

// BenchSource is one of the bench's two reference sources.
type BenchSource struct {
	Name                   string
	Codec, Profile, PixFmt string
	BitDepth               int
	Width, Height          int
	FPS                    float64
	// HDR10: PQ, BT.2020, a mastering display of 1000 nits.
	HDR10   bool
	BitRate int64
}

// The two reference sources (ADR 0062 § 3): every machine is compared on them.
var (
	Bench4K   = BenchSource{Name: "4k_hdr10_hevc", Codec: "hevc", Profile: "Main 10", PixFmt: "yuv420p10le", BitDepth: 10, Width: 3840, Height: 2160, FPS: 24, HDR10: true, BitRate: 40e6}
	Bench1080 = BenchSource{Name: "1080p_h264", Codec: "h264", Profile: "High", PixFmt: "yuv420p", BitDepth: 8, Width: 1920, Height: 1080, FPS: 24, BitRate: 20e6}
	// The same at a film's lighter bitrate: what the bitrate changes in the
	// decoder's time (CostModel).
	Bench4KLight   = lighter(Bench4K, 12e6)
	Bench1080Light = lighter(Bench1080, 6e6)
)

func lighter(s BenchSource, rate int64) BenchSource {
	s.Name += "_light"
	s.BitRate = rate
	return s
}

// light: the source's lighter twin.
func (s BenchSource) light() BenchSource {
	if s.Codec == Bench4K.Codec {
		return Bench4KLight
	}
	return Bench1080Light
}

// Source is the source as the chains' Decodes asks it.
func (s BenchSource) Source() Source {
	return Source{Codec: s.Codec, Profile: s.Profile, PixFmt: s.PixFmt, BitDepth: s.BitDepth, Width: s.Width, Height: s.Height}
}

// BenchSeconds: each sample's length. FFmpeg reads the first minute at once
// (-readrate_initial_burst), so nothing the bench times is held to 1.5 times
// real time.
const BenchSeconds = 60

// Bencher is an engine that can run the quick bench.
type Bencher interface {
	// BenchSamples writes each source in dir, BenchSeconds long, made on
	// this machine; it returns each one's file name in dir, by source name.
	BenchSamples(ctx context.Context, dir string, chains []Chain, sources []BenchSource) (map[string]string, error)
	// PowerMeter reads the watts a chain draws (ChainProcessor: the
	// processor's package); nil where this machine does not say.
	PowerMeter(c Chain) PowerMeter
	// CPUTimes: the processors' busy and total time since boot, in any
	// unit; false where unknown.
	CPUTimes() (busy, total float64, ok bool)
	// BenchInfo: what the fingerprint is made of, beside the chains' names.
	BenchInfo(ctx context.Context, chains []Chain) BenchInfo
	// StartDecode decodes spec's video as Start would, and throws the
	// pictures away: what the decoder alone costs.
	StartDecode(ctx context.Context, spec Spec, dir string) (Run, error)
}

// PowerMeter reads a chain's power.
type PowerMeter interface {
	// Watts: drawn now, or since the last call for an energy counter.
	Watts() (float64, bool)
}

// BenchInfo is what the fingerprint holds beside the chains' names.
type BenchInfo struct {
	FFmpeg string
	// Drivers: by chain name.
	Drivers map[string]string
	CPU     string
}

// BenchPlanner makes the conversion the bench times for a source on a chain,
// as a playback would plan it (playback.BenchPlan); false: that chain does
// not convert it. rel is the sample's name in root.
type BenchPlanner func(hw Hardware, src BenchSource, root, rel string) (Spec, bool)

// SetBenchPlanner gives the bench playback's plans (nil: its own, close to them).
func (m *Manager) SetBenchPlanner(p BenchPlanner) {
	m.mu.Lock()
	m.benchPlan = p
	m.mu.Unlock()
}

// Errors of RunBench.
var (
	ErrNoBench      = errors.New("transcoding: this engine has no bench")
	ErrBenchRunning = errors.New("transcoding: a bench is already running")
)

// The bench's times. Variables, so that tests can shrink them.
var (
	// benchQuiet: after the last playback, the server idle this long before
	// the bench goes on.
	benchQuiet = 2 * time.Minute
	// benchWindow: what a step times, once each conversion made its first
	// segment (benchFirst at most).
	benchWindow = 3 * time.Second
	benchFirst  = 20 * time.Second
	// benchIdle: the idle watts are read this long.
	benchIdle = time.Second
	// benchSteps: steps per count at most.
	benchSteps = 5
)

// benchKeep: each conversion keeps this many times real time, as the cards'
// capacities count it (Chain.Capacity).
const benchKeep = 1.2

// nvidiaSessions: a consumer Nvidia card opens 8 NVENC sessions at most.
const nvidiaSessions = 8

// cpuBound: a step with the processors this busy is bounded by them.
const cpuBound = 0.9

// Benching: the quick bench is under way, measuring or waiting for the
// server to be idle.
func (m *Manager) Benching() bool { return m.benching.Load() }

// Fingerprint names what the bench measured (ADR 0062 § 4): the chains,
// their drivers, our FFmpeg's version, the processor's model and logical
// count. Another one asks for a new bench. Read once.
func (m *Manager) Fingerprint() string {
	<-m.ready
	m.fpOnce.Do(func() {
		chains := m.benchChains()
		var info BenchInfo
		if b, ok := m.engine.(Bencher); ok {
			ctx, cancel := context.WithTimeout(m.ctx, 15*time.Second)
			info = b.BenchInfo(ctx, chains)
			cancel()
		}
		m.fingerprint = fingerprint(chains, info, runtime.NumCPU())
	})
	return m.fingerprint
}

// fingerprint: one line, the same for the same machine.
func fingerprint(chains []Chain, info BenchInfo, cpus int) string {
	parts := []string{"ffmpeg " + cmp.Or(info.FFmpeg, "?"), fmt.Sprintf("cpu %s ×%d", cmp.Or(info.CPU, runtime.GOARCH), cpus)}
	for _, c := range chains {
		if c.Kind == ChainProcessor {
			continue
		}
		p := c.Hardware.Name
		if c.Label != "" && c.Label != p {
			p += " (" + c.Label + ")"
		}
		if d := info.Drivers[c.Hardware.Name]; d != "" {
			p += " " + d
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, " | ")
}

// benchChains: every hardware chain found, then the processor.
func (m *Manager) benchChains() []Chain {
	var out []Chain
	for _, c := range m.chains {
		out = append(out, c.Chain)
	}
	switch {
	case len(m.chains) == 0:
		out = append(out, Chain{Hardware: m.hardware, Kind: ChainProcessor, Label: ChainProcessor})
	case m.proc.Load() != nil:
		out = append(out, Chain{Hardware: *m.proc.Load(), Kind: ChainProcessor, Label: ChainProcessor})
	}
	return out
}

// RunBench measures every chain, the processor last (ADR 0062 § 4). It waits
// for the server to be idle, and stops at once for a playback, going on
// once idle again; ctx ends it. Its result is for SetBench and the settings.
func (m *Manager) RunBench(ctx context.Context) (*Bench, error) {
	select {
	case <-m.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	b, ok := m.engine.(Bencher)
	if !ok {
		return nil, ErrNoBench
	}
	if !m.benching.CompareAndSwap(false, true) {
		return nil, ErrBenchRunning
	}
	defer m.benching.Store(false)
	if len(m.chains) > 0 && m.proc.Load() == nil {
		// The processor is a chain of its own: timed now if it never was.
		if t, ok := m.engine.(ProcessorTimer); ok {
			tctx, cancel := context.WithTimeout(ctx, time.Minute)
			if hw := t.Processor(tctx); hw.SoftwareEncode > 0 {
				m.proc.Store(&hw)
			}
			cancel()
		}
	}
	root := filepath.Join(m.o.Dir, id.New().String()) // removed at startup if left behind
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("transcoding: %w", err)
	}
	defer os.RemoveAll(root)
	chains := m.benchChains()
	bench := &Bench{Fingerprint: m.Fingerprint(), Chains: map[string]ChainBench{}}
	if err := m.waitIdle(ctx); err != nil {
		return nil, err
	}
	sources := []BenchSource{Bench4K, Bench1080, Bench4KLight, Bench1080Light}
	dir := filepath.Join(root, "samples")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("transcoding: %w", err)
	}
	samples, err := b.BenchSamples(ctx, dir, chains, sources)
	if err != nil {
		return nil, fmt.Errorf("transcoding: bench samples: %w", err)
	}
	r := &benchRun{m: m, b: b, root: root, samples: samples, cpus: runtime.NumCPU()}
	for _, c := range chains {
		name := c.Hardware.Name
		if c.Kind == ChainProcessor {
			name = ChainProcessor
		}
		cb, err := r.chain(ctx, c)
		if err != nil {
			return nil, err
		}
		bench.Chains[name] = cb
		m.o.Logger.Info("transcoding: chain benched", slog.String("chain", name), slog.Int("viewers_4k", cb.Viewers4K), slog.Int("viewers_1080", cb.Viewers1080),
			slog.Int("hybrid_4k", cb.Hybrid4K), slog.Float64("speed_4k", cb.Speed4K), slog.Float64("speed_1080", cb.Speed1080), slog.Float64("cpu_share", cb.CPUShare),
			slog.Bool("watts_measured", cb.WattsMeasured), slog.Float64("watts_idle", cb.WattsIdle), slog.Float64("watts_busy", cb.WattsBusy),
			slog.String("limits", strings.Join(cb.Limits, ",")))
	}
	bench.At = time.Now().UTC()
	return bench, nil
}

// waitIdle returns once no session has been there for benchQuiet: at once
// on a server nobody has watched.
// It says in the journal when it had to wait, and when the bench goes on.
func (m *Manager) waitIdle(ctx context.Context) error {
	var quietSince time.Time
	waited := false
	t := time.NewTicker(min(m.o.WatchEvery, time.Second))
	defer t.Stop()
	for {
		if m.busy() {
			quietSince = time.Now()
		} else if at := time.Unix(0, m.playAt.Load()); at.After(quietSince) {
			quietSince = at
		} else if time.Since(quietSince) >= benchQuiet {
			if waited {
				m.o.Logger.Info("transcoding: bench goes on, the server is idle")
			}
			return nil
		}
		if !waited && !quietSince.IsZero() && time.Since(quietSince) < benchQuiet {
			waited = true
			m.o.Logger.Info("transcoding: bench waits for no one to watch", slog.Duration("quiet", benchQuiet))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.ctx.Done():
			return context.Canceled
		case <-t.C:
		}
	}
}

// stopBench stops the bench's step under way, if any, and returns once its
// conversions have ended: a playback starts (Start).
func (m *Manager) stopBench() {
	m.playAt.Store(time.Now().UnixNano())
	m.benchMu.Lock()
	cancel, done := m.benchCancel, m.benchDone
	m.benchMu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

// busy: a session is there, playing or stopped ahead of its player.
func (m *Manager) busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions) > 0
}

// errInterrupted: a playback started during a step.
var errInterrupted = errors.New("transcoding: bench step interrupted")

// benchRun is one bench under way.
type benchRun struct {
	m       *Manager
	b       Bencher
	root    string
	samples map[string]string
	cpus    int
	step    int
}

// stepResult is one step: n conversions at once.
type stepResult struct {
	n        int
	speeds   []float64 // each one's, in times real time
	failed   bool      // one could not start, or ended on its own
	why      string    // what failed, for the log
	cpu      float64   // the processors' busy share, 0 to 1; -1: unknown
	watts    float64
	measured bool
}

// ok: each one kept keep times real time.
func (s stepResult) ok(keep float64) bool {
	if s.failed || len(s.speeds) < s.n {
		return false
	}
	for _, v := range s.speeds {
		if v < keep {
			return false
		}
	}
	return true
}

func (s stepResult) total() float64 {
	t := 0.0
	for _, v := range s.speeds {
		t += v
	}
	return t
}

func (s stepResult) slowest() float64 {
	if len(s.speeds) == 0 {
		return 0
	}
	return slices.Min(s.speeds)
}

// chain measures one chain.
func (r *benchRun) chain(ctx context.Context, c Chain) (ChainBench, error) {
	var cb ChainBench
	meter := r.b.PowerMeter(c)
	if meter != nil {
		if err := r.m.waitIdle(ctx); err != nil {
			return cb, err
		}
		cb.WattsIdle, cb.WattsMeasured = idleWatts(ctx, meter)
	}
	limits := map[string]bool{}
	var best4K stepResult
	keep := benchKeep
	if c.Kind != ChainProcessor {
		keep = r.m.keepFor(c.Hardware.Name)
	}
	var cm CostModel
	for _, src := range []BenchSource{Bench4K, Bench1080} {
		spec, ok := r.plan(c, src)
		if !ok {
			continue
		}
		most, why := r.most(c, src, spec)
		n, good, bad, err := r.count(ctx, c, spec, most, meter, keep)
		if err != nil {
			return cb, err
		}
		if c.Kind != ChainProcessor {
			if err := r.cost(ctx, c, src, spec, most, n, good, bad, meter, &cm); err != nil {
				return cb, err
			}
		}
		switch {
		case n >= most:
			limits[why] = true
		case n < most:
			switch {
			case c.Kind == ChainProcessor, bad.cpu >= cpuBound:
				limits[LimitCPU] = true
			case c.SystemMemory && bad.failed:
				limits[LimitMemory] = true
			default:
				limits[LimitDecoder] = true
			}
		}
		if v, gain := sharingOf(n, most, good.slowest(), c.Hardware.EncodeCost != nil); c.Kind != ChainProcessor && (cb.Sharing == "" || src == Bench4K && v != "") {
			cb.Sharing, cb.SharingViewers = v, gain
		}
		if src == Bench4K {
			cb.Viewers4K, cb.Speed4K, best4K, cb.Most4K = n, good.slowest(), good, most
		} else {
			cb.Viewers1080, cb.Speed1080, cb.Most1080 = n, good.slowest(), most
		}
		if n > 0 && good.measured && good.watts > cb.WattsBusy {
			cb.WattsBusy = good.watts
		}
	}
	if best4K.cpu >= 0 {
		cb.CPUShare = best4K.cpu
	}
	if len(cm.Decode) > 0 {
		cb.Cost = &cm
	}
	if h, step, measured, err := r.hybrid(ctx, c, cb.Viewers4K, meter, keep); err != nil {
		return cb, err
	} else if cb.HybridMeasured = measured; h > 0 {
		cb.Hybrid4K = h
		if step.cpu >= 0 {
			cb.HybridCPUShare = math.Round(step.cpu*100) / 100
		}
		if step.measured && step.watts > cb.WattsBusy {
			cb.WattsBusy = step.watts
		}
	}
	if !cb.WattsMeasured {
		cb.WattsIdle, cb.WattsBusy = 0, 0
	}
	for l := range limits {
		cb.Limits = append(cb.Limits, l)
	}
	slices.Sort(cb.Limits)
	cb.MaxPlaces = cb.maxPlaces(c.Kind, c.Hardware.MaxEncodes)
	cb.CPUShare = math.Round(cb.CPUShare*100) / 100
	cb.Speed4K = math.Round(cb.Speed4K*100) / 100
	cb.Speed1080 = math.Round(cb.Speed1080*100) / 100
	cb.WattsIdle = math.Round(cb.WattsIdle*10) / 10
	cb.WattsBusy = math.Round(cb.WattsBusy*10) / 10
	return cb, nil
}

// plan is the bench's conversion of src on c, the chain's hardware set.
func (r *benchRun) plan(c Chain, src BenchSource) (Spec, bool) {
	rel, ok := r.samples[src.Name]
	if !ok {
		return Spec{}, false
	}
	r.m.mu.Lock()
	planner := r.m.benchPlan
	r.m.mu.Unlock()
	if planner == nil {
		planner = defaultBenchPlan
	}
	spec, ok := planner(c.Hardware, src, filepath.Join(r.root, "samples"), rel)
	if !ok || spec.Encode == nil {
		return Spec{}, false
	}
	enc := *spec.Encode
	enc.SourceBitrate = src.BitRate
	if c.Kind == ChainProcessor {
		// All on the processor, whatever the plan made for a card.
		enc.Hardware, enc.HWDecode, enc.Hybrid = "", false, false
	} else {
		applyHardware(&enc, c.Hardware)
	}
	spec.Encode = &enc
	spec.Chain, spec.Hybrid, spec.KeepUp, spec.Part, spec.Seek = "", false, nil, nil, 0
	return spec, true
}

// defaultBenchPlan: the plan a browser's playback makes for these sources,
// 1080p in H.264 (playback.BenchPlan is the exact one).
func defaultBenchPlan(hw Hardware, src BenchSource, root, rel string) (Spec, bool) {
	s := src.Source()
	dec := hw.Decodes != nil && hw.Decodes(s)
	enc := &VideoEncode{Width: 1920, Height: 1080, Bitrate: 8e6, SourceWidth: src.Width, SourceHeight: src.Height,
		SourceFrameRate: src.FPS, SourceBitDepth: src.BitDepth, HWDecode: dec}
	if hw.Name != "" {
		enc.Bitrate = 12e6
	}
	if src.HDR10 {
		if !hw.ToneMap && !hw.SoftToneMap {
			return Spec{}, false
		}
		enc.ToneMap, enc.TonePeakNits = true, 1000
		if !hw.ToneMap {
			enc.SoftToneMap = true
			enc.ToneFilter, enc.ToneDynamic = hw.ToneFilter, hw.ToneFilterDynamic
			enc.HWDecode = dec && hw.DecodesBeforeSoftToneMap
		}
	} else {
		enc.Bitrate = 54e5 // a client held to 6 Mb/s
	}
	return Spec{Root: root, RelPath: rel, VideoIndex: 0, VideoCodec: src.Codec, AudioIndex: -1, Encode: enc}, true
}

// most: conversions of spec the chain may hold at most, and what bounds it.
func (r *benchRun) most(c Chain, src BenchSource, spec Spec) (int, string) {
	if c.Kind == ChainProcessor {
		return processorShare(), LimitCPU
	}
	n, why := 2*max(c.Hardware.MaxEncodes, 1), LimitDecoder
	if c.Kind == "nvidia" {
		n, why = nvidiaSessions, LimitSessions
	}
	if c.MemoryBudget > 0 {
		per := CardMemory(src.Width, src.Height, src.BitDepth, spec.Encode.HWDecode, c.Hardware.LeanCard)
		if k := int(c.MemoryBudget / per); k < n {
			n, why = k, LimitVRAM
		}
	}
	if c.SystemMemory {
		if free := memAvailable(); free > 0 {
			if k := int((free - systemSpare) / SharedMemory(src.Width, src.Height, src.BitDepth)); k < n {
				n, why = max(k, 0), LimitMemory
			}
		}
	}
	return n, why
}

// count finds how many conversions of spec keep keep times real time
// together on c, at most most: the last step that did, and the first above
// it that did not.
func (r *benchRun) count(ctx context.Context, c Chain, spec Spec, most int, meter PowerMeter, keep float64) (int, stepResult, stepResult, error) {
	lo, hi := 0, most+1
	var good, bad stepResult
	bad.cpu = -1
	good.cpu = -1
	room := c.Capacity
	if room <= 0 {
		room = float64(max(c.Hardware.MaxEncodes, 1))
	}
	if c.Kind == ChainProcessor {
		room = float64(processorShare())
	}
	next := min(max(int(room/Load(spec.Encode.SourceWidth, spec.Encode.SourceHeight, spec.Encode.SourceFrameRate)), 1), most)
	for steps := 0; hi-lo > 1 && steps < benchSteps && next > lo && next < hi; steps++ {
		res, err := r.measure(ctx, []benchGroup{{spec: spec, n: next}}, meter)
		if err != nil {
			return 0, good, bad, err
		}
		if res.ok(keep) {
			lo, good = next, res
		} else {
			hi, bad = next, res
		}
		// Where the total speed of this step says the count is.
		guess := int(res.total() / keep)
		if res.failed {
			guess = next - 1
		}
		next = min(max(guess, lo+1), hi-1)
	}
	return lo, good, bad, nil
}

// benchGroup: n conversions of spec in a step; decode: its decoding alone
// (Bencher.StartDecode).
type benchGroup struct {
	spec   Spec
	n      int
	decode bool
}

// hybrid: with n4 decoded on the card, how many more 4K ones decoded on the
// processor keep up beside them, the card full of its own, within its
// sessions and the processor's share. An iGPU too: with one card, the
// server sends it hybrid ones. measured: it was tried; its count then
// bounds them, 0 included (ChainBench.HybridMeasured).
func (r *benchRun) hybrid(ctx context.Context, c Chain, n4 int, meter PowerMeter, keep float64) (n int, best stepResult, measured bool, err error) {
	if c.Kind == ChainProcessor || !c.Hardware.HybridDecode {
		return 0, best, false, nil
	}
	card, ok := r.plan(c, Bench4K)
	if !ok || !card.Encode.HWDecode {
		return 0, best, false, nil
	}
	h := hybridSpec(card)
	most := processorShare()
	if c.Kind == "nvidia" {
		most = min(most, nvidiaSessions-n4)
	}
	if lim := c.Hardware.HybridMax; lim > 0 {
		most = min(most, lim)
	}
	for k := 1; k <= most; k++ {
		res, err := r.measure(ctx, []benchGroup{{spec: h, n: k}, {spec: card, n: n4}}, meter)
		if err != nil {
			return 0, best, false, err
		}
		if !res.ok(keep) {
			break
		}
		n, best = k, res
	}
	return n, best, true, nil
}

// cost measures what src costs c (CostModel), into cm: its whole conversion
// at the lighter bitrate, then its decoding alone at both, each with enough
// at once to saturate the chain; at the heavier bitrate, the count's own
// steps give the whole conversion's. n held together of spec, good the step
// that kept up with them and bad the one above. A step that failed leaves
// src out of the model: its conversions are then counted as the detection
// counts them.
func (r *benchRun) cost(ctx context.Context, c Chain, src BenchSource, spec Spec, most, n int, good, bad stepResult, meter PowerMeter, cm *CostModel) error {
	fullHi := max(saturated(good), saturated(bad))
	if fullHi <= 0 {
		return nil
	}
	// The same conversion of the lighter sample: planned as itself, the
	// 1080p one at 6 Mb/s would be copied for a client held to 6 Mb/s.
	rel, ok := r.samples[src.light().Name]
	if !ok {
		return nil
	}
	lspec := spec
	lspec.RelPath = rel
	lenc := *spec.Encode
	lenc.SourceBitrate = src.light().BitRate
	lspec.Encode = &lenc
	full := min(most, n+1)
	dec := min(most, 2*(n+1))
	fullLo, err := r.measure(ctx, []benchGroup{{spec: lspec, n: full}}, meter)
	if err != nil {
		return err
	}
	decHi, err := r.measure(ctx, []benchGroup{{spec: spec, n: dec, decode: true}}, meter)
	if err != nil {
		return err
	}
	decLo, err := r.measure(ctx, []benchGroup{{spec: lspec, n: dec, decode: true}}, meter)
	if err != nil {
		return err
	}
	tLo, dHi, dLo := saturated(fullLo), saturated(decHi), saturated(decLo)
	if tLo <= 0 || dHi <= 0 || dLo <= 0 {
		return nil
	}
	// The chain's seconds per second of source, for each.
	cfHi, cfLo, cdHi, cdLo := 1/fullHi, 1/tLo, 1/dHi, 1/dLo
	// The encoding: what the whole conversion takes beyond the decoding, at
	// whichever bitrate leaves more; never under a twentieth of the whole.
	ce := max(cfHi-cdHi, cfLo-cdLo, cfHi/20)
	fps := src.FPS
	srcMpx := float64(src.Width*src.Height) / 1e6
	e := spec.Encode
	out := srcMpx
	if e.Width > 0 && e.Height > 0 {
		out = float64(e.Width*e.Height) / 1e6
	}
	ms := func(cost, mpx float64) float64 { return math.Round(cost*1000/(fps*mpx)*1e4) / 1e4 }
	bits := func(rate int64) float64 { return math.Round(float64(rate)/(fps*srcMpx*1e6)*1e4) / 1e4 }
	cm.Decode = append(cm.Decode, DecodeCost{Codec: src.Codec, HW: e.HWDecode,
		LoBits: bits(Bench4KLight.BitRate), Lo: ms(cdLo, srcMpx), HiBits: bits(src.BitRate), Hi: ms(cdHi, srcMpx)})
	if src.Codec != Bench4K.Codec {
		cm.Decode[len(cm.Decode)-1].LoBits = bits(Bench1080Light.BitRate)
	}
	enc := ms(ce, max(out, srcMpx/4))
	if e.ToneMap {
		cm.EncodeTone, cm.ToneSoft = enc, e.SoftToneMap
	} else {
		cm.Encode = enc
	}
	r.m.o.Logger.Info("transcoding: chain cost measured", slog.String("chain", c.Hardware.Name), slog.String("source", src.Name),
		slog.Float64("full_hi", fullHi), slog.Float64("full_lo", tLo), slog.Float64("decode_hi", dHi), slog.Float64("decode_lo", dLo),
		slog.Int("full_n", full), slog.Int("decode_n", dec))
	return nil
}

// saturated: a step's total speed, its chain's whole throughput when it
// was saturated; 0 for one that failed or was not run.
func saturated(s stepResult) float64 {
	if s.failed || s.n == 0 || len(s.speeds) < s.n {
		return 0
	}
	return s.total()
}

// measure runs one step, again from the start if a playback interrupts it.
func (r *benchRun) measure(ctx context.Context, specs []benchGroup, meter PowerMeter) (stepResult, error) {
	for {
		if err := r.m.waitIdle(ctx); err != nil {
			return stepResult{}, err
		}
		res, err := r.stepOnce(ctx, specs, meter)
		if errors.Is(err, errInterrupted) {
			r.m.o.Logger.Info("transcoding: bench stopped for a playback, it goes on once the server is idle")
			continue
		}
		if err == nil && res.failed {
			// What bounds a chain shows here, not in its count alone.
			r.m.o.Logger.Info("transcoding: bench step failed", slog.String("chain", specs[0].spec.Encode.Hardware),
				slog.Int("conversions", res.n), slog.Int("source_height", specs[0].spec.Encode.SourceHeight),
				slog.Bool("decode_only", specs[0].decode), slog.String("why", res.why))
		}
		return res, err
	}
}

// stepOnce runs the groups together, waits for each one's first output, then
// times them over benchWindow.
func (r *benchRun) stepOnce(ctx context.Context, groups []benchGroup, meter PowerMeter) (stepResult, error) {
	step, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	r.m.benchMu.Lock()
	r.m.benchCancel, r.m.benchDone = cancel, done
	r.m.benchMu.Unlock()
	var runs []Run
	defer func() {
		for _, run := range runs {
			run.Stop()
		}
		for _, run := range runs {
			<-run.Done()
		}
		r.m.benchMu.Lock()
		r.m.benchCancel, r.m.benchDone = nil, nil
		r.m.benchMu.Unlock()
		close(done)
	}()
	// A playback that came before this step could be stopped: after it.
	if r.m.busy() || time.Since(time.Unix(0, r.m.playAt.Load())) < benchQuiet {
		return stepResult{}, errInterrupted
	}
	res := stepResult{cpu: -1}
	for _, g := range groups {
		s := g.spec
		res.n += g.n
		for range g.n {
			if step.Err() != nil {
				return res, r.why(ctx)
			}
			r.step++
			dir := filepath.Join(r.root, "r"+strconv.Itoa(r.step))
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return res, fmt.Errorf("transcoding: %w", err)
			}
			var run Run
			var err error
			if g.decode {
				run, err = r.b.StartDecode(step, s, dir)
			} else {
				run, err = r.m.engine.Start(step, s, dir)
			}
			if err != nil {
				if step.Err() != nil {
					return res, r.why(ctx)
				}
				res.failed, res.why = true, fmt.Sprintf("conversion %d did not start: %v", len(runs)+1, err)
				return res, nil
			}
			runs = append(runs, run)
		}
	}
	// Each one's first output: what a viewer waits for is not what is timed.
	deadline := time.Now().Add(benchFirst)
	for {
		all := true
		for _, run := range runs {
			select {
			case <-run.Done():
				res.failed, res.why = true, "one ended before its first output: "+errText(run)
				return res, nil
			default:
			}
			if run.Position() <= 0 {
				all = false
			}
		}
		if all {
			break
		}
		if time.Now().After(deadline) {
			res.failed, res.why = true, fmt.Sprintf("no first output within %s", benchFirst)
			return res, nil
		}
		if err := sleepCtx(step, 50*time.Millisecond); err != nil {
			return res, r.why(ctx)
		}
	}
	b0, t0, cpuOK := r.b.CPUTimes()
	if meter != nil {
		meter.Watts() // an energy counter starts from here
	}
	start := time.Now()
	p0 := make([]time.Duration, len(runs))
	for i, run := range runs {
		p0[i] = run.Position()
	}
	var watts []float64
	window := cmp.Or(r.m.o.BenchWindow, benchWindow)
	tick := min(window/6, time.Second)
	for time.Since(start) < window {
		if err := sleepCtx(step, tick); err != nil {
			return res, r.why(ctx)
		}
		if meter != nil {
			if w, ok := meter.Watts(); ok {
				watts = append(watts, w)
			}
		}
		for _, run := range runs {
			select {
			case <-run.Done():
				res.failed, res.why = true, "one ended while timed: "+errText(run)
				return res, nil
			default:
			}
		}
	}
	elapsed := time.Since(start).Seconds()
	for i, run := range runs {
		res.speeds = append(res.speeds, (run.Position()-p0[i]).Seconds()/elapsed)
	}
	if b1, t1, ok := r.b.CPUTimes(); ok && cpuOK && t1 > t0 {
		res.cpu = min(max((b1-b0)/(t1-t0), 0), 1)
	}
	if len(watts) > 0 {
		res.watts, res.measured = mean(watts), true
	}
	return res, nil
}

// errText: why a run ended, "" when it said nothing.
func errText(run Run) string {
	if err := run.Err(); err != nil {
		return err.Error()
	}
	return "no error"
}

// why: the step ended early, for ctx or for a playback.
func (r *benchRun) why(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errInterrupted
}

func idleWatts(ctx context.Context, meter PowerMeter) (float64, bool) {
	meter.Watts()
	var ws []float64
	for start := time.Now(); time.Since(start) < benchIdle; {
		if sleepCtx(ctx, benchIdle/4) != nil {
			break
		}
		if w, ok := meter.Watts(); ok {
			ws = append(ws, w)
		}
	}
	if len(ws) == 0 {
		return 0, false
	}
	return mean(ws), true
}

func mean(v []float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
