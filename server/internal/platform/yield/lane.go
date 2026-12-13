package yield

import (
	"context"
	"math"
	"sync"
	"time"
)

// Lane is one way of the background's bytes: a rate shared by everything that
// waits on it, 0 while it is open. A nil Lane is open.
type Lane struct {
	name string
	now  func() time.Time

	mu      sync.Mutex
	rate    float64 // bytes a second; 0: open
	tokens  float64
	filled  time.Time
	changed chan struct{} // closed when the rate moves
	held    time.Time     // when it last made someone wait

	moved float64 // bytes since the last measure
	used  float64 // bytes a second, smoothed
	full  float64 // the most it took lately with nobody watching

	grown, lowered time.Time
	bad            float64 // what it took when a playback last suffered
}

func newLane(name string, now func() time.Time) *Lane {
	return &Lane{name: name, now: now, changed: make(chan struct{})}
}

// Wait counts n bytes and holds until they fit; only ctx ends it early.
func (l *Lane) Wait(ctx context.Context, n int) error {
	if l == nil || n <= 0 {
		return ctx.Err()
	}
	l.mu.Lock()
	l.moved += float64(n)
	for {
		now := l.now()
		if l.rate <= 0 {
			l.mu.Unlock()
			return ctx.Err()
		}
		l.tokens = min(l.tokens+now.Sub(l.filled).Seconds()*l.rate, l.rate/4)
		l.filled = now
		if l.tokens > 0 {
			l.tokens -= float64(n)
			l.mu.Unlock()
			return ctx.Err()
		}
		wait, changed := time.Duration((1-l.tokens)/l.rate*float64(time.Second)), l.changed
		l.held = now
		l.mu.Unlock()
		t := time.NewTimer(max(wait, time.Millisecond))
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-changed:
			t.Stop()
		case <-t.C:
		}
		l.mu.Lock()
	}
}

// Moved counts bytes that another program moved, held by Rate on its side.
func (l *Lane) Moved(n int64) {
	if l == nil || n <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.moved += float64(n)
	if l.rate > 0 && l.used > l.rate/2 {
		l.held = l.now()
	}
}

// Rate is what the lane leaves now, in bytes a second; 0: open.
func (l *Lane) Rate() int64 {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return int64(l.rate)
}

// Slowing says whether something waits on the lane, now or a moment ago.
func (l *Lane) Slowing() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.rate > 0 && l.now().Sub(l.held) < slowingFor && !l.held.IsZero()
}

func (l *Lane) set(rate float64) {
	if rate == l.rate {
		return
	}
	if l.rate <= 0 {
		l.tokens, l.filled = 0, l.now()
	}
	l.rate = rate
	close(l.changed)
	l.changed = make(chan struct{})
}

// measure smooths what moved in span. free: nobody watches, so what it takes
// is all it can.
func (l *Lane) measure(span time.Duration, free bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.used = (l.used + l.moved/span.Seconds()) / 2
	l.moved = 0
	// A line at rest says nothing of what it can take: after a quiet night, the
	// first playback would find it unknown, and hold everything near the floor.
	if free && l.used > Floor {
		l.full = max(l.used, l.full*0.998)
	} else {
		l.full = max(l.used, l.full)
	}
}

// open lets everything through.
func (l *Lane) open() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.set(0)
	l.bad, l.grown, l.lowered = 0, time.Time{}, time.Time{}
}

// stepBack leaves a quarter of what moves, before any trouble; least when
// nothing moves.
func (l *Lane) stepBack(now time.Time, least float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	to := max(l.used/4, least)
	if l.rate <= 0 || to < l.rate {
		l.set(to)
	}
	l.grown = now
}

// cut halves what really moves.
func (l *Lane) cut(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lowered) < cutEvery {
		return
	}
	from := l.used
	if l.rate > 0 {
		from = min(from, l.rate)
	}
	l.suffered(from, now)
	l.set(max(from/2, Floor))
}

// ease takes back a little, while there is time: what a playback holds goes
// down at what really moves.
func (l *Lane) ease(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lowered) < cutEvery {
		return
	}
	from := l.used
	if l.rate > 0 {
		from = min(from, l.rate)
	}
	l.suffered(from, now)
	l.set(max(from*0.75, Floor))
}

// suffered remembers the rate to be careful about: the one that began it, not
// those of the steps down that follow.
func (l *Lane) suffered(from float64, now time.Time) {
	if l.bad <= 0 || now.Sub(l.lowered) > 2*cutEvery {
		l.bad = from
	}
	l.lowered = now
}

func (l *Lane) atFloor() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.rate > 0 && l.rate <= Floor*1.01
}

// grow leaves more by a factor, when what it left is taken. share bounds it to
// a part of all the lane can take; 0: no bound.
func (l *Lane) grow(now time.Time, by, share float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.rate <= 0 || now.Sub(l.grown) < growEvery || (!l.lowered.IsZero() && now.Sub(l.lowered) < calmAfterCut) || l.used < l.rate*0.6 {
		return
	}
	to := l.rate * by
	if l.bad > 0 {
		if now.Sub(l.lowered) > rememberBad {
			l.bad = 0
		} else if careful := l.bad * 0.8; to > careful { // a playback suffered there
			to = max(min(to, careful), l.rate*1.05)
		}
	}
	if share > 0 {
		to = min(to, max(l.full*share, Floor))
	}
	if to > l.rate {
		l.set(math.Round(to))
		l.grown = now
	}
}
