package federation

import (
	"context"
	"net/http"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/yield"
)

// A link's bandwidth cap (ADR 0050): every stream and copy of a link draws
// from one pacer, so the other server never takes more of this connection
// than its owner gave, however many things it plays at once.

// burst is what a pacer lets through at once after a pause: enough for a
// player's first segment to arrive quickly, short enough to keep the cap.
const burst = 250 * time.Millisecond

// chunk is the most written in one go, so the pace stays even.
const chunk = 32 << 10

type pacer struct {
	mu   sync.Mutex
	rate float64   // bytes a second
	next time.Time // when the bytes already granted are all out
}

// wait holds until n more bytes fit under the cap; false when ctx ended.
func (p *pacer) wait(done <-chan struct{}, n int) bool {
	p.mu.Lock()
	now := time.Now()
	if p.next.Before(now.Add(-burst)) {
		p.next = now.Add(-burst)
	}
	p.next = p.next.Add(time.Duration(float64(n) / p.rate * float64(time.Second)))
	d := p.next.Sub(now)
	p.mu.Unlock()
	if d <= 0 {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-done:
		return false
	}
}

type pacers struct {
	mu sync.Mutex
	m  map[id.ID]*pacer
}

// get returns the link's pacer at its cap, nil when it has none.
func (ps *pacers) get(l Link) *pacer {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if l.MaxMbps <= 0 {
		delete(ps.m, l.ID)
		return nil
	}
	if ps.m == nil {
		ps.m = map[id.ID]*pacer{}
	}
	p := ps.m[l.ID]
	if p == nil {
		p = &pacer{}
		ps.m[l.ID] = p
	}
	rate := float64(l.MaxMbps) * 1e6 / 8
	p.mu.Lock()
	p.rate = rate // a cap changed applies to what is already playing
	p.mu.Unlock()
	return p
}

// giveWay makes a copy sent to a linked server leave the line to what is
// watched (ADR 0068).
type giveWay struct {
	http.ResponseWriter
	ctx  context.Context
	lane *yield.Lane
}

func (w giveWay) Write(b []byte) (int, error) {
	written := 0
	for len(b) > 0 {
		n := min(len(b), chunk)
		if err := w.lane.Wait(w.ctx, n); err != nil {
			return written, err
		}
		m, err := w.ResponseWriter.Write(b[:n])
		written += m
		if err != nil {
			return written, err
		}
		b = b[n:]
	}
	return written, nil
}

func (w giveWay) Unwrap() http.ResponseWriter { return w.ResponseWriter }

type pacedWriter struct {
	http.ResponseWriter
	p    *pacer
	done <-chan struct{}
}

func (w pacedWriter) Write(b []byte) (int, error) {
	written := 0
	for len(b) > 0 {
		n := min(len(b), chunk)
		if !w.p.wait(w.done, n) {
			return written, context.Canceled
		}
		m, err := w.ResponseWriter.Write(b[:n])
		written += m
		if err != nil {
			return written, err
		}
		b = b[n:]
	}
	return written, nil
}

func (w pacedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// paced is w held to the link's cap, w itself when the link has none.
func (s *Service) paced(w http.ResponseWriter, r *http.Request, l Link) http.ResponseWriter {
	p := s.pace.get(l)
	if p == nil {
		return w
	}
	return pacedWriter{ResponseWriter: w, p: p, done: r.Context().Done()}
}
