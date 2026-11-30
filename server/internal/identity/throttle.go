package identity

import (
	"sort"
	"strings"
	"sync"
	"time"
)

// Throttle slows down guessing (passwords, quick codes, invitation codes).
//
// Each key (an IP, an email, an account on a device) may fail Free times
// within Window; after that it is blocked for Base, doubling with each
// further failure up to Max. A success clears the key. State is in memory
// (ADR 0013): a restart forgets it, which only gives an attacker a fresh
// small allowance; the quick code also has a durable failure counter.
//
// Begin also counts attempts in flight: failures are only known after a slow
// password check, and a burst sent at once must not all pass before the first
// one fails.
type Throttle struct {
	Free int
	// AccountFree replaces Free for "account:" keys, which many addresses
	// share: a stranger must not be able to lock an account out cheaply.
	AccountFree int
	Window      time.Duration
	Base        time.Duration
	Max         time.Duration
	// MaxKeys bounds memory: beyond it, entries are dropped, never an account still counting failures.
	MaxKeys int

	mu        sync.Mutex
	keys      map[string]*throttleEntry
	now       func() time.Time
	lastPrune time.Time
}

type throttleEntry struct {
	failures     int
	inflight     int
	firstFailure time.Time
	blockedUntil time.Time
	lastSeen     time.Time
}

// NewThrottle returns a throttle with conservative defaults.
func NewThrottle(now func() time.Time) *Throttle {
	if now == nil {
		now = time.Now
	}
	return &Throttle{Free: 5, AccountFree: 50, Window: 15 * time.Minute, Base: 30 * time.Second, Max: 15 * time.Minute,
		MaxKeys: 10000, keys: map[string]*throttleEntry{}, now: now}
}

// Allow returns 0 if the keys may attempt now, or how long to wait.
func (t *Throttle) Allow(keys ...string) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	var wait time.Duration
	for _, k := range keys {
		e := t.keys[k]
		if e == nil {
			continue
		}
		if d := e.blockedUntil.Sub(now); d > wait {
			wait = d
		}
	}
	return wait
}

// Begin reserves an attempt on every key. It returns how long to wait when
// the attempt is refused; otherwise call release when the attempt has ended,
// after Fail or Succeed.
func (t *Throttle) Begin(keys ...string) (wait time.Duration, release func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	for _, k := range keys {
		e := t.keys[k]
		if e == nil {
			continue
		}
		if d := e.blockedUntil.Sub(now); d > wait {
			wait = d
		}
		failures := e.failures
		if t.expired(e, now) {
			failures = 0
		}
		if e.inflight > 0 && failures+e.inflight > t.free(k) && wait < time.Second {
			wait = time.Second // too many at once: those in flight decide
		}
	}
	if wait > 0 {
		return wait, nil
	}
	for _, k := range keys {
		e := t.keys[k]
		if e == nil {
			e = &throttleEntry{}
			t.keys[k] = e
		}
		e.inflight++
		e.lastSeen = now
	}
	t.prune(now)
	return 0, func() { t.end(keys) }
}

func (t *Throttle) end(keys []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, k := range keys {
		e := t.keys[k]
		if e == nil {
			continue // cleared by a success, or pruned
		}
		if e.inflight > 0 {
			e.inflight--
		}
		if e.inflight == 0 && e.failures == 0 {
			delete(t.keys, k)
		}
	}
}

func (t *Throttle) free(key string) int {
	if strings.HasPrefix(key, "account:") {
		return t.AccountFree
	}
	return t.Free
}

func (t *Throttle) expired(e *throttleEntry, now time.Time) bool {
	return now.Sub(e.firstFailure) > t.Window && now.After(e.blockedUntil)
}

// Fail records a failed attempt for every key.
func (t *Throttle) Fail(keys ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	for _, k := range keys {
		e := t.keys[k]
		if e == nil {
			e = &throttleEntry{}
			t.keys[k] = e
		}
		if t.expired(e, now) {
			e.failures, e.firstFailure, e.blockedUntil = 0, now, time.Time{}
		}
		e.failures++
		e.lastSeen = now
		if free := t.free(k); e.failures > free {
			d := t.Base << min(e.failures-free-1, 20)
			if d > t.Max || d <= 0 {
				d = t.Max
			}
			e.blockedUntil = now.Add(d)
		}
	}
	t.prune(now)
}

// Succeed clears the keys.
func (t *Throttle) Succeed(keys ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, k := range keys {
		delete(t.keys, k)
	}
}

// prune keeps memory bounded without giving an attacker a way to erase a block. A flood of new
// keys (one IPv6 /64 each, made-up emails) used to push out arbitrary entries, blocked ones
// included, which handed an account a fresh allowance (audit V1, 1.7). Now:
//   - past MaxKeys, keys whose window is over go first, at most once a second;
//   - an "account:" key that still counts failures is never dropped: it is the ceiling against
//     guessing from many addresses, and each failure behind it cost an Argon2 check, which bounds
//     how many there can be;
//   - the other keys are held to MaxKeys, least recently seen dropped first.
func (t *Throttle) prune(now time.Time) {
	if len(t.keys) <= t.MaxKeys {
		return
	}
	if now.Sub(t.lastPrune) >= time.Second {
		t.lastPrune = now
		for k, e := range t.keys {
			if e.inflight == 0 && t.expired(e, now) && now.Sub(e.lastSeen) > t.Window {
				delete(t.keys, k)
			}
		}
	}
	limit := t.MaxKeys
	type aged struct {
		k string
		t time.Time
	}
	var drop []aged
	held := 0
	for k, e := range t.keys {
		switch {
		case strings.HasPrefix(k, "account:") && e.failures > 0 && !t.expired(e, now):
			held++
		case e.inflight == 0:
			drop = append(drop, aged{k, e.lastSeen})
		}
	}
	over := len(t.keys) - held - limit
	if over <= 0 {
		return
	}
	sort.Slice(drop, func(i, j int) bool { return drop[i].t.Before(drop[j].t) })
	over += limit / 10 // a tenth of room, not a sort per request
	for _, a := range drop[:min(len(drop), over)] {
		delete(t.keys, a.k)
	}
}
