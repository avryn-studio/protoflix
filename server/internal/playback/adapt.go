package playback

import (
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
)

// Automatic quality during playback (ADR 0026). One rendition at a time: the
// server advises, from what the client measures, and the client starts a new
// session under the advised limit. Quick to go down, slow to come back up, and
// slower each time coming back up failed, so that it does not oscillate. Only
// for sessions asked in "auto": a quality chosen by hand is left alone.

// bitrateLadder holds the limits advised, highest first.
var bitrateLadder = []int64{20e6, 12e6, 8e6, 4e6, 2e6, 12e5}

const (
	adaptGrace      = 20 * time.Second // after a start or a change: nothing is known yet
	stallWindow     = 45 * time.Second
	stallsToDown    = 2
	lowBufferMs     = 10_000
	highBufferMs    = 20_000
	downMargin      = 1.1         // measured below 110 % of the rate, with little buffer: too slow
	downTarget      = 0.7         // the new rate leaves 30 % of the link free
	upMargin        = 1.8         // the next step must fit nearly twice
	upStraight      = 4.0         // a step this far under the link is passed over: one change instead of several
	adviceFollowed  = time.Minute // a session asked this soon after an advice answers it
	upStable        = 30 * time.Second
	upHoldBase      = 60 * time.Second
	upHoldMax       = 16 * time.Minute
	upFailedWithin  = 2 * time.Minute // going down this soon after going up: it failed
	adaptStateTTL   = 30 * time.Minute
	adaptMaxTracked = 4096
)

// Observation is what a heartbeat says of the link.
type Observation struct {
	Moving        bool  // playing or buffering, not paused
	Buffering     bool  // the player is waiting for data
	ThroughputBps int64 // 0: not measured
	BufferMs      int64 // -1: not measured
}

// Advice asks the client to start again under a new limit.
type Advice struct {
	// MaxBitrateBps is the new limit; 0: none, the file may play as it is.
	MaxBitrateBps int64  `json:"max_bitrate_bps"`
	Direction     string `json:"direction"` // down, up
	Reason        string `json:"reason"`    // throughput_low, stalls, throughput_high
	ThroughputBps int64  `json:"throughput_bps,omitempty"`
}

// AdaptNote says in a plan why it has this limit, for whoever asks.
type AdaptNote struct {
	Direction string `json:"direction"`
	Reason    string `json:"reason"`
	FromBps   int64  `json:"from_bps"`
	ToBps     int64  `json:"to_bps"`
}

type adaptKey struct{ account, device, item id.ID }

type adaptState struct {
	lastChange time.Time
	lastUp     time.Time
	upFails    int
	stalls     []time.Time
	goodSince  time.Time
	seen       time.Time
	pending    *AdaptNote
}

type adaptor struct {
	mu    sync.Mutex
	state map[adaptKey]*adaptState
}

func newAdaptor() *adaptor { return &adaptor{state: map[adaptKey]*adaptState{}} }

func (a *adaptor) get(k adaptKey, now time.Time) *adaptState {
	if len(a.state) >= adaptMaxTracked {
		for key, st := range a.state {
			if now.Sub(st.seen) > adaptStateTTL {
				delete(a.state, key)
			}
		}
		if len(a.state) >= adaptMaxTracked {
			a.state = map[adaptKey]*adaptState{} // only forgets some patience
		}
	}
	st := a.state[k]
	if st == nil || now.Sub(st.seen) > adaptStateTTL {
		st = &adaptState{}
		a.state[k] = st
	}
	st.seen = now
	return st
}

// started records a new session and returns why it has its limit, if it follows
// an advice. The history of ups and downs survives the change of session.
func (a *adaptor) started(k adaptKey, now time.Time) *AdaptNote {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.get(k, now)
	st.lastChange = now
	st.stalls, st.goodSince = nil, time.Time{}
	note := st.pending
	st.pending = nil
	return note
}

// lifted: this device was just told to play without any limit. Whatever limit
// its next session declares is an older measure of the link, which the rate it
// had while playing contradicts: apps up to 1.4.2 sent it again, and climbed
// the same steps for ten minutes (a TV, 2026-12-21).
func (a *adaptor) lifted(k adaptKey, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.state[k]
	return st != nil && st.pending != nil && st.pending.Direction == "up" && st.pending.ToBps == 0 && now.Sub(st.lastChange) < adviceFollowed
}

// observe decides on a heartbeat. current is the rate now being sent;
// ceiling the file's own (0 when unknown); limit: the session's, 0 when none
// or when it holds nothing (limitHolds): then no higher one is advised.
func (a *adaptor) observe(k adaptKey, now time.Time, current, ceiling, limit int64, o Observation) *Advice {
	if current <= 0 || !o.Moving {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.get(k, now)
	if st.pending != nil || now.Sub(st.lastChange) < adaptGrace {
		return nil // already advised, or too soon to tell
	}
	if o.Buffering {
		st.stalls = append(st.stalls, now)
		st.goodSince = time.Time{}
	}
	kept := st.stalls[:0]
	for _, t := range st.stalls {
		if now.Sub(t) <= stallWindow {
			kept = append(kept, t)
		}
	}
	st.stalls = kept

	slow := o.ThroughputBps > 0 && float64(o.ThroughputBps) < float64(current)*downMargin && o.BufferMs >= 0 && o.BufferMs < lowBufferMs
	if slow || len(st.stalls) >= stallsToDown {
		reason := "throughput_low"
		if !slow {
			reason = "stalls"
		}
		to := rungBelow(current, o.ThroughputBps)
		if to == 0 {
			return nil // nothing lower to offer
		}
		if !st.lastUp.IsZero() && now.Sub(st.lastUp) < upFailedWithin {
			st.upFails++
		}
		st.lastChange, st.stalls, st.goodSince = now, nil, time.Time{}
		st.pending = &AdaptNote{Direction: "down", Reason: reason, FromBps: current, ToBps: to}
		return &Advice{MaxBitrateBps: to, Direction: "down", Reason: reason, ThroughputBps: o.ThroughputBps}
	}

	// Already sending the file's own rate: a higher limit would change nothing.
	full := ceiling > 0 && current >= ceiling*9/10
	if limit <= 0 || full || o.ThroughputBps <= 0 || o.BufferMs < highBufferMs || len(st.stalls) > 0 {
		st.goodSince = time.Time{}
		return nil
	}
	// From the limit: the rate sent is a little under it, and the next step
	// up must not be the same limit again.
	to, unlimited := rungAbove(max(current, limit), ceiling)
	need := to
	if unlimited {
		need = ceiling
	}
	// A link far above: straight to the highest step it carries that easily.
	for !unlimited && to > 0 && float64(o.ThroughputBps) >= float64(to)*upStraight {
		next, free := rungAbove(to, ceiling)
		rate := next
		if free {
			rate = ceiling
		}
		if rate == 0 || float64(o.ThroughputBps) < float64(rate)*upStraight {
			break
		}
		to, unlimited, need = next, free, rate
	}
	if need == 0 || float64(o.ThroughputBps) < float64(need)*upMargin {
		st.goodSince = time.Time{}
		return nil
	}
	if st.goodSince.IsZero() {
		st.goodSince = now
	}
	hold := upHoldBase << min(st.upFails, 8)
	if hold > upHoldMax {
		hold = upHoldMax
	}
	if now.Sub(st.goodSince) < upStable || now.Sub(st.lastChange) < hold {
		return nil
	}
	if unlimited {
		to = 0
	}
	st.lastChange, st.lastUp, st.goodSince = now, now, time.Time{}
	st.pending = &AdaptNote{Direction: "up", Reason: "throughput_high", FromBps: current, ToBps: to}
	return &Advice{MaxBitrateBps: to, Direction: "up", Reason: "throughput_high", ThroughputBps: o.ThroughputBps}
}

// rungBelow is the highest limit under the current rate that the link carries
// with room to spare; measured 0: simply the next one down. 0: none.
func rungBelow(current, measured int64) int64 {
	for _, r := range bitrateLadder {
		if r >= current {
			continue
		}
		if measured > 0 && float64(r) > float64(measured)*downTarget {
			continue
		}
		return r
	}
	if measured > 0 && current > bitrateLadder[len(bitrateLadder)-1] {
		return bitrateLadder[len(bitrateLadder)-1] // the link is below every step
	}
	return 0
}

// rungAbove is the next limit above the current rate. Past the file's own rate
// there is nothing to limit: unlimited.
func rungAbove(current, ceiling int64) (to int64, unlimited bool) {
	for i := len(bitrateLadder) - 1; i >= 0; i-- {
		r := bitrateLadder[i]
		if r <= current*11/10 {
			continue
		}
		if ceiling > 0 && r >= ceiling {
			return 0, true
		}
		return r, false
	}
	return 0, ceiling > 0
}

// heightForBudget is the output height that looks best at a rate, seen on a
// 1080p screen. Used when the client sets a limit. Measured with x264 under
// the server's capped CRF, 7 scenes, each size scaled back to 1080p and scored
// with VMAF (engine/ffmpeg/bench/distance.sh, 2026-11-11): 1080p wins down to
// 2.7 Mb/s, by 2 to 6 points on most scenes, where the former rule fell to
// 480p; 720p wins below, on the worst frames of hard scenes; at 1.35 Mb/s
// still 720p, 7 points above the 360p chosen before. Under that, not
// measured: smaller in proportion. 1440p and 2160p: the former rule.
func heightForBudget(budget int64) int {
	switch {
	case budget >= 16e6:
		return 2160
	case budget >= 96e5:
		return 1440
	case budget >= 27e5:
		return 1080
	case budget >= 13e5:
		return 720
	case budget >= 7e5:
		return 480
	}
	return 360
}

// limitHolds says whether a higher client limit could change the plan. A
// conversion that the limit did not lower (LimitHeld) would come back the
// same, and the player would only reload: an XviD of 1.08 Mb/s converted for
// its codec, under a limit of 2 Mb/s, was advised up every 70 s because the
// file's rate counts the sound (the Pixel, 2026-12-08). Nothing converted:
// the file goes as it is, which the ceiling already says.
func limitHolds(p Plan) bool {
	for _, t := range p.Tracks {
		if t.Kind == "video" && t.Action == "transcode" {
			return t.LimitHeld
		}
	}
	return true
}

// currentRate is what a plan now sends, for the video.
func currentRate(p Plan) int64 {
	for _, t := range p.Tracks {
		if t.Kind == "video" && t.Action == "transcode" {
			return t.OutBitrate
		}
	}
	return p.MediaBitrate
}
