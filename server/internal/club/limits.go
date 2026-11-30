package club

import (
	"sync"
	"time"
)

// limiter counts events by key in memory: a restart forgives. The keys hold
// addresses (IP and mail) for a day at most, as the ADR says.
type limiter struct {
	mu sync.Mutex
	m  map[string][]time.Time
}

func newLimiter() *limiter { return &limiter{m: map[string][]time.Time{}} }

// allow says whether one more event fits in the window, without counting it.
func (l *limiter) allow(key string, now time.Time, window time.Duration, max int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recent(key, now, window) < max
}

// take counts an event if it fits, and says whether it did.
func (l *limiter) take(key string, now time.Time, window time.Duration, max int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.recent(key, now, window) >= max {
		return false
	}
	l.m[key] = append(l.m[key], now)
	return true
}

// limit is one counter of takeAll.
type limit struct {
	key string
	max int
}

// takeAll counts one event under every key if each one fits, all at once; otherwise counts nothing.
// Checking then counting later let a burst of simultaneous requests all pass the check before the
// first failure was counted (audit V1, 9.1): here the work is counted before it is done, and given
// back by forgive when it went well.
func (l *limiter) takeAll(now time.Time, window time.Duration, ls ...limit) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, x := range ls {
		if l.recent(x.key, now, window) >= x.max {
			return false
		}
	}
	for _, x := range ls {
		l.m[x.key] = append(l.m[x.key], now)
	}
	return true
}

// forgive takes back the last event counted under each key: what was taken went well.
func (l *limiter) forgive(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		if n := len(l.m[k]); n > 0 {
			l.m[k] = l.m[k][:n-1]
		}
		if len(l.m[k]) == 0 {
			delete(l.m, k)
		}
	}
}

// add counts an event, fitting or not.
func (l *limiter) add(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.m[key] = append(l.m[key], now)
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, key)
}

// recent keeps the events within the window. l.mu is held.
func (l *limiter) recent(key string, now time.Time, window time.Duration) int {
	times := l.m[key]
	out := times[:0]
	for _, t := range times {
		if now.Sub(t) < window {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		delete(l.m, key)
	} else {
		l.m[key] = out
	}
	return len(out)
}

// prune forgets every event older than a day.
func (l *limiter) prune(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k := range l.m {
		l.recent(k, now, 24*time.Hour)
	}
}
