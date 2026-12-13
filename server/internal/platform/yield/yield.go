// Package yield makes background work give way to what someone is watching
// (ADR 0068), as much as the playback needs and no more.
//
// Nothing here knows the width of the line or the speed of the disk. The
// Controller follows how the players do (what they hold ahead, the rate they
// measure, whether they wait) and how far the conversions are ahead, and
// moves what the background may take, the way TCP shares a line: more while
// the players are well, at once much less when one is not.
//
//   - two lanes, Down and Up, hold the bytes a second of downloads, copies
//     and torrents;
//   - one gate, Heavy, holds the tasks that load the processor and the disk.
//
// When nobody watches, the lanes are open and the gate too.
package yield

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
)

const (
	// Floor: what a lane always leaves, so that a slowed transfer goes on and
	// its connections stay open.
	Floor = 256 << 10
	// startDown: what Down leaves at the start of a playback across the
	// Internet when nothing was moving yet.
	startDown = 1 << 20

	// grace: a player that just started or jumped fills what it holds; it is
	// not judged meanwhile.
	grace = 12 * time.Second
	// goneAfter: no word from a player for this long (they speak every 10 s):
	// it went away without saying.
	goneAfter = 45 * time.Second
	// pausedAfter: a pause this long no longer holds anything back.
	pausedAfter = time.Minute
	// growEvery, cutEvery: at most one step up, or down, in this time.
	// The players say what a step did 10 s later: down once for each word.
	growEvery = 4 * time.Second
	cutEvery  = 9 * time.Second
	// calmAfterCut: no step up this soon after one down.
	calmAfterCut = 15 * time.Second
	// rememberBad: how long the rate at which a playback suffered is
	// approached with care.
	rememberBad = 10 * time.Minute
	// slowingFor: a lane still slows this long after it last made someone wait,
	// so that what the screens say does not flicker.
	slowingFor = 15 * time.Second
	// innocentAfter: a player still badly off this long after everything was
	// cut to the floor does not suffer from the background.
	innocentAfter = time.Minute

	// What a player holds ahead, in milliseconds.
	bufferPoor = 3_000
	bufferLow  = 12_000
	bufferFine = 20_000
	bufferWide = 30_000
	// leadPoor, leadLow: how far a conversion is ahead of its player.
	leadPoor = 6 * time.Second
	leadLow  = 20 * time.Second

	// gateStart: the heavy tasks wait while a playback starts.
	gateStart = 15 * time.Second
	// gateHold, gateHoldMax: they wait this long after trouble, twice as long
	// each time it comes back while they run.
	gateHold    = 30 * time.Second
	gateHoldMax = 10 * time.Minute
	// gateCPU: the processor is this busy without them: they wait, unless the
	// players have time ahead. A conversion takes all it finds, and these tasks
	// run at a lower priority: a busy processor alone proves nothing.
	gateCPU = 0.80
)

// Health is how a playback does.
type Health int

// From the worst to the best; Unknown: its player says nothing of it.
const (
	Bad   Health = iota
	Short        // it holds less and less, not little yet
	Tight
	Unknown
	Good
	Great
)

// Watch is a playback that starts.
type Watch struct {
	ID id.ID
	// Remote: it crosses the Internet (the viewer is away, or the film comes
	// from a linked server).
	Remote bool
	// Converts: the server converts for it.
	Converts bool
	// Arriving: the download that brings its file, if it is not whole yet:
	// that one is never slowed.
	Arriving id.ID
	// NeedBps is what the film takes, when the beats do not say; 0: not known.
	NeedBps int64
	// Light: music, which needs little. Its player says nothing of what it
	// holds: well until it waits.
	Light bool
}

// Beat is what a player says of itself.
type Beat struct {
	ID                 id.ID
	Remote, Light      bool
	Position, Duration time.Duration
	State              string // playing, paused, buffering
	// BufferMs is held ahead; negative: not said.
	BufferMs int64
	// ThroughputBps is what the player measured, NeedBps what the film takes,
	// in bits a second; 0: not known.
	ThroughputBps, NeedBps int64
}

// Conversion is where a playback's conversion is.
type Conversion struct {
	Produced time.Duration
	Speed    float64
	Ended    bool
}

// Options configure a Controller.
type Options struct {
	Log *slog.Logger
	Now func() time.Time
	// Conversion of a playback, if it has one running.
	Conversion func(session id.ID) (Conversion, bool)
	// CPUTimes: the processors' busy and total time since boot.
	CPUTimes func() (busy, total float64, ok bool)
}

type viewer struct {
	Watch
	seen       time.Time
	settled    time.Time // judged from then on
	state      string
	pausedAt   time.Time
	position   time.Duration
	buffer     int64
	health     Health
	conversion bool // what it suffers from is the conversion
}

// Controller decides what the background may take.
type Controller struct {
	log *slog.Logger
	now func() time.Time
	cpu func() (float64, float64, bool)

	down, up *Lane
	gate     *Gate

	mu         sync.Mutex
	conversion func(id.ID) (Conversion, bool)
	off        bool
	viewers    map[id.ID]*viewer
	watching   bool
	badSince   time.Time
	// The gate's own clock.
	holdUntil time.Time
	hold      time.Duration
	heavyBad  time.Time // the last trouble with the gate open

	busy0, total0 float64
	cpuLoad       float64
	ticked        time.Time
}

// New returns a controller, on.
func New(o Options) *Controller {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	c := &Controller{log: o.Log, now: o.Now, cpu: o.CPUTimes, conversion: o.Conversion, viewers: map[id.ID]*viewer{},
		down: newLane("down", o.Now), up: newLane("up", o.Now), gate: newGate(), hold: gateHold}
	return c
}

// Down is what comes in: downloads, copies received. Nil for a nil controller.
func (c *Controller) Down() *Lane {
	if c == nil {
		return nil
	}
	return c.down
}

// Up is what goes out in the background: torrents, copies sent.
func (c *Controller) Up() *Lane {
	if c == nil {
		return nil
	}
	return c.up
}

// Heavy is the gate of the tasks that load the machine.
func (c *Controller) Heavy() *Gate {
	if c == nil {
		return nil
	}
	return c.gate
}

// SetConversion says where the conversions are, once playback runs.
func (c *Controller) SetConversion(f func(id.ID) (Conversion, bool)) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.conversion = f
	c.mu.Unlock()
}

// SetOn turns the whole thing on or off (an administrator's choice).
func (c *Controller) SetOn(on bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.off = !on
	c.settle(c.now())
}

// Run measures and decides every second until ctx ends; everything is open
// afterwards.
func (c *Controller) Run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			c.SetOn(false)
			return
		case <-t.C:
			c.Tick()
		}
	}
}

// Begin: a playback starts. Across the Internet, the background steps back at
// once, before the player could suffer; at home, only if it does.
func (c *Controller) Begin(w Watch) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	c.viewers[w.ID] = &viewer{Watch: w, seen: now, settled: now.Add(grace), state: "playing", buffer: -1, health: Unknown}
	if c.off {
		return
	}
	c.settle(now)
	if w.Remote {
		c.down.stepBack(now, startDown)
		c.up.stepBack(now, Floor)
	}
	if w.Remote || w.Converts {
		c.holdHeavy(now, gateStart)
	}
}

// Beat: a player speaks.
func (c *Controller) Beat(b Beat) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	v := c.viewers[b.ID]
	if v == nil { // from before a restart of the server
		v = &viewer{Watch: Watch{ID: b.ID, Remote: b.Remote, Light: b.Light}, settled: now.Add(grace), state: "playing", buffer: -1, position: b.Position, seen: now}
		c.viewers[b.ID] = v
	}
	moved := b.Position - v.position
	if jumped := moved < -2*time.Second || moved > now.Sub(v.seen)*2+10*time.Second; jumped || (v.state == "paused" && b.State != "paused") {
		v.settled, v.buffer = now.Add(grace), -1
	}
	if b.State == "paused" {
		if v.state != "paused" {
			v.pausedAt = now
		}
	} else {
		v.pausedAt = time.Time{}
	}
	if b.NeedBps == 0 {
		b.NeedBps = v.NeedBps
	}
	v.health = judge(v, b, now)
	v.conversion = false
	v.seen, v.state, v.position, v.buffer = now, b.State, b.Position, b.BufferMs
	c.look(v, now)
	if c.settle(now); c.watching {
		c.steer(now, true)
		c.log.Debug("a player spoke", slog.Int("health", int(v.health)), slog.Int64("buffer_ms", b.BufferMs), slog.Int64("throughput_bps", b.ThroughputBps),
			slog.Int64("down", c.down.Rate()), slog.Int64("up", c.up.Rate()))
	}
}

// End: a playback is over.
func (c *Controller) End(session id.ID) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.viewers[session]; ok {
		delete(c.viewers, session)
		c.settle(c.now())
	}
}

// Spares says whether a download brings a film someone watches: it runs free.
func (c *Controller) Spares(download id.ID) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, v := range c.viewers {
		if v.Arriving == download && download != (id.ID{}) {
			return true
		}
	}
	return false
}

// Tick measures what moves, forgets who went away and looks at the conversions.
func (c *Controller) Tick() {
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	span := now.Sub(c.ticked)
	if c.ticked.IsZero() || span <= 0 {
		span = time.Second
	}
	c.ticked = now
	c.down.measure(span, !c.watching)
	c.up.measure(span, !c.watching)
	if c.cpu != nil {
		if b, t, ok := c.cpu(); ok {
			if c.total0 > 0 && t > c.total0 {
				c.cpuLoad = (c.cpuLoad + (b-c.busy0)/(t-c.total0)) / 2
			}
			c.busy0, c.total0 = b, t
		}
	}
	for _, v := range c.viewers {
		c.look(v, now)
	}
	if c.settle(now); c.watching {
		c.steer(now, false)
	}
}

// counts says whether v holds anything back now.
func (v *viewer) counts(now time.Time) bool {
	return now.Sub(v.seen) < goneAfter && (v.pausedAt.IsZero() || now.Sub(v.pausedAt) < pausedAfter)
}

// judge says how a player does from what it said, and from what it held the
// time before.
func judge(v *viewer, b Beat, now time.Time) Health {
	if b.State == "paused" {
		return Good // it only fills what it holds
	}
	fresh := now.Before(v.settled)
	if b.State == "buffering" {
		if fresh {
			return Tight
		}
		return Bad
	}
	if b.BufferMs <= 0 && v.Light {
		return Good
	}
	if b.BufferMs <= 0 {
		return Unknown // a cast receiver, an older app, a linked server
	}
	if b.Duration > 0 && b.Position+time.Duration(b.BufferMs+2000)*time.Millisecond >= b.Duration {
		return Great // the film is already there to its end
	}
	ratio := 0.0
	if b.ThroughputBps > 0 && b.NeedBps > 0 {
		ratio = float64(b.ThroughputBps) / float64(b.NeedBps)
	}
	falling := v.buffer > 0 && b.BufferMs < v.buffer-2000
	switch {
	case falling && b.BufferMs >= bufferLow && !fresh: // what is left to it no longer feeds it
		if b.BufferMs >= bufferWide {
			return Tight
		}
		return Short
	case b.BufferMs >= bufferFine && (ratio == 0 || ratio >= 2):
		return Great
	case b.BufferMs >= bufferFine:
		return Good
	case fresh:
		return Tight
	case b.BufferMs < bufferPoor, falling && b.BufferMs < bufferLow, ratio > 0 && ratio < 1.2 && b.BufferMs < bufferLow:
		return Bad
	case ratio > 0 && ratio < 1.5:
		return Tight
	}
	return Good
}

// look lowers v's health when its conversion runs short of its player. A film
// that still arrives is left out: its conversion waits for the file.
func (c *Controller) look(v *viewer, now time.Time) {
	if c.conversion == nil || v.Arriving != (id.ID{}) || v.state == "paused" || now.Before(v.settled) {
		return
	}
	conv, ok := c.conversion(v.ID)
	if !ok || conv.Ended || conv.Produced <= 0 {
		return
	}
	at := v.position
	if v.state == "playing" {
		at += now.Sub(v.seen)
	}
	lead := conv.Produced - at
	if lead < leadPoor || (lead < leadLow && conv.Speed > 0 && conv.Speed < 1.05) {
		v.health, v.conversion = Bad, true
	} else if v.conversion {
		v.health, v.conversion = Tight, false
	}
}

// settle notes whether anyone watches, and opens everything when nobody does.
func (c *Controller) settle(now time.Time) {
	was := c.watching
	c.watching = false
	for sid, v := range c.viewers {
		switch {
		case now.Sub(v.seen) > 10*time.Minute:
			delete(c.viewers, sid) // its end was never said
		case v.counts(now):
			c.watching = true
		}
	}
	if c.off {
		c.watching = false
	}
	if c.watching == was {
		return
	}
	if !c.watching {
		c.down.open()
		c.up.open()
		c.gate.set(true)
		c.badSince, c.holdUntil, c.hold, c.heavyBad = time.Time{}, time.Time{}, gateHold, time.Time{}
		c.log.Info("nobody watches any more: downloads and tasks at full speed")
	}
}

// steer moves the lanes and the gate. spoke: a player just said how it does;
// without it nothing grows, for nothing new is known.
func (c *Controller) steer(now time.Time, spoke bool) {
	worst, converting := Great, false
	for _, v := range c.viewers {
		if !v.counts(now) {
			continue
		}
		if v.health < worst {
			worst = v.health
		}
		converting = converting || (v.health == Bad && v.conversion)
	}
	if worst != Bad {
		c.badSince = time.Time{}
	} else if c.badSince.IsZero() && c.down.atFloor() && c.up.atFloor() {
		c.badSince = now
	}
	innocent := !c.badSince.IsZero() && now.Sub(c.badSince) >= innocentAfter
	for _, l := range []*Lane{c.down, c.up} {
		switch {
		case worst == Bad && !innocent:
			l.cut(now)
		case !spoke:
		case worst == Short:
			l.ease(now)
		case worst == Bad: // its trouble is elsewhere (its own line): a small share
			l.grow(now, 1.3, 0.25)
		case worst == Unknown:
			l.grow(now, 1.15, 0.5)
		case worst == Good:
			l.grow(now, 1.3, 0)
		case worst == Great:
			l.grow(now, 2, 0)
		}
	}
	c.steerHeavy(now, worst, converting, innocent)
}

// steerHeavy opens the gate when the playbacks have time to spare, and closes
// it when one runs short.
func (c *Controller) steerHeavy(now time.Time, worst Health, converting, innocent bool) {
	open := c.gate.Open()
	if worst == Bad && (converting || !innocent) {
		if open && c.gate.working() {
			// It came back with them running: they wait longer.
			if !c.heavyBad.IsZero() {
				c.hold = min(c.hold*2, gateHoldMax)
			}
			c.heavyBad = now
		}
		c.holdHeavy(now, c.hold)
		return
	}
	if open || now.Before(c.holdUntil) {
		return
	}
	if worst < Good && c.cpuLoad > gateCPU {
		return // no player says it has room, and the processor is taken without them
	}
	c.log.Info("playback has room to spare: the heavy tasks go on")
	c.gate.set(true)
}

// holdHeavy closes the gate for d at least.
func (c *Controller) holdHeavy(now time.Time, d time.Duration) {
	if until := now.Add(d); until.After(c.holdUntil) {
		c.holdUntil = until
	}
	if c.gate.Open() {
		c.gate.set(false)
		if c.gate.working() {
			c.log.Info("heavy tasks wait: someone is watching")
		}
	}
}
