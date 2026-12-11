package workerapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/sharedfile"
	"protoflix/server/internal/transcoding"
)

// PlayEngine is a worker's own conversions (transcoding.Manager).
type PlayEngine interface {
	Start(ctx context.Context, sessionID id.ID, spec transcoding.Spec) error
	Stop(sessionID id.ID)
	Info(sessionID id.ID) (transcoding.Info, bool)
	File(sessionID id.ID, name string) (string, bool)
	Report(sessionID id.ID, position time.Duration, moving bool)
	Hardware() transcoding.Hardware
	Chains() []transcoding.ChainState
}

// PlayWorker is a worker's side of the conversions during playback: it asks
// the coordinator what to do, runs it, and sends each segment as it comes.
type PlayWorker struct {
	c       *Client
	eng     PlayEngine
	mapRoot func(string) (string, bool)
	roots   []string
	version string
	log     *slog.Logger

	ready chan struct{} // the engine's hardware is known

	mu      sync.Mutex
	legs    map[id.ID]*workerLeg
	locks   map[id.ID]*sync.Mutex
	answers []PlayDecode
}

type workerLeg struct {
	leg    int64
	cancel context.CancelFunc
	done   chan struct{}
}

// NewPlayWorker returns a worker's playback side. mapRoot gives this
// machine's path of a coordinator's source folder.
func NewPlayWorker(c *Client, eng PlayEngine, mapRoot func(string) (string, bool), roots []string, version string, log *slog.Logger) *PlayWorker {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &PlayWorker{c: c, eng: eng, mapRoot: mapRoot, roots: roots, version: version, log: log, ready: make(chan struct{}),
		legs: map[id.ID]*workerLeg{}, locks: map[id.ID]*sync.Mutex{}}
}

// Busy: a conversion runs for a player.
func (p *PlayWorker) Busy() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.legs) > 0
}

// Run asks and works until ctx ends. A coordinator out of reach for 30 s
// is gone: what runs for it stops (ADR 0020, Pannes).
func (p *PlayWorker) Run(ctx context.Context) {
	// Nothing to offer before the self-test and the detection (30 s at most).
	go func() {
		p.eng.Hardware()
		close(p.ready)
	}()
	select {
	case <-p.ready:
	case <-ctx.Done():
		return
	}
	var failingSince time.Time
	wait := time.Second
	for ctx.Err() == nil {
		cmds, err := p.c.PlayPoll(ctx, p.state())
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			if failingSince.IsZero() {
				failingSince = time.Now()
				p.log.WarnContext(ctx, "coordinator not reached for playback", slog.Any("error", err))
			}
			if time.Since(failingSince) > 30*time.Second {
				p.stopAll()
			}
			select {
			case <-ctx.Done():
			case <-time.After(wait):
			}
			wait = min(wait*2, 5*time.Second)
			continue
		}
		failingSince, wait = time.Time{}, time.Second
		for _, c := range cmds {
			p.handle(ctx, c)
		}
	}
	p.stopAll()
}

// offer: the chain this worker shows, once its hardware is known.
func (p *PlayWorker) offer() *PlayChain {
	select {
	case <-p.ready:
	default:
		return nil
	}
	hw := p.eng.Hardware()
	o := &PlayChain{Hardware: hw, Kind: transcoding.ChainProcessor, Label: transcoding.ChainProcessor, MaxRuns: max(hw.MaxEncodes, 1)}
	if cs := p.eng.Chains(); len(cs) > 0 && cs[0].Kind != transcoding.ChainProcessor {
		c := cs[0]
		o.Kind, o.Label, o.Integrated, o.Room, o.MaxRuns = c.Kind, c.Label, c.Integrated, c.Room, c.MaxRuns
	}
	p.mu.Lock()
	o.Runs = len(p.legs)
	p.mu.Unlock()
	return o
}

// state: what the next poll says.
func (p *PlayWorker) state() PlayPoll {
	st := PlayPoll{Version: p.version, Roots: p.roots, Chain: p.offer(), Wait: true}
	p.mu.Lock()
	st.Decodes, p.answers = p.answers, nil
	legs := make(map[id.ID]int64, len(p.legs))
	for sid, l := range p.legs {
		legs[sid] = l.leg
	}
	p.mu.Unlock()
	for sid, leg := range legs {
		if in, ok := p.eng.Info(sid); ok {
			st.Legs = append(st.Legs, PlayLeg{Session: id.Encode(id.Session, sid), Leg: leg, Info: in})
		}
	}
	return st
}

// lock: one command at a time for a session.
func (p *PlayWorker) lock(sid id.ID) *sync.Mutex {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.locks[sid]
	if l == nil {
		l = &sync.Mutex{}
		p.locks[sid] = l
	}
	return l
}

func (p *PlayWorker) handle(ctx context.Context, c PlayCommand) {
	if c.Op == "decodes" {
		if c.Source != nil {
			hw := p.eng.Hardware()
			p.mu.Lock()
			p.answers = append(p.answers, PlayDecode{Source: *c.Source, Yes: hw.Decodes != nil && hw.Decodes(*c.Source)})
			p.mu.Unlock()
		}
		return
	}
	sid, err := id.Decode(id.Session, c.Session)
	if err != nil {
		return
	}
	switch c.Op {
	case "start":
		if c.Spec != nil {
			go p.start(ctx, sid, c.Leg, *c.Spec)
		}
	case "stop":
		go p.stop(sid, c.Leg)
	case "report":
		p.mu.Lock()
		l := p.legs[sid]
		p.mu.Unlock()
		if l != nil && l.leg == c.Leg {
			p.eng.Report(sid, time.Duration(c.PositionMs)*time.Millisecond, c.Moving)
		}
	}
}

// start runs a leg: a new conversion, a seek in one, or the part of another
// worker's playlist this one takes over.
func (p *PlayWorker) start(ctx context.Context, sid id.ID, leg int64, spec transcoding.Spec) {
	mu := p.lock(sid)
	mu.Lock()
	defer mu.Unlock()
	p.mu.Lock()
	prev := p.legs[sid]
	delete(p.legs, sid)
	p.mu.Unlock()
	if prev != nil {
		prev.cancel()
		<-prev.done
	}
	root, ok := p.mapRoot(spec.Root)
	if !ok {
		p.started(ctx, sid, leg, PlayStarted{Code: transcoding.ErrChainFull.Code, Message: "this worker does not see the source folder"})
		return
	}
	spec.Root = root
	started := time.Now()
	if err := p.eng.Start(ctx, sid, spec); err != nil {
		st := PlayStarted{Code: transcoding.ErrStart.Code, Message: err.Error()}
		var te *transcoding.Error
		if errors.As(err, &te) {
			st.Code, st.Message = te.Code, te.Msg
		}
		p.log.InfoContext(ctx, "playback conversion not started", slog.String("session", sid.String()), slog.Any("error", err))
		p.started(ctx, sid, leg, st)
		return
	}
	lctx, cancel := context.WithCancel(ctx)
	l := &workerLeg{leg: leg, cancel: cancel, done: make(chan struct{})}
	p.mu.Lock()
	p.legs[sid] = l
	p.mu.Unlock()
	go p.upload(lctx, sid, l)
	in, _ := p.eng.Info(sid)
	p.log.InfoContext(ctx, "playback conversion started", slog.String("session", sid.String()), slog.Int64("leg", leg),
		slog.Duration("seek", spec.Seek), slog.Duration("took", time.Since(started)))
	p.started(ctx, sid, leg, PlayStarted{Info: in})
}

func (p *PlayWorker) started(ctx context.Context, sid id.ID, leg int64, st PlayStarted) {
	if err := p.c.PlayStarted(ctx, sid, leg, st); err != nil && ctx.Err() == nil {
		p.log.WarnContext(ctx, "playback start not told to the coordinator", slog.Any("error", err))
	}
}

func (p *PlayWorker) stop(sid id.ID, leg int64) {
	mu := p.lock(sid)
	mu.Lock()
	defer mu.Unlock()
	p.mu.Lock()
	l := p.legs[sid]
	if l == nil || (leg != 0 && l.leg != leg) {
		p.mu.Unlock()
		return
	}
	delete(p.legs, sid)
	p.mu.Unlock()
	l.cancel()
	<-l.done
	p.eng.Stop(sid)
}

func (p *PlayWorker) stopAll() {
	p.mu.Lock()
	var sids []id.ID
	for sid := range p.legs {
		sids = append(sids, sid)
	}
	p.mu.Unlock()
	for _, sid := range sids {
		p.stop(sid, 0)
	}
}

// upload sends a leg's files as its playlist lists them, then the playlist:
// the coordinator never lists a file it does not have.
func (p *PlayWorker) upload(ctx context.Context, sid id.ID, l *workerLeg) {
	defer close(l.done)
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	sent := map[string]bool{}
	var last []byte
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		path, ok := p.eng.File(sid, transcoding.PlaylistName)
		if !ok {
			continue
		}
		b, err := sharedfile.ReadFile(path)
		if err != nil || bytes.Equal(b, last) {
			continue
		}
		complete := true
		for _, name := range listed(b) {
			if sent[name] {
				continue
			}
			src, ok := p.eng.File(sid, name)
			if !ok {
				complete = false
				break
			}
			if err := p.c.PlayFile(ctx, sid, l.leg, name, src, nil); err != nil {
				if p.gone(ctx, sid, l, err) {
					return
				}
				complete = false
				break
			}
			sent[name] = true
		}
		if !complete {
			continue
		}
		if err := p.c.PlayFile(ctx, sid, l.leg, transcoding.PlaylistName, "", b); err != nil {
			if p.gone(ctx, sid, l, err) {
				return
			}
			continue
		}
		last = b
	}
}

// gone: the coordinator wants no more of this leg (stopped, sought, or taken
// over elsewhere): its run stops.
func (p *PlayWorker) gone(ctx context.Context, sid id.ID, l *workerLeg, err error) bool {
	var ae *apiError
	if !errors.As(err, &ae) || (ae.Status != http.StatusGone && ae.Status != http.StatusInsufficientStorage) {
		if ctx.Err() == nil {
			p.log.WarnContext(ctx, "playback segment not sent", slog.Any("error", err))
		}
		return false
	}
	p.mu.Lock()
	current := p.legs[sid] == l
	if current {
		delete(p.legs, sid)
	}
	p.mu.Unlock()
	if current {
		go p.eng.Stop(sid)
	}
	return true
}

// PlayPoll asks the coordinator what to do, saying how things stand.
func (c *Client) PlayPoll(ctx context.Context, st PlayPoll) ([]PlayCommand, error) {
	var cmds []PlayCommand
	err := c.post(ctx, "/internal/v1/play/poll", st, &cmds)
	return cmds, err
}

func playPath(sid id.ID, leg int64, what string) string {
	return "/internal/v1/play/" + id.Encode(id.Session, sid) + "/" + strconv.FormatInt(leg, 10) + "/" + what
}

// PlayStarted says how a start went.
func (c *Client) PlayStarted(ctx context.Context, sid id.ID, leg int64, st PlayStarted) error {
	return c.post(ctx, playPath(sid, leg, "started"), st, nil)
}

// PlayFile sends one file of a leg: from path, or b when path is "".
func (c *Client) PlayFile(ctx context.Context, sid id.ID, leg int64, name, path string, b []byte) error {
	if path == "" {
		return c.do(ctx, http.MethodPut, playPath(sid, leg, "files/"+name), bytes.NewReader(b), int64(len(b)), nil)
	}
	f, err := sharedfile.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPut, playPath(sid, leg, "files/"+name), f, st.Size(), nil)
}
