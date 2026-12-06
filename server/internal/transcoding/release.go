package transcoding

import (
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// A conversion entirely on a card (decoded and encoded there) holds a place
// on it only while it works. Far enough ahead of its player, it stops after
// its last whole segment and gives the place back; its segments stay, and its
// playlist keeps them. When the player comes within reclaimAt of where it
// stopped, a new part starts there, as "never pause" does (keepup.go), and the
// player goes on across a discontinuity without a word from the client.
//
// The card's memory is what limits it: a 4K conversion takes about 440 MB of
// an RTX 3050's 4 GB, the decoder's and encoder's own sessions most of that,
// which nothing on the card can move (engine/ffmpeg/README.md, 2026-12-05).
// Until now a conversion held still past 60 s of lead kept all of it. The
// card makes far more than one viewer watches: eight at once each made at
// least 1.9 times real time. So a place is needed a share of the time only,
// and more viewers than places can watch.
//
// releaseAhead: by default, a card's conversion this far ahead of its
// player gives its place back. Ten minutes: to take every place of the card,
// eight playbacks would have to start within those ten minutes. The
// administrator may choose another (SetReleaseAhead, TranscodeSettings). A
// variable, so that tests can shrink it.
var releaseAhead = 10 * time.Minute

// MinReleaseAhead and MaxReleaseAhead bound the administrator's choice.
const (
	MinReleaseAhead = 2 * time.Minute
	MaxReleaseAhead = 30 * time.Minute
)

// reclaimAt: the player this close to where its conversion stopped, it
// starts again, from a place free or lent: 40 % of the lead (4 of 10 min).
// The first segment of a restart came in 0.4 to 1.4 s with eight at once on
// the laptop.
func (m *Manager) reclaimAt() time.Duration { return m.ReleaseAhead() * 2 / 5 }

// preemptAt: 70 % of the lead (7 of 10 min), well above reclaimAt.
func (m *Manager) preemptAt() time.Duration { return m.ReleaseAhead() * 7 / 10 }

// lendLead and lentReclaim: a conversion this far ahead gives its place at
// once to one that needs it now (a new playback, a seek, a restart) rather
// than that one being refused, whatever the lead chosen; lent so, it takes
// a place again when its player comes within lentReclaim. The lead chosen
// says when a conversion gives its place back with nobody waiting; one
// asked for it lends as soon as it is safe. Measured so on the laptop's RTX
// 3050, 12 viewers on 8 places, a restart's first segment in 0.4 to 1.4 s:
// no viewer waited (engine/ffmpeg/README.md, 2026-12-06). With 10 minutes
// to lend, viewers 9 to 12, come 4 minutes after the first, were refused:
// eight sharing the card, each gains its lead slowly (0.56 min a minute).
const (
	lendLead    = 84 * time.Second
	lentReclaim = 48 * time.Second
)

// lendAt is how far ahead a conversion lends its place (lendLead, less
// with a shorter lead chosen, in tests).
func (m *Manager) lendAt() time.Duration { return min(m.preemptAt(), lendLead) }

// reclaimFor is how near its player a stopped conversion takes a place again.
func (m *Manager) reclaimFor(e *entry) time.Duration {
	if e.lent {
		return min(m.reclaimAt(), lentReclaim)
	}
	return m.reclaimAt()
}

// ReleaseAhead is the lead past which a card's conversion gives its place back.
func (m *Manager) ReleaseAhead() time.Duration { return time.Duration(m.ahead.Load()) }

// SetReleaseAhead changes it, bounded, for every conversion from now on.
func (m *Manager) SetReleaseAhead(d time.Duration) {
	m.ahead.Store(int64(min(max(d, MinReleaseAhead), MaxReleaseAhead)))
}

// parkedShare: playbacks on the card, working or stopped ahead, at most this
// many times its places. Beyond, a new one is refused as before: each still
// needs the card a share of the time, and those stopped must find a place
// again before their players catch up.
const parkedShare = 1.5

// releasable says whether a run may stop ahead and give its place back: on
// the one chain (ADR 0061 places conversions otherwise), all on the card,
// a film rather than live television (Follow).
func releasable(spec Spec, hybrid, cpu, soft bool) bool {
	enc := spec.Encode
	return spec.Chain == "" && spec.Follow == nil && enc != nil && enc.Hardware != "" && enc.HWDecode &&
		!enc.Hybrid && !hybrid && !cpu && !soft
}

// ended: its process is over and nothing follows it (a part being started
// does). Called under mu.
func (e *entry) ended() bool {
	if e.run == nil || e.switching || e.parked {
		return false
	}
	select {
	case <-e.run.Done():
		return true
	default:
		return false
	}
}

// holdsCard: it takes one of the card's places now. Called under mu.
func (e *entry) holdsCard() bool {
	return e.encode && !e.hybrid && !e.cpu && !e.released && !e.ended()
}

// liveRuns counts, under mu, the sessions with a process or about to have
// one: a conversion stopped ahead is not one of them.
func (m *Manager) liveRuns() int {
	n := 0
	for _, e := range m.sessions {
		if !e.released {
			n++
		}
	}
	return n
}

// leadLocked is how far the run is ahead of its player. Called under mu.
func (m *Manager) leadLocked(e *entry) time.Duration {
	if e.parked {
		return e.cut - m.playerAtLocked(e, e.base, e.started)
	}
	if e.run == nil {
		return 0
	}
	return e.run.Offset() + e.run.Position() - m.playerAtLocked(e, e.run.Offset(), e.runAt)
}

// cardFull says, under mu, whether a conversion taking one of the card's
// places at cost has none now; self is left out.
func (m *Manager) cardFull(self *entry, cost float64) bool {
	card, load := 0, 0.0
	for _, e := range m.sessions {
		if e == self || e.released || e.ended() {
			continue
		}
		if e.holdsCard() {
			card++
		}
		load += e.cost // a hybrid's encoder is on the card too
	}
	return card >= m.o.MaxEncodes || load+cost > 1+costSlack
}

// tooManyParked says, under mu, whether a new playback on the card would
// make more than parkedShare of its places, or come before a stopped one
// waiting for a place again.
func (m *Manager) tooManyParked() bool {
	n := 0
	for _, e := range m.sessions {
		if e.released && e.due {
			return true
		}
		if e.encode && !e.hybrid && !e.cpu && !e.ended() {
			n++
		}
	}
	return float64(n) >= parkedShare*float64(m.o.MaxEncodes)
}

// lender finds, under mu, among the runs at least lendAt ahead of their
// players, the lightest, and claims it: it is counted as stopped from now,
// and its caller stops it (park) before using the place.
//
// Lightest: the fastest of them on the card now, all sharing it alike. A
// light film (a 1080p H.264 beside 4K HEVC 10-bit) starts again soonest and
// makes back its lead quickest, so the card loses least lending its place.
// Speeds within a tenth of each other count as alike: the one furthest
// ahead lends then. A run whose speed is not known yet comes after the
// others.
func (m *Manager) lender(self *entry) *entry {
	var best *entry
	var bestLead time.Duration
	bestSpeed := -1.0
	for _, e := range m.sessions {
		if e == self || !e.releasable || e.parked || e.closed || !e.shown || !e.holdsCard() {
			continue
		}
		l := m.leadLocked(e)
		if l < m.lendAt() {
			continue
		}
		speed := e.run.Speed()
		switch {
		case best == nil, speed > bestSpeed*1.1:
		case speed >= bestSpeed/1.1 && l > bestLead:
		default:
			continue
		}
		best, bestLead, bestSpeed = e, l, speed
	}
	if best != nil {
		best.parked, best.released, best.lent = true, true, true
	}
	return best
}

// claimPark marks e stopping ahead, under mu; false: it already is, or is
// over.
func (m *Manager) claimPark(e *entry) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.parked || e.closed {
		return false
	}
	e.parked, e.released = true, true
	return true
}

// park stops a run claimed to stop ahead (claimPark, lender) after its last
// whole segment, keeps its segments, and waits in the background for its
// player to come near. It returns once the process has ended: its place on
// the card is free.
func (m *Manager) park(e *entry, run Run, why string) {
	m.mu.Lock()
	part := e.part
	m.mu.Unlock()
	name := filepath.Join(e.dir, PlaylistPart(part))
	if a, ok := run.(Abandoner); ok {
		a.Abandon()
	} else {
		run.Stop()
	}
	<-run.Done()
	b, err := os.ReadFile(name)
	cur := parsePlaylist(b)
	last := cur.lastNumber()
	if err != nil || len(cur.segs) == 0 || last < 0 || cur.ended {
		// Nothing whole to go on from, or the film ended meanwhile: as any run that ends.
		if !cur.ended {
			m.o.Logger.Warn("transcoding: stopped ahead, but its playlist could not be read: not continued", slog.Any("error", err))
		}
		m.mu.Lock()
		e.parked, e.released, e.lent, e.failed = false, false, false, !cur.ended
		m.mu.Unlock()
		return
	}
	cut := run.Offset() + cur.duration()
	m.mu.Lock()
	if e.closed {
		m.mu.Unlock()
		return
	}
	e.kept = append(append([]playlistPart(nil), e.kept...), cur)
	e.cut, e.nextSeg, e.plSize = cut, last+1, -1
	kept := e.kept
	lead := e.cut - m.playerAtLocked(e, e.base, e.started)
	m.mu.Unlock()
	m.plMu.Lock()
	_ = writeFileAtomic(filepath.Join(e.dir, PlaylistName), joinPlaylist(kept))
	m.plMu.Unlock()
	m.o.Logger.Info("transcoding: far ahead of its player, the card's place is given back",
		slog.String("why", why), slog.Duration("at", cut), slog.Duration("lead", lead.Round(time.Second)))
	m.wg.Add(1)
	go m.reclaim(e)
}

// reclaim waits for a stopped conversion's player to come within
// reclaimAt, then starts its next part, from a place free or lent.
func (m *Manager) reclaim(e *entry) {
	defer m.wg.Done()
	t := time.NewTicker(m.o.WatchEvery)
	defer t.Stop()
	said := false
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-t.C:
		}
		m.mu.Lock()
		if e.closed {
			m.mu.Unlock()
			return
		}
		lead := m.leadLocked(e)
		near := m.reclaimFor(e)
		if lead >= near {
			e.due = false
			m.mu.Unlock()
			continue
		}
		e.due = true
		var lent *entry
		if m.cardFull(e, e.cost) {
			if lent = m.lender(e); lent == nil {
				m.mu.Unlock()
				if !said && lead < near/2 {
					said = true
					m.o.Logger.Warn("transcoding: a conversion stopped ahead finds no place on the card again, its player may wait",
						slog.Duration("lead", lead.Round(time.Second)))
				}
				continue
			}
		}
		e.released, e.due = false, false
		spec, part, base, cut, next := e.spec, e.part, e.base, e.cut, e.nextSeg
		lentRun := Run(nil)
		if lent != nil {
			lentRun = lent.run
		}
		m.mu.Unlock()
		if lent != nil {
			m.park(lent, lentRun, "lent")
		}
		spec.Seek = cut
		spec.Part = &Part{N: part + 1, FirstSegment: next, TimeOffset: cut - base}
		nr, err := m.launchPart(e, spec)
		if err != nil {
			m.o.Logger.Warn("transcoding: a conversion stopped ahead could not start again", slog.Any("error", err))
			m.mu.Lock()
			// Its playlist stays the parts kept, and ends there (Info).
			e.released, e.failed = true, true
			m.mu.Unlock()
			return
		}
		m.mu.Lock()
		if e.closed {
			m.mu.Unlock()
			nr.Stop()
			<-nr.Done()
			return
		}
		e.run, e.runAt, e.spec, e.part, e.parked, e.lent = nr, time.Now(), spec, part+1, false, false
		e.settled = time.Now().Add(keepUpSettle)
		e.meter.reset()
		m.mu.Unlock()
		m.o.Logger.Info("transcoding: its player came near, the conversion goes on", slog.Duration("at", cut),
			slog.Duration("lead", lead.Round(time.Second)), slog.Bool("lent", lent != nil))
		m.wg.Add(1)
		go m.watch(e, nr)
		return
	}
}
