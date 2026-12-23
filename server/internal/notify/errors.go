package notify

import (
	"context"
	"strconv"
	"sync"
	"time"
)

// ErrorsRepeated tells the administrators that an error keeps coming back
// (ADR 0053): component, message (a literal of the code), count (in the
// last hour), others (other errors repeating at the same time), group (the
// id of its group in Erreurs récentes).
const ErrorsRepeated = "errors.repeated"

// ErrorGroup is a group of recent errors, as the logs keep it.
type ErrorGroup struct {
	ID, Level, Component, Message string
	// Counted: its lines so far, without the requests their client gave up.
	Counted   int
	FirstSeen time.Time
}

// The alert's thresholds: so many lines of one error within the window,
// one alert per error a day, one alert at most every quiet period.
const (
	repeatCount  = 10
	repeatWindow = time.Hour
	repeatAgain  = 24 * time.Hour
	repeatQuiet  = 30 * time.Minute
)

type repeats struct {
	mu   sync.Mutex
	seen map[string][]point
	told map[string]time.Time
	last time.Time
}

type point struct {
	at      time.Time
	counted int
}

// checkErrors looks at the groups of recent errors and tells once when one
// came back repeatCount times within the hour. Warnings do not count, nor
// the lines of a request its client gave up.
func (s *Service) checkErrors(ctx context.Context) {
	if s.o.Errors == nil {
		return
	}
	now := s.o.Now()
	r := &s.repeats
	r.mu.Lock()
	if r.seen == nil {
		r.seen, r.told = map[string][]point{}, map[string]time.Time{}
	}
	type rising struct {
		g    ErrorGroup
		rise int
	}
	var up []rising
	present := map[string]bool{}
	for _, g := range s.o.Errors() {
		if g.Level != "ERROR" {
			continue
		}
		present[g.ID] = true
		pts := r.seen[g.ID]
		if len(pts) > 0 && g.Counted < pts[len(pts)-1].counted {
			pts = nil // the list was cleared: counted from 0 again
		}
		if len(pts) == 0 && now.Sub(g.FirstSeen) <= repeatWindow {
			pts = []point{{g.FirstSeen, 0}} // all its lines are within the window
		}
		pts = append(pts, point{now, g.Counted})
		// The oldest point kept is the last one before the window.
		for len(pts) > 1 && now.Sub(pts[1].at) >= repeatWindow {
			pts = pts[1:]
		}
		r.seen[g.ID] = pts
		if rise := g.Counted - pts[0].counted; rise >= repeatCount && now.Sub(r.told[g.ID]) >= repeatAgain {
			up = append(up, rising{g, rise})
		}
	}
	for k := range r.seen {
		if !present[k] {
			delete(r.seen, k)
		}
	}
	for k, t := range r.told {
		if now.Sub(t) >= repeatAgain {
			delete(r.told, k)
		}
	}
	if len(up) == 0 || now.Sub(r.last) < repeatQuiet {
		r.mu.Unlock()
		return
	}
	top := up[0]
	for _, u := range up[1:] {
		if u.rise > top.rise {
			top = u
		}
	}
	for _, u := range up {
		r.told[u.g.ID] = now
	}
	r.last = now
	r.mu.Unlock()
	count, others := strconv.Itoa(top.rise), strconv.Itoa(len(up)-1)
	s.add(ctx, Notification{Kind: ErrorsRepeated, Params: map[string]string{
		"component": top.g.Component, "message": top.g.Message, "count": count, "others": others, "group": top.g.ID,
	}, Key: "errors:" + top.g.ID + ":" + now.UTC().Format("2006010215"),
		Outside: map[string]string{"component": top.g.Component, "message": top.g.Message, "count": count, "others": others}})
}
