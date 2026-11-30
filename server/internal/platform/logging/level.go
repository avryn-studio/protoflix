package logging

import (
	"log/slog"
	"sync"
	"time"
)

// Level is the level the journal is written at. The admin may lower it for
// a while (debug, to understand a problem): it comes back to the level of
// the configuration by itself, so a forgotten debug does not fill the disk.
type Level struct {
	v    *slog.LevelVar
	base slog.Level

	mu    sync.Mutex
	until time.Time
	timer *time.Timer
}

// NewLevel starts at base, the configuration's level.
func NewLevel(base slog.Level) *Level {
	v := &slog.LevelVar{}
	v.Set(base)
	return &Level{v: v, base: base}
}

// MaxTemporary bounds a change of level.
const MaxTemporary = 24 * time.Hour

// Get returns the level now, and until when it holds if it is temporary.
func (l *Level) Get() (slog.Level, time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.v.Level(), l.until
}

// Base is the configuration's level.
func (l *Level) Base() slog.Level { return l.base }

// Set changes the level for d (at most MaxTemporary), then back to the base.
// Setting the base level itself ends a temporary change.
func (l *Level) Set(level slog.Level, d time.Duration) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	l.v.Set(level)
	l.until = time.Time{}
	if level == l.base {
		return l.until
	}
	if d <= 0 || d > MaxTemporary {
		d = MaxTemporary
	}
	l.until = time.Now().Add(d)
	l.timer = time.AfterFunc(d, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.v.Set(l.base)
		l.until = time.Time{}
		l.timer = nil
	})
	return l.until
}
