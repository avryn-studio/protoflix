package playback

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/id"
)

// DoctorModuleID is the playback doctor (ADR 0040).
const DoctorModuleID = "playback.doctor"

// ErrDoctorOff: the playback doctor module is off.
var ErrDoctorOff = &Error{"module_disabled", 403, "the playback doctor module is off"}

// healthEvery bounds the writes of a session's measures.
const healthEvery = time.Minute

// Health sums up what a session's player and conversion measured.
type Health struct {
	Samples int64
	// Throughput the player measured: number of samples, minimum, sum, and
	// samples under what the session needs.
	TpN, TpMin, TpSum, TpLow int64
	NeededBps                int64
	BufferMin                int64 // -1: never told
	// Speed of the conversion, in times real time, as FFmpeg tells it: an
	// average since the start, pauses included, so only shown.
	SpeedN             int64
	SpeedMin, SpeedSum float64
	// Waits the player told while converting, and those during which the
	// conversion was behind the player: the server did not keep up.
	Waits, WaitsBehind int64
	UpdatedAt          time.Time
}

// HealthStore keeps the measures of the playback doctor.
type HealthStore interface {
	SaveHealth(ctx context.Context, sessionID id.ID, h Health) error
	Health(ctx context.Context, sessionID id.ID) (Health, bool, error)
	PurgeHealth(ctx context.Context) error
}

// Doctor gathers measures while its module is on. It is made with the module
// catalogue, before the playback service, which it is then given.
type Doctor struct {
	on    atomic.Bool
	store HealthStore
	mu    sync.Mutex
	live  map[id.ID]*liveHealth
}

// convState is what the conversion says at a heartbeat.
type convState struct {
	speed    float64
	produced time.Duration
}

// behind: the conversion has not made the picture at positionMs, or is less
// than a segment ahead of it. A player waiting there waits for the server.
func (c convState) behind(positionMs int64) bool {
	return c.produced < time.Duration(positionMs)*time.Millisecond+4*time.Second
}

type liveHealth struct {
	h       Health
	written time.Time
}

// NewDoctor returns a doctor, off until its module says otherwise.
func NewDoctor(store HealthStore) *Doctor {
	return &Doctor{store: store, live: map[id.ID]*liveHealth{}}
}

// Module is the doctor in the catalogue.
func (d *Doctor) Module() *DoctorModule { return &DoctorModule{d: d} }

// observe adds a heartbeat to the session's summary, and writes it now and then.
func (d *Doctor) observe(ctx context.Context, log *slog.Logger, r Record, ev ProgressEvent, conv *convState, now time.Time) {
	if !d.on.Load() || d.store == nil {
		return
	}
	d.mu.Lock()
	lh := d.live[r.ID]
	if lh == nil {
		h, ok, err := d.store.Health(ctx, r.ID)
		if err != nil || !ok {
			h = Health{BufferMin: -1}
		}
		lh = &liveHealth{h: h}
		if len(d.live) >= maxLiveSessions*4 { // sessions that never said goodbye
			for k, v := range d.live {
				if now.Sub(v.h.UpdatedAt) > ExpireAfter {
					delete(d.live, k)
				}
			}
		}
		d.live[r.ID] = lh
	}
	h := &lh.h
	h.Samples++
	need := currentRate(r.Plan)
	if need > 0 {
		h.NeededBps = need
	}
	if ev.ThroughputBps > 0 && ev.State != "paused" {
		if h.TpN == 0 || ev.ThroughputBps < h.TpMin {
			h.TpMin = ev.ThroughputBps
		}
		h.TpN++
		h.TpSum += ev.ThroughputBps
		if need > 0 && float64(ev.ThroughputBps) < 1.1*float64(need) {
			h.TpLow++
		}
	}
	if ev.BufferMs != nil && ev.State == "playing" && (h.BufferMin < 0 || *ev.BufferMs < h.BufferMin) {
		h.BufferMin = *ev.BufferMs
	}
	if conv != nil {
		if conv.speed > 0 && ev.State == "playing" {
			if h.SpeedN == 0 || conv.speed < h.SpeedMin {
				h.SpeedMin = conv.speed
			}
			h.SpeedN++
			h.SpeedSum += conv.speed
		}
		if ev.State == "buffering" {
			h.Waits++
			if conv.behind(ev.PositionMs) {
				h.WaitsBehind++
			}
		}
	}
	h.UpdatedAt = now
	write := now.Sub(lh.written) >= healthEvery || ev.State == "buffering"
	snap := *h
	if write {
		lh.written = now
	}
	d.mu.Unlock()
	if write {
		d.save(ctx, log, r.ID, snap)
	}
}

// flush writes what is pending for a session that ends, and forgets it.
func (d *Doctor) flush(ctx context.Context, log *slog.Logger, sessionID id.ID) {
	d.mu.Lock()
	lh := d.live[sessionID]
	delete(d.live, sessionID)
	d.mu.Unlock()
	if lh != nil && d.on.Load() && d.store != nil && lh.h.UpdatedAt.After(lh.written) {
		d.save(ctx, log, sessionID, lh.h)
	}
}

func (d *Doctor) save(ctx context.Context, log *slog.Logger, sessionID id.ID, h Health) {
	if err := d.store.SaveHealth(context.WithoutCancel(ctx), sessionID, h); err != nil {
		log.WarnContext(ctx, "playback measures not kept", slog.Any("error", err))
	}
}

// ---------- the module ----------

// DoctorModule is the playback doctor in the catalogue (ADR 0040).
type DoctorModule struct{ d *Doctor }

// Manifest declares the module.
func (m *DoctorModule) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   DoctorModuleID,
		Name: "Docteur de lecture",
		Description: "Répond à « pourquoi ça saccade ? » : il croise ce que mesurent l’appareil, le réseau et le serveur pendant chaque lecture, " +
			"puis dit d’où vient le problème et quoi faire. Les mesures sont gardées avec l’historique des lectures.",
		Category: "system",
		Support:  "experimental",
		Storage:  []string{"la base : un résumé des mesures de chaque lecture"},
	}
}

// Configure switches the measures.
func (m *DoctorModule) Configure(_ context.Context, enabled bool, _ map[string]any) {
	m.d.on.Store(enabled)
	if !enabled {
		m.d.mu.Lock()
		clear(m.d.live)
		m.d.mu.Unlock()
	}
}

// Check has nothing to verify.
func (m *DoctorModule) Check(context.Context) error { return nil }

// Unavailable has no prerequisite.
func (m *DoctorModule) Unavailable() string { return "" }

// Purge forgets every measure.
func (m *DoctorModule) Purge(ctx context.Context) error {
	if m.d.store == nil {
		return nil
	}
	return m.d.store.PurgeHealth(ctx)
}

// ---------- the diagnosis ----------

// Verdicts of a diagnosis.
const (
	VerdictSmooth  = "smooth"
	VerdictStalled = "stalled"
	VerdictUnknown = "unknown"
)

// Finding is one thing the doctor noticed.
type Finding struct {
	Code     string            `json:"code"`
	Cause    string            `json:"cause"`    // network, server, client, file, settings
	Severity string            `json:"severity"` // info, warning, problem
	Fix      string            `json:"fix,omitempty"`
	Params   map[string]string `json:"params,omitempty"`
}

// Measures is what the diagnosis read, for the curious.
type Measures struct {
	Samples          int64    `json:"samples"`
	ThroughputMinBps *int64   `json:"throughput_min_bps"`
	ThroughputAvgBps *int64   `json:"throughput_avg_bps"`
	NeededBps        *int64   `json:"needed_bps"`
	BufferMinMs      *int64   `json:"buffer_min_ms"`
	SpeedMin         *float64 `json:"speed_min"`
	SpeedAvg         *float64 `json:"speed_avg"`
}

// Diagnosis answers "why does it stutter?" for one session.
type Diagnosis struct {
	SessionID string    `json:"session_id"`
	Live      bool      `json:"live"`
	Mode      Mode      `json:"mode"`
	Network   string    `json:"network"`
	Verdict   string    `json:"verdict"`
	Stalls    int       `json:"stalls"`
	StallMs   int64     `json:"stall_ms"`
	Fallback  bool      `json:"software_fallback"`
	Findings  []Finding `json:"findings"`
	Measures  Measures  `json:"measures"`
}

// DiagInput is what Diagnose reads.
type DiagInput struct {
	Plan    Plan
	Network string
	Events  []SessionEvent
	Health  *Health
	Now     time.Time // for a stall still going on
	Live    bool
}

// stallCount reads the stalls from a timeline: a wait while playing, not the
// one after the start or a seek, and how long they lasted.
func stallCount(evs []SessionEvent, now time.Time, live bool) (int, int64) {
	n, total := 0, int64(0)
	prev := ""
	for i, e := range evs {
		if e.Kind == EventBuffer && prev != "" && prev != EventStarted && prev != EventSeek && prev != EventBuffer {
			n++
			end := now
			if i+1 < len(evs) {
				end = evs[i+1].At
			} else if !live {
				end = e.At
			}
			if d := end.Sub(e.At).Milliseconds(); d > 0 {
				total += d
			}
		}
		prev = e.Kind
	}
	return n, total
}

// Diagnose finds where a session's trouble comes from (ADR 0040).
func Diagnose(in DiagInput) Diagnosis {
	d := Diagnosis{Mode: in.Plan.Mode, Network: in.Network, Live: in.Live, Findings: []Finding{}}
	d.Stalls, d.StallMs = stallCount(in.Events, in.Now, in.Live)
	var clientErrors []string
	for _, e := range in.Events {
		switch e.Kind {
		case EventFallback:
			d.Fallback = true
		case EventClientError:
			clientErrors = append(clientErrors, e.Detail)
		}
	}
	h := in.Health
	if h != nil {
		d.Measures.Samples = h.Samples
		if h.TpN > 0 {
			mn, avg := h.TpMin, h.TpSum/h.TpN
			d.Measures.ThroughputMinBps, d.Measures.ThroughputAvgBps = &mn, &avg
		}
		if h.NeededBps > 0 {
			need := h.NeededBps
			d.Measures.NeededBps = &need
		}
		if h.BufferMin >= 0 {
			b := h.BufferMin
			d.Measures.BufferMinMs = &b
		}
		if h.SpeedN > 0 {
			mn, avg := round2(h.SpeedMin), round2(h.SpeedSum/float64(h.SpeedN))
			d.Measures.SpeedMin, d.Measures.SpeedAvg = &mn, &avg
		}
	}
	remote := in.Network == string(identity.NetworkRemote)
	slowNet := h != nil && h.TpN >= 3 && float64(h.TpLow) >= 0.3*float64(h.TpN)
	slowServer := h != nil && h.WaitsBehind > 0 && float64(h.WaitsBehind) >= 0.5*float64(h.Waits)
	add := func(f Finding) { d.Findings = append(d.Findings, f) }

	if d.Stalls > 0 {
		found := false
		if slowNet {
			p := map[string]string{"throughput_bps": strconv.FormatInt(h.TpMin, 10)}
			if h.NeededBps > 0 {
				p["needed_bps"] = strconv.FormatInt(h.NeededBps, 10)
			}
			fix := "lower_quality_or_move_closer"
			if remote {
				fix = "lower_quality_remote"
			}
			add(Finding{Code: "network_too_slow", Cause: "network", Severity: "problem", Fix: fix, Params: p})
			found = true
		}
		if slowServer {
			fix := "enable_hardware_or_direct_play"
			if in.Plan.Mode != Transcode {
				fix = "server_busy"
			}
			add(Finding{Code: "server_too_slow", Cause: "server", Severity: "problem", Fix: fix,
				Params: map[string]string{"waits_behind": strconv.FormatInt(h.WaitsBehind, 10)}})
			found = true
		}
		if !found && h != nil && (h.TpN > 0 || h.Waits > 0) {
			add(Finding{Code: "device_struggles", Cause: "client", Severity: "warning", Fix: "restart_or_other_device"})
		}
	}
	if d.Fallback {
		add(Finding{Code: "hardware_gave_way", Cause: "server", Severity: "warning", Fix: "check_hardware_acceleration"})
	}
	// Several chains (ADR 0061): its best chain was full, it went elsewhere.
	if pl := in.Plan.Placement; pl != nil && (pl.Reason == "best_chain_full" || pl.Reason == "cards_full_hybrid" || pl.Reason == "cards_full_processor") {
		add(Finding{Code: "chain_busy", Cause: "server", Severity: "info", Fix: "server_busy",
			Params: map[string]string{"chain": cmpOr(pl.Label, pl.Chain), "reason": pl.Reason}})
	}
	// What the player said failed, each once: its code, and its own words.
	seen := map[string]bool{}
	for _, e := range clientErrors {
		if seen[e] {
			continue
		}
		seen[e] = true
		code, detail, _ := strings.Cut(e, ": ")
		p := map[string]string{"error": code}
		if detail != "" {
			p["detail"] = detail
		}
		add(Finding{Code: "client_error", Cause: "client", Severity: "problem", Params: p})
	}
	for _, r := range in.Plan.Reasons {
		if f, ok := reasonFinding(r, slowServer); ok {
			add(f)
		}
	}
	switch {
	case d.Stalls > 0:
		d.Verdict = VerdictStalled
	case h == nil || h.Samples < 2:
		d.Verdict = VerdictUnknown
	default:
		d.Verdict = VerdictSmooth
	}
	return d
}

// reasonFinding tells why the plan converts, with what would avoid it.
func reasonFinding(r Reason, slowServer bool) (Finding, bool) {
	f := Finding{Code: "plan." + r.Code, Severity: "info"}
	if len(r.Params) > 0 {
		f.Params = make(map[string]string, len(r.Params))
		for k, v := range r.Params {
			f.Params[k] = fmt.Sprint(v)
		}
	}
	switch r.Code {
	case "video_codec_unsupported", "video_profile_unsupported", "video_resolution_exceeds_limit", "hdr_unsupported",
		"audio_codec_unsupported", "audio_channels_unsupported", "container_unsupported", "client_profile_fallback":
		f.Cause, f.Fix = "client", "device_cannot_read"
	case "video_interlaced":
		f.Cause = "file"
	case "video_refused_by_device":
		f.Cause = "client"
	case "hdr_tone_mapped", "hdr_tonemap_unavailable":
		f.Cause = "client"
	case "bitrate_exceeds_limit", "user_requested_quality":
		f.Cause, f.Fix = "settings", "quality_choice"
	case "user_policy_limit":
		f.Cause, f.Fix = "settings", "account_limit"
	case "output_limited_by_server":
		f.Cause = "server"
	case "server_too_slow":
		// Forecast before the start: the processor alone cannot keep up.
		f.Cause, f.Severity = "server", "warning"
	case "subtitle_burn_in_required":
		f.Cause, f.Fix = "file", "pick_text_subtitles"
		if slowServer {
			f.Severity = "warning"
		}
	case "audio_track_selection", "subtitle_converted":
		return Finding{}, false // nothing worth telling
	default:
		f.Cause = "file"
	}
	return f, true
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }

// Diagnose answers for one session: its owner, or an administrator.
func (s *Service) Diagnose(ctx context.Context, p identity.Principal, sessionID id.ID) (Diagnosis, error) {
	r, err := s.store.Get(ctx, sessionID)
	if err != nil {
		return Diagnosis{}, err
	}
	if r.AccountID != p.AccountID && !p.IsAdmin() {
		return Diagnosis{}, ErrNotFound
	}
	if !s.doc.on.Load() {
		return Diagnosis{}, ErrDoctorOff
	}
	evs, err := s.store.Events(ctx, sessionID)
	if err != nil {
		return Diagnosis{}, err
	}
	now := s.now().UTC()
	live := r.EndedAt == nil && now.Sub(r.LastActivity) <= ExpireAfter
	in := DiagInput{Plan: r.Plan, Network: r.Network, Events: evs, Now: now, Live: live}
	s.doc.mu.Lock()
	if lh := s.doc.live[sessionID]; lh != nil {
		h := lh.h
		in.Health = &h
	}
	s.doc.mu.Unlock()
	if in.Health == nil && s.doc.store != nil {
		h, ok, err := s.doc.store.Health(ctx, sessionID)
		if err != nil {
			return Diagnosis{}, err
		}
		if ok {
			in.Health = &h
		}
	}
	d := Diagnose(in)
	d.SessionID = id.Encode(id.Session, sessionID)
	return d, nil
}
