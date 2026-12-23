package transcoding

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/sharedfile"
	"protoflix/server/internal/storage"
)

// Error is a refusal with a stable API code.
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

// ErrorCode is the API code.
func (e *Error) ErrorCode() string { return e.Code }

// HTTPStatus is the HTTP status.
func (e *Error) HTTPStatus() int { return e.Status }

// Refusals (never a silent queue for interactive playback, §5).
var (
	ErrBusy     = &Error{"resources_exhausted", 503, "too many conversions are running on the server"}
	ErrDiskFull = &Error{"resources_exhausted", 503, "not enough free space for temporary segments"}
	ErrStart    = &Error{"transcode_failed", 502, "the media conversion could not start"}
	// ErrStopped: the session was stopped or replaced (a seek, another start)
	// while its conversion was starting; the newer one serves the player. Its
	// code is not an administrator's stop's (playback.ErrStopped): five jumps
	// in a row on the web said « an administrator stopped it » (2026-12-22).
	ErrStopped = &Error{"conversion_replaced", 409, "another start or a stop replaced this conversion while it started"}
)

// Options configure a Manager.
type Options struct {
	Dir        string // working root, emptied at startup
	MaxRuns    int    // concurrent runs; default 4
	MaxEncodes int    // of which video encodes; default 1 per 4 CPUs, at least 1
	// Hybrid: where the card allows it (Hardware.HybridDecode), encodes
	// beyond MaxEncodes, decoded on the processor; a quarter of the logical
	// processors at most, at least 1. Off by default: the administrator's
	// choice (SetHybrid, playback.TranscodeSettings), or PROTOFLIX_TRANSCODE_HYBRID.
	Hybrid      bool
	MinFree     int64         // free bytes required to start; default 2 GiB
	MaxRunBytes int64         // a run stops past this size; default 40 GiB
	FirstOutput time.Duration // wait for the first segment; default 30 s
	StallAfter  time.Duration // no progress: stopped; default 2 min
	WatchEvery  time.Duration // supervision period; default 5 s
	Logger      *slog.Logger
	// Free reads the space left; default storage.FreeBytes (tests).
	Free func(dir string) (int64, bool)
	// BenchWindow: what each step of the quick bench times (bench.go);
	// default 3 s. Longer, to check it against films.
	BenchWindow time.Duration
	// KeepPlaces: no conversion stops ahead to give its place back
	// (release.go). A remote worker's: each of its runs must stay one part,
	// numbered by its coordinator (ADR 0020, step 3d).
	KeepPlaces bool
}

// How far a run works ahead of the player: past pauseAhead it waits, under
// resumeAhead it goes on. The gap leaves it long stretches without working.
const (
	pauseAhead  = 60 * time.Second
	resumeAhead = 30 * time.Second
)

type entry struct {
	softwareFallback bool
	// What the player last said: position, when, and whether it was moving.
	// Without news, a moving player is assumed to go on at real time, so a
	// client that reports nothing never starves.
	clientPos   time.Duration
	clientAt    time.Time
	clientStill bool
	clientKnown bool
	encode      bool
	soft        bool // its video is encoded on the processor
	hybrid      bool // decoded on the processor, encoded by the card (Options.Hybrid)
	// chain: the chain it was placed on (ADR 0061), "" with one chain; load
	// and mem: what it takes there (Spec.Load, Spec.Memory).
	chain string
	load  float64
	mem   int64
	// started: when it was placed; what a new process will take does not
	// show yet in the system's available memory.
	started time.Time
	sys     int64 // of the system's memory, as estimated (systemCost)
	// shown: it made its first segment, so its memory shows in the system's.
	shown bool
	// cpu: all on the processor because the card was full and its memory had
	// no room for one more hybrid (Hardware.HybridMax, Hardware.HybridRoom).
	cpu bool
	// cost: its share of the card (Hardware.EncodeCost), 0 when not counted.
	cost float64
	// ccost: placed on a chain whose card says what each costs
	// (Hardware.EncodeCost), its share of it; 0 elsewhere.
	ccost float64
	// mshare: its share of its chain by the bench's model (CostModel), kept
	// at keepFor; 0 off the card, +Inf when the model does not know it.
	mshare float64
	gen    int
	dir    string
	run    Run
	capped bool
	// "Never pause" (keepup.go): the spec of the current run, the media time
	// the playlist starts at, the part of the playlist being written and the
	// rung it is at, the parts before it, when the current part is measured
	// from, its speed, and the playlist last joined (size, time, part).
	spec    Spec
	base    time.Duration
	part    int
	rung    int
	kept    []playlistPart
	settled time.Time
	meter   speedMeter
	plSize  int64
	plTime  time.Time
	plPart  int
	// resizeAt: a lower size was asked of the run itself (Resizer), from this
	// media time; 0: none waiting. Nothing is measured until it is reached.
	resizeAt time.Duration
	// resizedInRun: the run's own playlist has changed size at least once;
	// resizeStuck: a later change could not be asked, the size stays.
	resizedInRun, resizeStuck bool
	closed                    bool // stopped or replaced: no part may start
	// switching: between two parts; the session's output is not over.
	switching bool
	// noGain: behind, but no smaller size would keep up (said once).
	noGain bool
	failed bool // a part could not start: the session's output ends there
	// Stopped ahead (release.go): releasable, it may; parked, it has no
	// process and its playlist is the parts kept; released, it holds no place
	// on the card (false again while its next part starts); due, its player
	// is near and it waits for a place; lent, it gave its place to another
	// and takes one again nearer its player. cut: where it stopped; nextSeg:
	// the number of the next segment. runAt: when the current run started.
	releasable, parked, released, due, lent bool
	cut                                     time.Duration
	nextSeg                                 int
	runAt                                   time.Time
	// tries: parts in a row that could not start or died on their own;
	// retryAt: not before then for the next (release.go).
	tries   int
	retryAt time.Time
	// alts: with every chain, the plans of each card giving the same
	// picture, its own included, where it may go on (release_pool.go).
	alts []chainPlan
	// pace, slow: its speed while it works, and under slowBelow for long
	// (pace.go); follow: it reads a file still arriving.
	pace   speedMeter
	slow   bool
	follow bool
	// short: too little ahead of its player; held: its run held for one that
	// is (favour.go); waits: its run waits, far ahead of its player (watch).
	short bool
	held  Run
	waits bool
}

// Manager owns the runs and their directories, one per playback session.
type Manager struct {
	engine Engine
	o      Options
	ctx    context.Context
	cancel context.CancelFunc

	// ready closes when the self-test and the hardware detection are done:
	// canEncode and hardware are set before, and never change after.
	ready     chan struct{}
	canEncode atomic.Bool
	hybrid    atomic.Bool // Options.Hybrid, then SetHybrid
	// hybridBench: with one card, the hybrid ones the bench measured it
	// holding beside its own, the card full (ChainBench.Hybrid4K); -1 when
	// not measured. Set by SetBench.
	hybridBench atomic.Int32
	hardware    Hardware
	// costed: the card's encodes are counted by Hardware.EncodeCost (its own
	// MaxEncodes, not the administrator's).
	costed bool
	woken  atomic.Int64 // last Wake, in Unix nanoseconds
	ahead  atomic.Int64 // ReleaseAhead, in nanoseconds (release.go)
	// release: conversions far ahead may stop and give their place back
	// (Policy.Release, ADR 0062); off, each keeps it to the end.
	release atomic.Bool
	// budget: Policy.Budget in force, in percent (0: all).
	budget atomic.Int32
	// chains: every hardware chain found (ADR 0061), the first being
	// hardware's; set before ready, never changed after.
	chains []*chainRun
	// proc: the processor as timed for the several-chains mode, once asked.
	proc       atomic.Pointer[Hardware]
	procTiming atomic.Bool
	// place: the administrator's choices, under mu.
	place Placement
	// mode: the power mode in force (ADR 0062); bench: the quick bench kept
	// in the settings, nil before one. Under mu.
	mode     string
	bench    *Bench
	autoRuns bool
	// The quick bench (bench.go): benchPlan under mu; benching, one at a
	// time; benchCancel and benchDone, its step under way, under benchMu.
	benchPlan   BenchPlanner
	benching    atomic.Bool
	benchMu     sync.Mutex
	benchCancel context.CancelFunc
	benchDone   chan struct{}
	playAt      atomic.Int64 // the last playback's start, in Unix nanoseconds
	fpOnce      sync.Once
	fingerprint string

	mu       sync.Mutex
	sessions map[id.ID]*entry
	// favouring: the look at who waits is under way, under mu (favour.go).
	favouring bool
	// fullSpeed: by chain, the speed its conversions keep while it is
	// full, under mu (release_pool.go).
	fullSpeed map[string]float64
	wg        sync.WaitGroup
	// plMu: one joined playlist written at a time (keepup.go).
	plMu sync.Mutex
}

// NewManager prepares the working root and removes what a previous process
// left there. Runs live until Stop or Shutdown, not until a request ends.
// sessionFolder is the form of id.ID.String(), the name of a session's folder.
var sessionFolder = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func NewManager(engine Engine, o Options) (*Manager, error) {
	autoRuns := o.MaxRuns <= 0
	if autoRuns {
		o.MaxRuns = 4
	}
	autoEncodes := o.MaxEncodes <= 0
	if autoEncodes {
		o.MaxEncodes = max(runtime.NumCPU()/4, 1)
	}
	if o.MinFree <= 0 {
		o.MinFree = 2 << 30
	}
	if o.MaxRunBytes <= 0 {
		o.MaxRunBytes = 40 << 30
	}
	if o.FirstOutput <= 0 {
		o.FirstOutput = 30 * time.Second
	}
	if o.StallAfter <= 0 {
		o.StallAfter = 2 * time.Minute
	}
	if o.WatchEvery <= 0 {
		o.WatchEvery = 5 * time.Second
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Free == nil {
		o.Free = storage.FreeBytes
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("transcoding: %w", err)
	}
	olds, err := os.ReadDir(o.Dir)
	if err != nil {
		return nil, fmt.Errorf("transcoding: %w", err)
	}
	for _, d := range olds {
		// Only what the manager itself leaves behind: this folder is a setting,
		// and may have been pointed at something else.
		if !sessionFolder.MatchString(d.Name()) {
			o.Logger.Warn("transcoding: unknown entry left in the conversion folder", slog.String("name", d.Name()))
			continue
		}
		if err := os.RemoveAll(filepath.Join(o.Dir, d.Name())); err != nil {
			o.Logger.Warn("transcoding: leftover not removed", slog.String("name", d.Name()), slog.Any("error", err))
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{engine: engine, o: o, ctx: ctx, cancel: cancel, sessions: map[id.ID]*entry{}, ready: make(chan struct{}), place: DefaultPlacement(), autoRuns: autoRuns}
	m.hybrid.Store(o.Hybrid)
	m.hybridBench.Store(-1)
	m.ahead.Store(int64(releaseAhead))
	m.release.Store(!o.KeepPlaces)
	m.mode = ModeBalanced
	// In the background: timing the encoder takes up to 30 s, and the server
	// should answer meanwhile (a first install opens its page at once). What
	// needs the result waits for it (Hardware, CanEncodeVideo, Start).
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer close(m.ready)
		m.detect(autoEncodes, autoRuns)
	}()
	return m, nil
}

// detect runs the encoder's self-test and finds the hardware chain.
func (m *Manager) detect(autoEncodes, autoRuns bool) {
	engine, o := m.engine, m.o
	test, done := context.WithTimeout(m.ctx, 30*time.Second)
	defer done()
	if err := engine.SelfTest(test); err != nil {
		o.Logger.Warn("transcoding: video encoding unavailable: files needing it will be refused", slog.Any("error", err))
	} else {
		m.canEncode.Store(true)
	}
	if d, ok := engine.(ChainDetector); ok {
		// Every chain is tried, each on its own device: more than the one a
		// single chain needed, hence a budget of its own.
		all, cancel := context.WithTimeout(m.ctx, 45*time.Second)
		chains := d.Chains(all)
		cancel()
		m.mu.Lock()
		if len(chains) > 0 {
			m.hardware = chains[0].Hardware
		}
		for _, c := range chains {
			if c.Kind != ChainProcessor && c.Hardware.Name != "" {
				m.chains = append(m.chains, &chainRun{Chain: c})
			}
		}
		m.mu.Unlock()
		m.logChains()
	} else {
		hw := engine.Hardware(test)
		m.mu.Lock()
		m.hardware = hw
		if m.hardware.Name != "" {
			m.chains = []*chainRun{{Chain: Chain{Hardware: m.hardware, Kind: m.hardware.Name, Label: m.hardware.Name}}}
		}
		m.mu.Unlock()
	}
	if m.hardware.Name == "" && m.hardware.MaxHeight > 0 {
		o.Logger.Info("transcoding: software encoder timed", slog.Int("max_height", m.hardware.MaxHeight),
			slog.Float64("encode_mpx_s", math.Round(m.hardware.SoftwareEncode/1e5)/10),
			slog.Float64("encode_faster1_mpx_s", math.Round(m.hardware.SoftwareEncodeFaster[0]/1e5)/10),
			slog.Float64("encode_faster2_mpx_s", math.Round(m.hardware.SoftwareEncodeFaster[1]/1e5)/10),
			slog.Float64("decode_h264_mpx_s", math.Round(m.hardware.SoftwareDecode["h264"]/1e5)/10),
			slog.Float64("decode_hevc_mpx_s", math.Round(m.hardware.SoftwareDecode["hevc"]/1e5)/10),
			slog.Float64("decode_hevc8_mpx_s", math.Round(m.hardware.SoftwareDecode["hevc8"]/1e5)/10),
			slog.Float64("scale_mpx_s", math.Round(m.hardware.SoftwareScale/1e5)/10),
			slog.Float64("tone_mpx_s", math.Round(m.hardware.SoftwareTone/1e5)/10))
	}
	if m.hardware.Name != "" {
		o.Logger.Info("transcoding: hardware chain", slog.String("name", m.hardware.Name), slog.Bool("tone_map", m.hardware.ToneMap),
			slog.Bool("tone_filter", m.hardware.ToneFilter), slog.Bool("tone_filter_hlg", m.hardware.ToneFilterHLG), slog.Bool("tone_filter_dynamic", m.hardware.ToneFilterDynamic),
			slog.Bool("tone_filter_dovi", m.hardware.ToneFilterDoVi), slog.Bool("tone_filter_cuda", m.hardware.ToneFilterCUDA), slog.Bool("tone_filter_vulkan", m.hardware.ToneFilterVulkan), slog.Bool("tone_filter_vulkan_vaapi", m.hardware.ToneFilterVulkanVAAPI), slog.Bool("tone_filter_vulkan_vaapi_direct", m.hardware.ToneFilterVulkanVAAPIDirect), slog.String("va_drivers", m.hardware.VADrivers), slog.Bool("low_power", m.hardware.LowPower), slog.Bool("low_power_hevc", m.hardware.LowPowerHEVC), slog.Bool("deinterlace_card", m.hardware.DeinterlaceCard), slog.Bool("overlay_card", m.hardware.OverlayCard), slog.Bool("styled_subtitles", m.hardware.StyledSubtitles), slog.Bool("encoder_qsv", m.hardware.EncoderQSV), slog.Bool("card_tone_dovi", m.hardware.CardToneDoVi), slog.Bool("hevc_height16", m.hardware.HEVCHeight16), slog.Int64("hevc_max_bitrate", m.hardware.HEVCMaxBitrate), slog.Bool("encodes_hevc", m.hardware.EncodesHEVC), slog.Bool("keeps_hdr10", m.hardware.KeepsHDR10),
			slog.Bool("decodes", m.hardware.Decodes != nil))
		m.canEncode.Store(true)
		if autoEncodes && m.hardware.MaxEncodes > 0 {
			m.mu.Lock()
			m.o.MaxEncodes = m.hardware.MaxEncodes
			m.costed = m.hardware.EncodeCost != nil
			// Room for the copies (audio converted only) beside the encodes.
			// Hybrid's room is kept whether it is on now or not: it can be
			// turned on while the server runs.
			if autoRuns && m.o.MaxRuns < m.o.MaxEncodes+m.hybridCap()+2 {
				m.o.MaxRuns = m.o.MaxEncodes + m.hybridCap() + 2
			}
			m.mu.Unlock()
		}
	}
	// The bench kept in the settings may have come first (SetBench).
	m.mu.Lock()
	m.boundHybrid()
	m.mu.Unlock()
}

// Start begins (or, for a seek or a track change, replaces) the run of a
// session and waits for its first segment, so that the playlist is
// playable when the client receives its URL.
func (m *Manager) Start(ctx context.Context, sessionID id.ID, spec Spec) error {
	return m.start(ctx, sessionID, spec, startOpts{lend: true})
}

// startOpts: with every chain, whether a run far ahead on the chosen card may
// lend its place, and the other cards' plans for the same picture.
type startOpts struct {
	lend bool
	alts []chainPlan
}

func (m *Manager) start(ctx context.Context, sessionID id.ID, spec Spec, o startOpts) error {
	// A picture sent as it is needs no card: right after a start of the
	// server, it does not wait for the detection.
	if spec.Encode != nil || spec.Chain != "" {
		select {
		case <-m.ready:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	// A viewer first: the bench's step under way stops (bench.go).
	m.stopBench()
	if spec.Chain != "" {
		// A seek in a conversion that went on on another card stays there
		// (release_pool.go).
		m.mu.Lock()
		if prev := m.sessions[sessionID]; prev != nil {
			spec = m.onItsChain(prev, spec)
			if o.alts == nil {
				o.alts = prev.alts
			}
		}
		m.mu.Unlock()
	}
	m.mu.Lock()
	hw := m.hardware
	m.mu.Unlock()
	var placed *chainRun
	if spec.Chain != "" {
		// Placed (ADR 0061): this chain or nothing.
		c, chw, ok := m.chainNamed(spec.Chain)
		if !ok {
			return ErrChainFull
		}
		placed, hw = c, chw
	}
	if spec.Encode != nil {
		enc := *spec.Encode
		applyHardware(&enc, hw)
		spec.Encode = &enc
	}
	m.mu.Lock()
	prev := m.sessions[sessionID]
	if maxRuns := m.maxRuns(); prev == nil && m.liveRuns() >= maxRuns {
		m.mu.Unlock()
		if spec.Chain != "" {
			m.o.Logger.InfoContext(ctx, "transcoding: chain refused", slog.String("chain", spec.Chain), slog.String("why", "runs"), slog.Int("max_runs", maxRuns))
			return ErrChainFull
		}
		return m.refused(ctx, "runs", slog.Int("max_runs", maxRuns))
	}
	hybridStart, cpuStart := spec.Hybrid, false
	var lent *entry // a run far ahead that gives its place to this one (release.go)
	if spec.Chain != "" {
		pooled := m.releases(spec.Chain) && releasable(spec, false, false, false, false)
		ok, why := m.roomFor(spec, prev, prev)
		if ok && pooled && prev == nil && ((!spec.Hybrid && m.poolFull(spec, o.alts)) || (spec.Hybrid && m.hybridPoolFull())) {
			ok, why = false, "parked_share" // as many as the places can come back to, or one waiting
		}
		if !ok && o.lend && pooled && placeShort(why, spec.Hybrid) {
			if lent = m.lendFor(prev, prev, spec); lent != nil {
				ok = true
			}
		}
		if !ok {
			m.mu.Unlock()
			m.o.Logger.InfoContext(ctx, "transcoding: chain refused", slog.String("chain", spec.Chain), slog.String("why", why),
				slog.Bool("hybrid", spec.Hybrid), slog.Float64("load", spec.Load), slog.Int64("memory_mb", spec.Memory>>20))
			return ErrChainFull
		}
	} else if spec.Encode != nil && prev != nil && prev.hybrid && !(m.pooled() && prev.released) {
		// A seek in a hybrid run stays one: the card is still full. In a
		// pooled card, one stopped ahead takes a place as any (release.go).
		enc := *spec.Encode
		enc.HWDecode, enc.Hybrid = false, true
		spec.Encode = &enc
		hybridStart = true
	}
	if spec.Chain == "" && spec.Encode != nil && prev != nil && prev.cpu {
		// And one all on the processor stays there.
		if s, ok := m.cpuSpec(spec); ok {
			spec, cpuStart = s, true
		}
	}
	cost := 0.0
	if spec.Chain == "" {
		cost = m.encodeCost(spec)
	}
	if spec.Chain == "" && spec.Encode != nil && (prev == nil || !prev.encode || prev.released) {
		card, hybrid, proc, cpuRuns, load := 0, 0, 0, 0, 0.0
		for _, e := range m.sessions {
			if e.released || e.ended() {
				continue // a run over, or stopped ahead, holds no place (release.go)
			}
			switch {
			case e.hybrid && m.pooled():
				card++ // in one of the card's places (Hardware.DecodePlaces)
			case e.hybrid:
				hybrid++
				proc++
			case e.cpu:
				proc++
				cpuRuns++
			case e.encode:
				card++
			}
			load += e.cost
		}
		b := m.share()
		full := card >= scaled(m.o.MaxEncodes, b) || load+cost > b+costSlack
		if full && !m.pooled() && card < scaled(m.singleMost(), b) && m.measuredRoom(spec, nil, card, false) {
			// The bench measured room for it on this card (CostModel).
			full = false
		}
		if !full && card > 0 && m.cardSlow() {
			full = true // short of time now, whatever the bench said (pace.go)
		}
		if newRelease := m.releases("") && releasable(spec, hybridStart, false, spec.Encode.Hardware == "", m.pooled()); newRelease && prev == nil && m.tooManyParked() {
			full = true // as many as the card can come back to, or one waiting to
		} else if full && newRelease {
			if lent = m.lender(nil, ""); lent != nil {
				if full = m.cardFull(nil, cost); full {
					lent.unlend() // not enough: it goes on
					lent = nil
				}
			}
		}
		if full && m.pooled() {
			// Its hybrid ones are in its places: none beyond them.
			places := m.hardware.DecodePlaces
			m.mu.Unlock()
			return m.refused(ctx, "card_places", slog.Int("card", card), slog.Int("places", places))
		}
		if m.pooled() && !hybridStart {
			// A place, decoded on the card or, hybrid, on the processor.
			spec, hybridStart = m.placeDecode(nil, spec)
		}
		if full {
			// The card is full. With Options.Hybrid, this one is decoded on the
			// processor, a quarter of the processors at most (and no more than
			// the bench saw keep up, hybridCap); and where the card counts its
			// share (EncodeCost), only if that still fits. Otherwise, all on
			// the processor where the bench measured it keeps up beside the
			// card (Placement.Processor, processorKeepsUp), else refused.
			hybridOK := m.canHybrid(spec) && proc < m.hybridMax() && load+cost <= 1+costSlack
			memoryFull := false
			if limit := m.hardware.HybridMax; hybridOK && limit > 0 && hybrid >= limit {
				// Its memory has no room for another encoder either.
				hybridOK, memoryFull = false, true
			}
			if !hybridOK {
				if !(memoryFull || m.place.Processor) || !m.processorKeepsUp(spec, card, hybrid, cpuRuns) {
					m.mu.Unlock()
					return m.refused(ctx, "card_full", slog.Int("card", card), slog.Int("hybrid", hybrid), slog.Int("processor", cpuRuns), slog.Bool("hybrid_memory_full", memoryFull))
				}
				s, ok := m.cpuSpec(spec)
				if !ok {
					m.mu.Unlock()
					return m.refused(ctx, "card_full_no_processor_encoder", slog.Int("card", card))
				}
				spec, cpuStart, cost = s, true, 0
			} else {
				enc := *spec.Encode
				enc.HWDecode, enc.Hybrid = false, true
				spec.Encode = &enc
				hybridStart = true
			}
		}
	}
	// Several on the processor at once: x264's lighter setting for this one,
	// so that each keeps up. Alone, the usual one: 30 s of 4K came out at
	// 2.5 times real time on a Ryzen 5 5600H, and its picture is the best
	// measured (engine/ffmpeg/README.md, 2026-11-29;
	// lighter since 2026-12-12).
	soft := spec.Encode != nil && spec.Encode.Hardware == ""
	if soft && spec.Encode.Faster < 1 {
		for sid, o := range m.sessions {
			if sid != sessionID && o.soft {
				enc := *spec.Encode
				enc.Faster = 1
				spec.Encode = &enc
				break
			}
		}
	}
	gen := 1
	if prev != nil {
		gen = prev.gen + 1
	}
	// A seek after the size was lowered keeps it lower (keepup.go).
	rung := 0
	if prev != nil && spec.KeepUp != nil && prev.rung > 0 && prev.rung < len(spec.KeepUp.Rungs) {
		rung = prev.rung
		spec = withRung(spec, rung)
	}
	e := &entry{encode: spec.Encode != nil, follow: spec.Follow != nil, soft: soft, hybrid: hybridStart, cpu: cpuStart, cost: cost, mshare: m.entryShare(spec), softwareFallback: cpuStart,
		gen: gen, dir: filepath.Join(m.o.Dir, sessionID.String(), strconv.Itoa(gen)), rung: rung,
		chain: spec.Chain, load: spec.Load, mem: spec.Memory, started: time.Now(),
		releasable: m.releases(spec.Chain) && releasable(spec, hybridStart, cpuStart, soft, m.pooled())}
	if spec.Part != nil && spec.Part.N > 0 {
		// It continues a playlist begun elsewhere (a remote worker's, ADR
		// 0020 step 3d): its own playlist is that part's, joined as one.
		e.part = spec.Part.N
	}
	if spec.Chain != "" && e.releasable {
		e.alts = o.alts
	}
	if spec.Chain != "" {
		e.sys = m.systemCost(spec)
		e.ccost = m.chainCost(spec)
	}
	if placed != nil {
		placed.used()
	}
	m.sessions[sessionID] = e
	var lentRun Run
	if lent != nil {
		lentRun = lent.run
	}
	m.mu.Unlock()
	if lent != nil {
		// Its process ends before this one starts: their memory would not
		// both fit on the card.
		m.park(lent, lentRun, "lent")
	}

	if spec.Chain == "" && hybridStart && prev == nil && m.hardware.HybridRoom != nil {
		// Asked outside the lock (nvidia-smi takes tens of milliseconds); the
		// place is already held, as a hybrid or, without room, on the processor.
		room, cancel := context.WithTimeout(ctx, 2*time.Second)
		ok := m.hardware.HybridRoom(room)
		cancel()
		if !ok {
			s, soft := m.cpuSpec(spec)
			m.mu.Lock()
			if soft {
				spec = s
				e.hybrid, e.cpu, e.soft, e.cost, e.softwareFallback = false, true, true, 0, true
			}
			m.mu.Unlock()
			if !soft {
				m.mu.Lock()
				if m.sessions[sessionID] == e {
					delete(m.sessions, sessionID)
				}
				m.mu.Unlock()
				return m.refused(ctx, "hybrid_no_card_memory")
			}
			m.o.Logger.InfoContext(ctx, "transcoding: no room on the card for a hybrid conversion, all on the processor")
		}
	}

	if prev != nil {
		m.mu.Lock()
		old := prev.run
		m.mu.Unlock()
		if a, ok := old.(Abandoner); ok {
			a.Abandon()
		}
		// Behind: the new run writes in a folder of its own, and a killed
		// process takes 23 to 47 ms to end in 4K (its memory freed). A card's
		// run is waited for first: its encoding sessions are counted.
		m.finishThen(prev, true)
	}
	fail := func(err error) error {
		m.mu.Lock()
		current := m.sessions[sessionID] == e
		if current {
			delete(m.sessions, sessionID)
		}
		m.mu.Unlock()
		// A run replaced by a newer seek takes only its own folder: the session's whole folder would
		// take the newer run's playlist with it (audit V1, 11.3).
		if current {
			_ = os.RemoveAll(filepath.Join(m.o.Dir, sessionID.String()))
		} else {
			_ = os.RemoveAll(e.dir)
		}
		return err
	}
	if free, known := m.o.Free(m.o.Dir); known && free < m.o.MinFree {
		return fail(ErrDiskFull)
	}
	if err := os.MkdirAll(e.dir, 0o700); err != nil {
		return fail(fmt.Errorf("transcoding: %w", err))
	}
	err := m.launch(ctx, e, spec)
	defer func() {
		m.mu.Lock()
		e.shown = true
		m.mu.Unlock()
	}()
	if err != nil && m.replaced(sessionID, e) {
		// Stopped for a newer start, or its folder already gone: nothing is
		// wrong with the card, and nothing else is to be tried.
		err = ErrStopped
	}
	if err != nil && spec.Encode != nil && spec.Encode.QSV && ctx.Err() == nil && !errors.Is(err, ErrUnreadable) && !errors.Is(err, ErrStopped) {
		// QSV first gives way to VAAPI's encoder on the same card, the chain
		// otherwise unchanged: the processor is the last resort.
		m.o.Logger.WarnContext(ctx, "transcoding: QSV failed, encoding through VAAPI", slog.Any("error", err))
		enc := *spec.Encode
		enc.QSV = false
		spec.Encode = &enc
		err = m.relaunch(ctx, sessionID, e, spec)
	}
	if soft, ok := m.softwareSpec(spec); err != nil && ok && ctx.Err() == nil && !errors.Is(err, ErrUnreadable) && !errors.Is(err, ErrStopped) {
		// The film should still play: a driver, a busy block or an odd stream
		// can stop the hardware where the processor goes through.
		m.o.Logger.WarnContext(ctx, "transcoding: hardware chain failed, falling back to software", slog.Any("error", err))
		if err = m.relaunch(ctx, sessionID, e, soft); err == nil {
			m.mu.Lock()
			e.softwareFallback, e.releasable = true, false
			if e.chain != "" {
				// Off its card now: what it held there is free (ADR 0061).
				e.chain, e.mem = ChainProcessor, 0
			}
			m.mu.Unlock()
		}
	}
	if err != nil {
		return fail(err)
	}
	return nil
}

// relaunch tries a run again in e's folder, emptied and made anew, if the
// session still has e. Stopped or replaced meanwhile (Stop, a seek), its folder
// is being removed: a run started there failed on the folder gone ("chdir: no
// such file or directory", seen once on the laptop), or would be left running
// with nobody to stop it.
func (m *Manager) relaunch(ctx context.Context, sessionID id.ID, e *entry, spec Spec) error {
	if m.replaced(sessionID, e) {
		return ErrStopped
	}
	_ = os.RemoveAll(e.dir)
	if err := os.MkdirAll(e.dir, 0o700); err != nil {
		return fmt.Errorf("transcoding: %w", err)
	}
	return m.launch(ctx, e, spec)
}

// replaced: the session was stopped, or a newer start took e's place.
func (m *Manager) replaced(sessionID id.ID, e *entry) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[sessionID] != e || e.closed
}

// softwareSpec is the same conversion without the hardware chain, if the
// processor can do all of it.
func (m *Manager) softwareSpec(spec Spec) (Spec, bool) {
	if spec.Encode == nil || spec.Encode.Hardware == "" || ((spec.Encode.ToneMap || spec.Encode.KeepHDR) && !m.hardware.SoftToneMap) {
		return spec, false
	}
	enc := *spec.Encode
	enc.Hardware, enc.HWDecode, enc.Hybrid = "", false, false
	if enc.KeepHDR {
		// HDR is only kept on the card: the processor maps it to SDR, or the
		// H.264 it makes would show the HDR picture washed out.
		enc.KeepHDR, enc.ToneMap, enc.ToneFilter = false, true, m.hardware.ToneFilter
		enc.ToneDynamic = m.hardware.ToneFilterDynamic
	}
	enc.SoftToneMap = enc.ToneMap
	spec.Encode = &enc
	return spec, true
}

// launch starts a run and waits for its first segment.
func (m *Manager) launch(ctx context.Context, e *entry, spec Spec) error {
	spec = m.inRun(spec)
	m.favour()
	run, err := m.engine.Start(m.ctx, spec, e.dir)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if e.closed {
		// Stopped or replaced while it started: finishThen saw the run before
		// this one, and will not stop this one.
		m.mu.Unlock()
		run.Stop()
		<-run.Done()
		return ErrStopped
	}
	e.run, e.spec, e.base, e.runAt, e.waits = run, spec, run.Offset(), time.Now(), false
	playlist := PlaylistName
	if spec.Part != nil && spec.Part.N > 0 {
		// A part continuing a playlist begun elsewhere: its times follow
		// that playlist's, which starts TimeOffset before it.
		e.base -= spec.Part.TimeOffset
		playlist = PlaylistPart(spec.Part.N)
	}
	m.mu.Unlock()
	m.wg.Add(1)
	go m.watch(e, run)
	wait := m.o.FirstOutput
	if spec.Encode != nil {
		wait *= 3 // the first segment is encoded, not copied
	}
	if err := m.waitFirstOutput(ctx, e.dir, playlist, run, wait); err != nil {
		run.Stop()
		<-run.Done()
		return err
	}
	return nil
}

// waitFirstOutput returns once a segment and the playlist exist.
func (m *Manager) waitFirstOutput(ctx context.Context, dir, playlist string, run Run, wait time.Duration) error {
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	// Looked at every 5 ms: at 50, a start or a seek waited 25 ms on average
	// for nothing, a sixth of the 160 ms a sound-only conversion takes to
	// its first segment (engine/ffmpeg/README.md, 2026-11-29). A glob and a
	// stat, for a second at most.
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		if playable(dir, playlist) {
			return nil
		}
		select {
		case <-run.Done():
			if playable(dir, playlist) {
				return nil // a short file ended before the first look
			}
			if err := run.Err(); err != nil {
				return err
			}
			return ErrStart
		case <-deadline.C:
			return ErrStart
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

func playable(dir, playlist string) bool {
	matches, _ := filepath.Glob(filepath.Join(dir, "seg*.m4s"))
	if len(matches) == 0 {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, playlist))
	return err == nil
}

// watch stops a run that stops progressing or outgrows its budget.
func (m *Manager) watch(e *entry, run Run) {
	defer m.wg.Done()
	t := time.NewTicker(m.o.WatchEvery)
	defer t.Stop()
	last, since := time.Duration(-1), time.Now()
	stall := m.stallAfter(e)
	started := time.Now()
	paused := false
	// shown: its first segment and playlist are there (playable).
	shown := false
	for {
		select {
		case <-run.Done():
			// A run that ends by itself with an error left its viewer waiting
			// without a word in the log (a card out of memory, 2026-11-29): its
			// command and FFmpeg's last words, said once.
			if err := run.Err(); err != nil {
				m.o.Logger.Warn("transcoding: the run ended with an error", slog.Any("error", err))
				m.diedAhead(e, run, time.Since(started))
			}
			return
		case <-t.C:
		}
		m.mu.Lock()
		release, held := e.releasable, e.heldBack(run)
		if !held {
			m.noteSpeedLocked(e, run)
		}
		m.mu.Unlock()
		if release {
			// All on the card: it works on, and far enough ahead gives its
			// place back rather than holding it in pause (release.go).
			if ahead := run.Offset() + run.Position() - m.playerAt(e, run, started); ahead > m.ReleaseAhead() && m.claimPark(e) {
				m.park(e, run, "ahead")
				return
			}
		} else if p, ok := run.(Pauser); ok && !held {
			switch ahead := run.Offset() + run.Position() - m.playerAt(e, run, started); {
			case !paused && ahead > pauseAhead:
				p.Pause()
				paused = true
				m.setWaits(e, true)
			case paused && ahead < resumeAhead:
				p.Resume()
				paused = false
				m.setWaits(e, false)
				since = time.Now()
			}
		}
		// Held for another viewer, it makes nothing either: neither slow nor stuck.
		still := paused || held
		m.notePace(e, run, still)
		if m.keepUpCheck(e, run, time.Now(), still) {
			return // replaced by a part at a lower size, watched in turn
		}
		if p := run.Position(); still || p != last {
			last, since = p, time.Now()
		} else if time.Since(since) > stall {
			m.o.Logger.Warn("transcoding: no progress, stopping the run")
			m.mu.Lock()
			if e.run == run && e.shown {
				// Interrupted: a run told to stop ends without an error, and
				// would pass for a film made to its end. Before its first
				// output, the start itself fails or falls back (start).
				e.failed = true
			}
			m.mu.Unlock()
			run.Stop()
			return
		}
		// The disk may be far smaller than the budget, and shared: a small
		// server must not fill up during a film.
		if free, known := m.o.Free(m.o.Dir); known && free < m.o.MinFree {
			m.o.Logger.Warn("transcoding: disk nearly full, stopping the run")
			m.mu.Lock()
			e.capped = true
			m.mu.Unlock()
			run.Stop()
			return
		}
		if !shown {
			m.mu.Lock()
			pl := PlaylistName
			if e.spec.Part != nil {
				pl = PlaylistPart(e.spec.Part.N)
			}
			m.mu.Unlock()
			shown = playable(e.dir, pl)
		}
		// Only once it is playable: a run stopped between its first segment
		// and its playlist would never start (waitFirstOutput), and its
		// viewer would have nothing at all.
		if shown && dirSize(e.dir) > m.o.MaxRunBytes {
			// Segments so far stay playable; a seek starts a fresh run.
			m.o.Logger.Warn("transcoding: run reached its size budget")
			m.mu.Lock()
			e.capped = true
			m.mu.Unlock()
			run.Stop()
			return
		}
	}
}

// followStallAfter: how long a conversion of a file still downloading may wait
// for the rest of it. Its download may be paused, or slow: StallAfter would
// stop a film that only waits. But a download left in pause would keep the
// place for as long as a player stays open; past this, it gives it back, and
// the player opens another when it goes on. A variable, so that tests can
// shrink it.
var followStallAfter = 10 * time.Minute

// stallAfter is how long e's run may stand still. A linked server's file is
// followed too, but it is whole over there: nothing to wait for.
func (m *Manager) stallAfter(e *entry) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.spec.Follow != nil && e.spec.Remote == nil {
		return max(m.o.StallAfter, followStallAfter)
	}
	return m.o.StallAfter
}

func (m *Manager) setWaits(e *entry, waits bool) {
	m.mu.Lock()
	e.waits = waits
	m.mu.Unlock()
}

// playerAt estimates where the player is in the film.
func (m *Manager) playerAt(e *entry, run Run, started time.Time) time.Duration {
	offset := run.Offset()
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.playerAtLocked(e, offset, started)
}

// playerAtLocked is playerAt under mu, for a run that started at offset.
func (m *Manager) playerAtLocked(e *entry, offset time.Duration, started time.Time) time.Duration {
	if !e.clientKnown {
		return offset + time.Since(started)
	}
	if e.clientStill {
		return e.clientPos
	}
	return e.clientPos + time.Since(e.clientAt)
}

// Report tells where a session's player is, and whether it is moving (paused or
// buffering: it is not). The run works ahead of that position, no further.
func (m *Manager) Report(sessionID id.ID, position time.Duration, moving bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.sessions[sessionID]; e != nil {
		e.clientPos, e.clientAt, e.clientStill, e.clientKnown = position, time.Now(), !moving, true
	}
}

func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// finish stops a run and removes its directory.
func (m *Manager) finish(e *entry) { m.finishThen(e, false) }

// finishThen stops a run and removes its folder, now or behind. Behind (a
// seek): the folder always, and the end of the process too when no card is in
// it (copy, or all on the processor), which took 23 to 47 ms of each 4K seek
// (engine/ffmpeg/README.md, 2026-11-29). Shutdown waits for what is behind.
func (m *Manager) finishThen(e *entry, behind bool) {
	m.mu.Lock()
	run := e.run
	e.closed = true
	m.mu.Unlock()
	end := func() {
		if run != nil {
			<-run.Done()
		}
	}
	remove := func() {
		if err := os.RemoveAll(e.dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			m.o.Logger.Warn("transcoding: directory not removed", slog.Any("error", err))
		}
	}
	if run != nil {
		run.Stop()
	}
	if c := m.chainRunNamed(e.chain); c != nil {
		c.used() // a card stays awake a few seconds after its last use
	}
	if !behind {
		end()
		remove()
		return
	}
	if e.encode && !e.soft {
		end() // a card's session
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		end()
		remove()
	}()
}

// Stop ends a session's run and removes everything it produced.
func (m *Manager) Stop(sessionID id.ID) {
	m.mu.Lock()
	e := m.sessions[sessionID]
	delete(m.sessions, sessionID)
	m.mu.Unlock()
	if e != nil {
		m.finish(e)
	}
	_ = os.RemoveAll(filepath.Join(m.o.Dir, sessionID.String()))
}

// Info describes a session's current run.
type Info struct {
	Offset time.Duration // media time of the playlist's start
	Ended  bool          // the process has ended
	Capped bool          // stopped at its size budget: seek to continue
	Failed bool
	Speed  float64 // production speed, times real time; 0 when unknown
	// Produced is the media time made so far: a player past it waits for the server.
	Produced time.Duration
	// SoftwareFallback: the hardware chain failed, the processor took over.
	SoftwareFallback bool
	// Chain: the chain it was placed on (ADR 0061); "" with one chain.
	// Hybrid: decoded on the processor, encoded by the card.
	Chain  string
	Hybrid bool
	// LoweredWidth, LoweredHeight: the picture's size since "never pause"
	// lowered it (keepup.go); 0 while it is the planned one.
	LoweredWidth, LoweredHeight int
}

// Info returns the state of a session's run; ok is false without a run.
func (m *Manager) Info(sessionID id.ID) (Info, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.sessions[sessionID]
	if e == nil || e.run == nil {
		return Info{}, false
	}
	in := Info{Offset: e.base, Capped: e.capped, Speed: e.run.Speed(), Produced: e.run.Offset() + e.run.Position(), SoftwareFallback: e.softwareFallback,
		Chain: e.chain, Hybrid: e.hybrid}
	if e.parked {
		// Stopped ahead (release.go): made up to where it stopped, not over.
		in.Produced, in.Speed = e.cut, 0
		in.Ended, in.Failed = e.failed, e.failed // it could not start again
		return in, true
	}
	if e.rung > 0 && e.spec.Encode != nil {
		in.LoweredWidth, in.LoweredHeight = e.spec.Encode.Width, e.spec.Encode.Height
	}
	select {
	case <-e.run.Done():
		in.Ended, in.Failed = !e.switching, e.run.Err() != nil || e.failed
	default:
	}
	return in, true
}

var outputName = regexp.MustCompile(`^(index\.m3u8|init[0-9]{0,3}\.mp4|seg[0-9]{1,6}\.m4s)$`)

// File returns the path of an output of a session's current run. The name
// is checked against the fixed output names: nothing else can be reached.
func (m *Manager) File(sessionID id.ID, name string) (string, bool) {
	if !outputName.MatchString(name) {
		return "", false
	}
	m.mu.Lock()
	e := m.sessions[sessionID]
	parts := e != nil && (e.part > 0 || len(e.kept) > 0)
	m.mu.Unlock()
	if e == nil {
		return "", false
	}
	if parts && name == PlaylistName {
		m.joinedPlaylist(e)
	}
	p := filepath.Join(e.dir, name)
	if _, err := sharedfile.Stat(p); err != nil {
		return "", false
	}
	return p, true
}

// Detected says whether the detection is over: before, Hardware and
// CanEncodeVideo wait for it.
func (m *Manager) Detected() bool {
	select {
	case <-m.ready:
		return true
	default:
		return false
	}
}

// Hardware reports the hardware chain found at startup, once found: in the
// first seconds after a start, it waits for the detection.
func (m *Manager) Hardware() Hardware {
	<-m.ready
	return m.hardware
}

// Wake wakes the hardware ahead of a playback likely to come (a title's page
// opened): in the background, at most once per wakeEvery, nothing when the
// engine has no hardware that sleeps.
func (m *Manager) Wake() {
	w, ok := m.engine.(Waker)
	if !ok {
		return
	}
	select {
	case <-m.ready:
	default:
		return // still detecting: the card is awake
	}
	if m.hardware.Name == "" {
		return
	}
	now, last := time.Now().UnixNano(), m.woken.Load()
	if now-last < int64(wakeEvery) || !m.woken.CompareAndSwap(last, now) {
		return
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		defer cancel()
		w.Wake(ctx, m.hardware.Name)
	}()
}

// wakeEvery: a card woken stays awake 10 to 20 s on the hybrid laptop, so a
// second wake within this is not needed.
const wakeEvery = 5 * time.Second

// CanEncodeVideo reports whether the encoder passed its self-test, once run.
func (m *Manager) CanEncodeVideo() bool {
	<-m.ready
	return m.canEncode.Load()
}

// Active lists the sessions with a run.
func (m *Manager) Active() []id.ID {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]id.ID, 0, len(m.sessions))
	for s := range m.sessions {
		out = append(out, s)
	}
	return out
}

// Shutdown stops every run and removes the working directories.
func (m *Manager) Shutdown() {
	for _, s := range m.Active() {
		m.Stop(s)
	}
	m.cancel()
	m.wg.Wait()
}

// hybridMax: how many encodes may be decoded on the processor beyond the
// card's own (Options.Hybrid), 0 when off.
func (m *Manager) hybridMax() int {
	if !m.hybrid.Load() {
		return 0
	}
	return m.hybridCap()
}

// hybridCap: how many the card's chain could take decoded on the processor,
// on or off (Hardware.HybridDecode).
func (m *Manager) hybridCap() int {
	if !m.hardware.HybridDecode {
		return 0
	}
	n := max(runtime.NumCPU()/4, 1)
	if b := int(m.hybridBench.Load()); b >= 0 {
		// No more than the bench saw keep up, the card full beside them: on
		// the N100, a hybrid one slowed every other (2026-12-10).
		n = min(n, b)
	}
	return n
}

// SetHybrid turns the hybrid conversions on or off (Options.Hybrid). Those
// running go on; a seek in one keeps it decoded on the processor.
func (m *Manager) SetHybrid(on bool) {
	m.hybrid.Store(on)
	m.mu.Lock()
	all := m.place.AllCards
	m.mu.Unlock()
	if on && all {
		m.timeProcessor() // the hybrid ones ask it (ADR 0061)
	}
}

// HybridState: whether hybrid conversions are on, and whether this machine's
// card can take any (false until the hardware is known).
func (m *Manager) HybridState() (on, available bool) {
	on = m.hybrid.Load()
	select {
	case <-m.ready:
		// Not where the bench saw none keep up beside the card: the switch
		// would change nothing (hybridCap).
		return on, m.hybridCap() > 0
	default:
		return on, false
	}
}

// costSlack: a sum of shares (Hardware.EncodeCost) over the card by a
// rounding still fits: five of a fifth make one.
const costSlack = 1e-9

// encodeCost: this conversion's share of the card (Hardware.EncodeCost), 0
// when the card's encodes are only counted.
func (m *Manager) encodeCost(spec Spec) float64 {
	if !m.costed || spec.Encode == nil || spec.Encode.Hardware == "" {
		return 0
	}
	return m.hardware.EncodeCost(spec)
}

// cpuSpec: the conversion all on the processor, beside a full card, with
// x264's lighter setting: the processor already feeds the card's conversions.
func (m *Manager) cpuSpec(spec Spec) (Spec, bool) {
	s, ok := m.softwareSpec(spec)
	if !ok {
		return spec, false
	}
	if s.Encode.Faster < 1 {
		enc := *s.Encode
		enc.Faster = 1
		s.Encode = &enc
	}
	return s, true
}

// processorCardShare: what a conversion on the card asks of the processor
// (demuxing, sound, segments), against one all on it; as playback's
// cardShare. On the laptop beside eight on its cards, one on the processor
// forecast at 2.2 times ran at 0.7 to 0.8 (2026-11-29).
const processorCardShare = 0.25

// processorKeepsUp says, under mu, whether one more conversion all on the
// processor, the card full beside it, keeps the speed a run must keep: no
// more than the bench saw the processor hold for this size, at the speed it
// measured there, shared with what the card's runs (processorCardShare) and
// the hybrid ones (one each) ask of it. Without the bench's figure: no. On
// the laptop, two on the processor beside five on the RTX ran at 0.87 to
// 1.07 times (2026-12-01); on the N100, a seventh viewer would (2026-12-10).
func (m *Manager) processorKeepsUp(spec Spec, card, hybrid, cpuRuns int) bool {
	cb, ok := benchOf(m.bench, ChainProcessor)
	if !ok || spec.Encode == nil || m.processorSlow() {
		return false
	}
	n, speed := cb.Viewers1080, cb.Speed1080
	if spec.Encode.SourceHeight > 1080 {
		n, speed = cb.Viewers4K, cb.Speed4K
	}
	if cpuRuns >= n || speed <= 0 {
		return false
	}
	return speed/(1+processorCardShare*float64(card)+float64(hybrid)) >= keepNoRelease
}

// canHybrid: this encode may be decoded on the processor instead.
func (m *Manager) canHybrid(spec Spec) bool {
	return m.hybridMax() > 0 && spec.Encode != nil && spec.Encode.HWDecode && spec.Encode.BurnSubtitle == nil
}

// refused logs why a conversion found no room, then gives ErrBusy: before,
// a viewer turned away left nothing in the journal (N100, 2026-12-10).
// Called without mu.
func (m *Manager) refused(ctx context.Context, why string, attrs ...any) error {
	m.o.Logger.InfoContext(ctx, "transcoding: refused", append([]any{slog.String("why", why)}, attrs...)...)
	return ErrBusy
}
