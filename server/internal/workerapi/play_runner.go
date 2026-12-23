package workerapi

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/sharedfile"
	"protoflix/server/internal/transcoding"
)

// LocalRunner is this server's own conversions (transcoding.Manager), as
// playback drives them (playback.Runner).
type LocalRunner interface {
	Start(ctx context.Context, sessionID id.ID, spec transcoding.Spec) error
	Stop(sessionID id.ID)
	Info(sessionID id.ID) (transcoding.Info, bool)
	File(sessionID id.ID, name string) (string, bool)
	Active() []id.ID
	CanEncodeVideo() bool
	Hardware() transcoding.Hardware
}

// localPlacer: this server's several chains (playback.Placer, ADR 0061).
type localPlacer interface {
	Placement() transcoding.Placement
	Chains() []transcoding.ChainState
	StartFirst(ctx context.Context, sessionID id.ID, specs []transcoding.Spec) (int, error)
	WakeChain(name string)
}

// playSession is a conversion on a worker, and what followed it.
type playSession struct {
	sid  id.ID
	root string // the session's folder
	// dir: the folder of its current playlist, one per start or seek
	// (epoch): what a worker still sends for an older one cannot land in it.
	dir   string
	epoch int
	legs  []*playLeg // of the current playlist, in order
	// cands: the plans of each chain, best first (StartFirst), where it may
	// go on when its worker is gone.
	cands  []transcoding.Spec
	base   time.Duration // media time of the playlist's start
	files  map[string]bool
	bytes  int64
	inits  int
	joined []byte
	// recovering: going on elsewhere; failed: nowhere could.
	recovering, failed bool
}

// playLeg is one run in a session's playlist: on a worker, or on this
// server when it took over (worker "").
type playLeg struct {
	id       int64
	worker   string
	instance string
	spec     transcoding.Spec
	first    int // its first segment's number
	inits    map[string]string
	playlist []byte
	list     legList
	info     transcoding.Info
	known    bool
	dead     bool
	done     chan PlayStarted
	ready    chan struct{} // closed at its first segment here
	readyOne sync.Once
	stop     context.CancelFunc // a local leg's copying
}

func (l *playLeg) result(st PlayStarted) {
	select {
	case l.done <- st:
	default:
	}
}

func (s *playSession) current() *playLeg {
	if len(s.legs) == 0 {
		return nil
	}
	return s.legs[len(s.legs)-1]
}

// initName: the coordinator's name of a leg's init segment, given at its
// first sight. "" past the 1000 a playlist can name.
func (s *playSession) initName(l *playLeg, name string) string {
	if n, ok := l.inits[name]; ok {
		return n
	}
	if s.inits > 999 {
		return ""
	}
	n := transcoding.InitPart(s.inits)
	s.inits++
	l.inits[name] = n
	return n
}

// cut: the media time the playlist holds, from its start, and the number
// the next segment takes.
func (s *playSession) cut() (time.Duration, int) {
	var d time.Duration
	next := 0
	for _, l := range s.legs {
		d += l.list.duration()
		if n := len(l.list.segs); n > 0 {
			next = l.list.segs[n-1].n + 1
		}
	}
	return d, next
}

// rebuild reads the current leg's playlist again, and writes the player's.
// Under mu.
func (h *PlayHub) rebuild(s *playSession) {
	lg := s.current()
	if lg == nil || lg.playlist == nil {
		return
	}
	lg.list = parseLeg(lg.playlist, func(u string) string { return lg.inits[u] }, func(n string) bool { return s.files[n] })
	if len(lg.list.segs) > 0 {
		lg.readyOne.Do(func() { close(lg.ready) })
	}
	lists := make([]legList, len(s.legs))
	for i, l := range s.legs {
		lists[i] = l.list
	}
	b := joinLegs(lists)
	if string(b) == string(s.joined) {
		return
	}
	if err := writeAtomic(filepath.Join(s.dir, transcoding.PlaylistName), b); err != nil {
		h.o.Logger.Warn("remote conversion: playlist not written", slog.Any("error", err))
		return
	}
	s.joined = b
}

func writeAtomic(path string, b []byte) error {
	tmp := path + ".part"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return sharedfile.Rename(tmp, path)
}

// Run watches the workers' conversions and moves those of a worker gone,
// until ctx ends.
func (h *PlayHub) Run(ctx context.Context) {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := h.o.Now()
		h.mu.Lock()
		for _, s := range h.sessions {
			lg := s.current()
			if lg == nil || lg.worker == "" || s.recovering || s.failed {
				continue
			}
			select {
			case <-lg.ready:
			default:
				continue // still starting: its start says how it went
			}
			w := h.workers[lg.worker]
			why := ""
			switch {
			case w == nil || w.instance != lg.instance:
				why = "worker_restarted"
			case now.Sub(w.seen) >= playLost:
				why = "worker_lost"
			case lg.known && lg.info.Ended && lg.info.Failed:
				why = "run_failed"
			}
			if why == "" {
				continue
			}
			s.recovering = true
			go h.failover(ctx, s, s.epoch, why)
		}
		h.mu.Unlock()
	}
}

// failover goes on with a session's playlist on another chain, from the
// last segment held here: the player meets a discontinuity, not an end.
func (h *PlayHub) failover(ctx context.Context, s *playSession, epoch int, why string) {
	h.mu.Lock()
	if s.epoch != epoch || h.sessions[s.sid] != s {
		h.mu.Unlock()
		return
	}
	cur := s.current()
	cur.dead = true
	cut, next := s.cut()
	joined, dir, base, n := s.joined, s.dir, s.base, len(s.legs)
	gone := cur.worker
	if w := h.workers[gone]; w != nil && w.instance == cur.instance {
		w.send(PlayCommand{Op: "stop", Session: id.Encode(id.Session, s.sid), Leg: cur.id})
	}
	cands := slices.Clone(s.cands)
	h.mu.Unlock()
	// Last resort, this server with the same plan: the Manager fits it to
	// its own hardware, and falls back to the processor.
	cands = append(cands, cur.spec)
	soundEnd, _ := transcoding.PlaylistSoundEnd(dir, joined)
	part := &transcoding.Part{N: n, FirstSegment: next, TimeOffset: cut, SoundEnd: soundEnd}
	h.o.Logger.WarnContext(ctx, "remote conversion: going on elsewhere", slog.String("session", s.sid.String()), slog.String("why", why),
		slog.String("from", gone), slog.Duration("at", base+cut), slog.Int("next_segment", next))
	tried := map[string]bool{gone: true}
	for _, c := range cands {
		key := c.Chain
		if !isWorker(key) {
			key = "local:" + key
		}
		if tried[key] {
			continue
		}
		tried[key] = true
		c.Seek, c.Part, c.KeepUp = base+cut, part, nil
		var err error
		if isWorker(c.Chain) {
			err = h.addLeg(ctx, s, epoch, c)
		} else {
			err = h.addLocalLeg(ctx, s, epoch, c)
		}
		if err == nil {
			h.mu.Lock()
			s.recovering = false
			h.mu.Unlock()
			h.o.Logger.Info("remote conversion: went on", slog.String("session", s.sid.String()), slog.String("chain", cmp.Or(c.Chain, "local")))
			return
		}
		h.o.Logger.Info("remote conversion: chain did not take over", slog.String("session", s.sid.String()), slog.String("chain", c.Chain), slog.Any("error", err))
		if ctx.Err() != nil {
			return
		}
	}
	h.mu.Lock()
	if s.epoch == epoch {
		s.failed, s.recovering = true, false
	}
	h.mu.Unlock()
	h.o.Logger.WarnContext(ctx, "remote conversion: nowhere to go on; the player stops at what it has", slog.String("session", s.sid.String()))
}

func isWorker(chain string) bool { return strings.HasPrefix(chain, PlayChainPrefix) }

// sees: the worker reads this source folder.
func (w *playWorker) sees(root string) bool { return slices.Contains(w.roots, root) }

// workerSpec: the plan as the worker runs it, on its one chain, as one part.
func workerSpec(spec transcoding.Spec) transcoding.Spec {
	spec.Chain, spec.Hybrid, spec.Load, spec.Memory, spec.KeepUp = "", false, 0, 0, nil
	if spec.Encode != nil {
		e := *spec.Encode
		e.Hybrid = false
		spec.Encode = &e
	}
	return spec
}

// fits: what a worker cannot run: a file still arriving (its reading is this
// server's), a linked server's file (read by this server, ADR 0050), a styled
// subtitle (its script and fonts are in this server's cache).
func fits(spec transcoding.Spec) bool {
	return spec.Follow == nil && spec.Remote == nil && (spec.Encode == nil || spec.Encode.BurnStyled == nil)
}

// begin starts a session's playlist anew on a worker: a start, or a seek.
func (h *PlayHub) begin(ctx context.Context, sid id.ID, spec transcoding.Spec, cands []transcoding.Spec) error {
	h.mu.Lock()
	w := h.workers[spec.Chain]
	if !h.online(w) || !w.sees(spec.Root) || !fits(spec) {
		h.mu.Unlock()
		return transcoding.ErrChainFull
	}
	s := h.sessions[sid]
	holds := s != nil && s.current() != nil && s.current().worker == spec.Chain
	if o := w.offer; !holds && o.MaxRuns > 0 && o.Runs+w.starting >= o.MaxRuns {
		h.mu.Unlock()
		return transcoding.ErrChainFull
	}
	var old []*playLeg
	oldDir := ""
	if s == nil {
		s = &playSession{sid: sid, root: filepath.Join(h.o.Dir, sid.String())}
		h.sessions[sid] = s
	} else {
		old, oldDir = s.legs, s.dir
	}
	if cands != nil {
		s.cands = cands
	}
	s.epoch++
	s.dir = filepath.Join(s.root, strconv.Itoa(s.epoch))
	s.legs, s.files, s.bytes, s.inits, s.joined, s.base, s.failed, s.recovering = nil, map[string]bool{}, 0, 0, nil, spec.Seek, false, false
	localOld := false
	for _, l := range old {
		l.dead = true
		switch {
		case l.worker == "":
			localOld = true
			if l.stop != nil {
				l.stop()
			}
		case l.worker != spec.Chain:
			// On the same worker, the new start replaces the run itself.
			if ow := h.workers[l.worker]; ow != nil && ow.instance == l.instance {
				ow.send(PlayCommand{Op: "stop", Session: id.Encode(id.Session, sid), Leg: l.id})
			}
		}
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		delete(h.sessions, sid)
		h.mu.Unlock()
		return err
	}
	lg := h.newLeg(s, w, spec)
	epoch := s.epoch
	h.mu.Unlock()
	if localOld {
		h.local.Stop(sid)
	}
	if oldDir != "" {
		go os.RemoveAll(oldDir)
	}
	err := h.waitLeg(ctx, s, lg)
	if err != nil {
		h.mu.Lock()
		if s.epoch == epoch && h.sessions[sid] == s {
			delete(h.sessions, sid)
		}
		lg.dead = true
		h.mu.Unlock()
		h.stopLeg(sid, lg)
		go os.RemoveAll(s.root)
		return err
	}
	h.mu.Lock()
	if lg.known {
		s.base = lg.info.Offset
	}
	h.mu.Unlock()
	return nil
}

// newLeg adds a leg on a worker and asks it to start. Under mu.
func (h *PlayHub) newLeg(s *playSession, w *playWorker, spec transcoding.Spec) *playLeg {
	h.nextLeg++
	lg := &playLeg{id: h.nextLeg, worker: w.chain, instance: w.instance, spec: spec, inits: map[string]string{},
		done: make(chan PlayStarted, 1), ready: make(chan struct{})}
	if spec.Part != nil {
		lg.first = spec.Part.FirstSegment
	}
	s.legs = append(s.legs, lg)
	ws := workerSpec(spec)
	w.starting++
	w.send(PlayCommand{Op: "start", Session: id.Encode(id.Session, s.sid), Leg: lg.id, Spec: &ws})
	return lg
}

// stopLeg tells a leg's worker to stop it, if it is still there.
func (h *PlayHub) stopLeg(sid id.ID, lg *playLeg) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if w := h.workers[lg.worker]; w != nil && w.instance == lg.instance {
		w.send(PlayCommand{Op: "stop", Session: id.Encode(id.Session, sid), Leg: lg.id})
	}
}

// waitLeg waits for a leg's start, then for its first segment here.
func (h *PlayHub) waitLeg(ctx context.Context, s *playSession, lg *playLeg) error {
	deadline := time.NewTimer(playFirstOutput)
	defer deadline.Stop()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	started := false
	for {
		select {
		case st := <-lg.done:
			if st.Code == transcoding.ErrBusy.Code {
				return transcoding.ErrChainFull
			}
			if st.Code != "" {
				return &transcoding.Error{Code: st.Code, Status: 502, Msg: st.Message}
			}
			started = true
		case <-lg.ready:
			if started {
				return nil
			}
			// The first segment came before the word that it started.
			select {
			case st := <-lg.done:
				lg.done <- st
			case <-time.After(5 * time.Second):
				return nil
			}
		case <-tick.C:
			h.mu.Lock()
			w := h.workers[lg.worker]
			lost := w == nil || w.instance != lg.instance || h.o.Now().Sub(w.seen) >= playLost
			h.mu.Unlock()
			if lost {
				return transcoding.ErrChainFull
			}
		case <-deadline.C:
			return transcoding.ErrStart
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// addLeg goes on with a session's playlist on a worker.
func (h *PlayHub) addLeg(ctx context.Context, s *playSession, epoch int, spec transcoding.Spec) error {
	h.mu.Lock()
	w := h.workers[spec.Chain]
	if s.epoch != epoch || h.sessions[s.sid] != s {
		h.mu.Unlock()
		return context.Canceled
	}
	if !h.online(w) || !w.sees(spec.Root) || !fits(spec) || (w.offer.MaxRuns > 0 && w.offer.Runs+w.starting >= w.offer.MaxRuns) {
		h.mu.Unlock()
		return transcoding.ErrChainFull
	}
	lg := h.newLeg(s, w, spec)
	h.mu.Unlock()
	if err := h.waitLeg(ctx, s, lg); err != nil {
		h.mu.Lock()
		lg.dead = true
		s.legs = slices.DeleteFunc(s.legs, func(l *playLeg) bool { return l == lg })
		h.mu.Unlock()
		h.stopLeg(s.sid, lg)
		return err
	}
	return nil
}

// addLocalLeg goes on with a session's playlist on this server: its run is
// the Manager's, copied here as its segments come.
func (h *PlayHub) addLocalLeg(ctx context.Context, s *playSession, epoch int, spec transcoding.Spec) error {
	if h.local == nil {
		return transcoding.ErrChainFull
	}
	h.mu.Lock()
	if s.epoch != epoch || h.sessions[s.sid] != s {
		h.mu.Unlock()
		return context.Canceled
	}
	h.nextLeg++
	lg := &playLeg{id: h.nextLeg, spec: spec, inits: map[string]string{}, done: make(chan PlayStarted, 1), ready: make(chan struct{})}
	lg.first = spec.Part.FirstSegment
	s.legs = append(s.legs, lg)
	h.mu.Unlock()
	drop := func() {
		h.mu.Lock()
		lg.dead = true
		s.legs = slices.DeleteFunc(s.legs, func(l *playLeg) bool { return l == lg })
		h.mu.Unlock()
	}
	if err := h.local.Start(ctx, s.sid, h.plainLocal(spec)); err != nil {
		drop()
		return err
	}
	cctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	h.mu.Lock()
	lg.stop = cancel
	h.mu.Unlock()
	go h.copyLocal(cctx, s, lg)
	select {
	case <-lg.ready:
		return nil
	case <-time.After(playFirstOutput):
	case <-ctx.Done():
	}
	cancel()
	drop()
	h.local.Stop(s.sid)
	return transcoding.ErrStart
}

// copyLocal brings a local leg's files into the session's folder, as its
// playlist lists them, until it is stopped.
func (h *PlayHub) copyLocal(ctx context.Context, s *playSession, lg *playLeg) {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	copied := map[string]bool{}
	var last []byte
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		p, ok := h.local.File(s.sid, transcoding.PlaylistName)
		if !ok {
			continue
		}
		b, err := sharedfile.ReadFile(p)
		if err != nil || string(b) == string(last) {
			continue
		}
		h.mu.Lock()
		dir, alive := s.dir, !lg.dead && s.current() == lg
		h.mu.Unlock()
		if !alive {
			return
		}
		complete := true
		for _, name := range listed(b) {
			if copied[name] {
				continue
			}
			src, ok := h.local.File(s.sid, name)
			if !ok {
				complete = false
				break
			}
			target := name
			if segNumber(name) < 0 {
				h.mu.Lock()
				target = s.initName(lg, name)
				h.mu.Unlock()
			}
			if target == "" || copyFile(src, filepath.Join(dir, target)) != nil {
				complete = false
				break
			}
			copied[name] = true
			h.mu.Lock()
			s.files[target] = true
			h.mu.Unlock()
		}
		h.mu.Lock()
		if !lg.dead && s.current() == lg {
			lg.playlist = b
			h.rebuild(s)
		}
		h.mu.Unlock()
		if complete {
			last = b
		}
	}
}

// listed: the init segments and segments a playlist names, in order.
func listed(b []byte) []string {
	var out []string
	for line := range strings.SplitSeq(string(b), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "#EXT-X-MAP:"):
			if u := mapURI(line); u != "" {
				out = append(out, u)
			}
		case line != "" && !strings.HasPrefix(line, "#"):
			out = append(out, line)
		}
	}
	return out
}

// plainLocal: a plan for this server. With its chains used one at a time,
// the one chain it shows playback stands for them all: the Manager places
// it itself, as without workers.
func (h *PlayHub) plainLocal(spec transcoding.Spec) transcoding.Spec {
	if h.localAll() {
		return spec
	}
	spec.Chain, spec.Hybrid, spec.Load, spec.Memory = "", false, 0, 0
	return spec
}

func (h *PlayHub) localAll() bool {
	pl, ok := h.local.(localPlacer)
	return ok && pl.Placement().AllCards
}

// PlayRunner runs playback's conversions on this server and on its workers
// (playback.Runner, playback.Placer, playback.PositionReporter).
type PlayRunner struct {
	h     *PlayHub
	local LocalRunner
}

// Runner wraps this server's conversions: those planned for a worker's chain
// go there.
func (h *PlayHub) Runner(local LocalRunner) *PlayRunner {
	h.local = local
	return &PlayRunner{h: h, local: local}
}

// remote: the session is the hub's.
func (r *PlayRunner) remote(sid id.ID) (*playSession, bool) {
	r.h.mu.Lock()
	defer r.h.mu.Unlock()
	s, ok := r.h.sessions[sid]
	return s, ok
}

// drop forgets a hub session, its legs stopped.
func (r *PlayRunner) drop(sid id.ID) {
	h := r.h
	h.mu.Lock()
	s := h.sessions[sid]
	if s == nil {
		h.mu.Unlock()
		return
	}
	delete(h.sessions, sid)
	enc := id.Encode(id.Session, sid)
	for _, l := range s.legs {
		l.dead = true
		if l.stop != nil {
			l.stop()
		}
		if w := h.workers[l.worker]; l.worker != "" && w != nil && w.instance == l.instance {
			w.send(PlayCommand{Op: "stop", Session: enc, Leg: l.id})
		}
	}
	h.mu.Unlock()
	r.local.Stop(sid)
	go os.RemoveAll(s.root)
}

// Start starts a conversion, or a seek in one. On a worker's chain, a seek
// whose worker is gone goes to the session's other chains.
func (r *PlayRunner) Start(ctx context.Context, sid id.ID, spec transcoding.Spec) error {
	if !isWorker(spec.Chain) {
		r.drop(sid)
		return r.local.Start(ctx, sid, r.h.plainLocal(spec))
	}
	// The session's plans, kept from its start: a failed start drops the
	// session, they would go with it.
	var cands []transcoding.Spec
	if s, ok := r.remote(sid); ok {
		r.h.mu.Lock()
		cands = slices.Clone(s.cands)
		r.h.mu.Unlock()
	}
	err := r.h.begin(ctx, sid, spec, cands)
	if err == nil || ctx.Err() != nil {
		return err
	}
	for _, c := range cands {
		if c.Chain == spec.Chain {
			continue
		}
		c.Seek = spec.Seek
		if isWorker(c.Chain) {
			if err = r.h.begin(ctx, sid, c, cands); err == nil || ctx.Err() != nil {
				return err
			}
			continue
		}
		r.drop(sid)
		return r.local.Start(ctx, sid, r.h.plainLocal(c))
	}
	return transcoding.ErrBusy
}

// StartFirst starts on the first chain with room, workers' included.
func (r *PlayRunner) StartFirst(ctx context.Context, sid id.ID, specs []transcoding.Spec) (int, error) {
	var last error = transcoding.ErrBusy
	pl, all := r.local.(localPlacer)
	all = all && pl.Placement().AllCards
	for i := 0; i < len(specs); {
		if isWorker(specs[i].Chain) {
			err := r.h.begin(ctx, sid, specs[i], specs)
			if err == nil {
				return i, nil
			}
			if ctx.Err() != nil {
				return i, err
			}
			if !full(err) {
				// A worker that could not start it (its FFmpeg, its card):
				// the next chain may, this server's included.
				r.h.o.Logger.WarnContext(ctx, "remote conversion: the worker could not start it", slog.String("chain", specs[i].Chain), slog.Any("error", err))
			}
			last = err
			i++
			continue
		}
		j := i
		for j < len(specs) && !isWorker(specs[j].Chain) {
			j++
		}
		if all {
			k, err := pl.StartFirst(ctx, sid, specs[i:j])
			if err == nil {
				return i + k, nil
			}
			if !full(err) {
				return max(i+k, i), err
			}
			last = err
		} else {
			for k := i; k < j; k++ {
				err := r.local.Start(ctx, sid, r.h.plainLocal(specs[k]))
				if err == nil {
					return k, nil
				}
				if !full(err) {
					return k, err
				}
				last = err
			}
		}
		i = j
	}
	return -1, last
}

// full: a refusal for room; the next chain may have some.
func full(err error) bool {
	var te *transcoding.Error
	return errors.As(err, &te) && te.Code == transcoding.ErrBusy.Code
}

func (r *PlayRunner) Stop(sid id.ID) {
	if _, ok := r.remote(sid); ok {
		r.drop(sid)
		return
	}
	r.local.Stop(sid)
}

func (r *PlayRunner) Info(sid id.ID) (transcoding.Info, bool) {
	h := r.h
	h.mu.Lock()
	s := h.sessions[sid]
	if s == nil {
		h.mu.Unlock()
		return r.local.Info(sid)
	}
	cut, _ := s.cut()
	in := transcoding.Info{Offset: s.base, Produced: s.base + cut}
	lg := s.current()
	failed, recovering := s.failed, s.recovering
	var li transcoding.Info
	var lknown, local, ended bool
	if lg != nil {
		li, lknown, local, ended = lg.info, lg.known, lg.worker == "", lg.list.ended
		in.Chain = lg.worker
	}
	h.mu.Unlock()
	switch {
	case failed:
		in.Ended, in.Failed = true, true
	case recovering:
	case local:
		if i, ok := r.local.Info(sid); ok {
			in.Speed, in.Produced = i.Speed, max(in.Produced, i.Produced)
			in.Ended, in.Failed = i.Ended && (ended || i.Failed), i.Failed
			in.SoftwareFallback, in.Capped, in.Chain = i.SoftwareFallback, i.Capped, i.Chain
		}
	case lknown:
		in.Speed, in.Produced = li.Speed, max(in.Produced, li.Produced)
		in.Ended = li.Ended && !li.Failed && ended
		in.Capped, in.SoftwareFallback, in.Hybrid = li.Capped, li.SoftwareFallback, li.Hybrid
		in.LoweredWidth, in.LoweredHeight = li.LoweredWidth, li.LoweredHeight
	}
	return in, true
}

func (r *PlayRunner) File(sid id.ID, name string) (string, bool) {
	h := r.h
	h.mu.Lock()
	s := h.sessions[sid]
	if s == nil {
		h.mu.Unlock()
		return r.local.File(sid, name)
	}
	defer h.mu.Unlock()
	if !served.MatchString(name) {
		return "", false
	}
	if name == transcoding.PlaylistName {
		if s.joined == nil {
			return "", false
		}
	} else if !s.files[name] {
		return "", false
	}
	return filepath.Join(s.dir, name), true
}

func (r *PlayRunner) Active() []id.ID {
	out := r.local.Active()
	r.h.mu.Lock()
	for sid := range r.h.sessions {
		if !slices.Contains(out, sid) {
			out = append(out, sid)
		}
	}
	r.h.mu.Unlock()
	return out
}

func (r *PlayRunner) CanEncodeVideo() bool { return r.local.CanEncodeVideo() || r.h.anyOnline() }

func (r *PlayRunner) Hardware() transcoding.Hardware { return r.local.Hardware() }

// Detected: this server's hardware is known (transcoding.Manager.Detected).
func (r *PlayRunner) Detected() bool {
	d, ok := r.local.(interface{ Detected() bool })
	return !ok || d.Detected()
}

// Report passes where the player is to the chain converting.
func (r *PlayRunner) Report(sid id.ID, position time.Duration, moving bool) {
	h := r.h
	h.mu.Lock()
	s := h.sessions[sid]
	var lg *playLeg
	if s != nil {
		lg = s.current()
	}
	if s != nil && lg != nil && lg.worker != "" {
		if w := h.workers[lg.worker]; w != nil && w.instance == lg.instance {
			w.send(PlayCommand{Op: "report", Session: id.Encode(id.Session, sid), Leg: lg.id, PositionMs: position.Milliseconds(), Moving: moving})
		}
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()
	if rep, ok := r.local.(interface {
		Report(id.ID, time.Duration, bool)
	}); ok {
		rep.Report(sid, position, moving)
	}
}

// Wake wakes this server's card.
func (r *PlayRunner) Wake() {
	if w, ok := r.local.(interface{ Wake() }); ok {
		w.Wake()
	}
}

// HasLocal: this server converts too.
func (r *PlayRunner) HasLocal() bool { return true }

// PlacesAll: playback plans every chain, the workers' with this server's,
// while a worker offers one.
func (r *PlayRunner) PlacesAll() bool { return r.h.anyOnline() }

// Placement is this server's choices, as the administrator set them.
func (r *PlayRunner) Placement() transcoding.Placement {
	if pl, ok := r.local.(localPlacer); ok {
		return pl.Placement()
	}
	return transcoding.DefaultPlacement()
}

// SetPlacement gives this server's conversions the administrator's choices.
func (r *PlayRunner) SetPlacement(p transcoding.Placement) {
	if ps, ok := r.local.(interface{ SetPlacement(transcoding.Placement) }); ok {
		ps.SetPlacement(p)
	}
}

// Chains: this server's (its several, or the one it shows when it uses one at
// a time), then each worker's.
func (r *PlayRunner) Chains() []transcoding.ChainState {
	var out []transcoding.ChainState
	if pl, ok := r.local.(localPlacer); ok && pl.Placement().AllCards {
		out = pl.Chains()
	} else {
		hw := r.local.Hardware()
		hw.Name = cmp.Or(hw.Name, transcoding.ChainProcessor)
		hw.HybridDecode = false // the Manager decides it, as with one chain
		runs := 0
		for _, sid := range r.local.Active() {
			if _, ok := r.remote(sid); !ok {
				runs++
			}
		}
		out = append(out, transcoding.ChainState{Chain: transcoding.Chain{Hardware: hw, Label: hw.Name}, Enabled: true, MaxRuns: max(hw.MaxEncodes, 1), Runs: runs, Awake: true})
	}
	h := r.h
	h.mu.Lock()
	defer h.mu.Unlock()
	names := make([]string, 0, len(h.workers))
	for n := range h.workers {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		w := h.workers[n]
		if !h.online(w) {
			continue
		}
		o := w.offer
		hw := o.Hardware
		chain := w.chain
		hw.Name, hw.HybridDecode = chain, false
		hw.Decodes = func(s transcoding.Source) bool { return h.decodes(chain, s) }
		kind := o.Kind
		if kind == transcoding.ChainProcessor {
			kind = "worker" // its processor is the worker's: placed as a chain of its own
		}
		label := w.name
		if o.Label != "" {
			label += " · " + o.Label
		}
		out = append(out, transcoding.ChainState{Chain: transcoding.Chain{Hardware: hw, Kind: kind, Label: label, Integrated: o.Integrated},
			Enabled: true, Room: o.Room, MaxRuns: o.MaxRuns, Load: o.Load, Runs: o.Runs + w.starting, Awake: true})
	}
	return out
}

// StartFirst's sibling for one chain: wakes this server's card.
func (r *PlayRunner) WakeChain(name string) {
	if isWorker(name) {
		return
	}
	if pl, ok := r.local.(localPlacer); ok && pl.Placement().AllCards {
		pl.WakeChain(name)
		return
	}
	r.Wake()
}
