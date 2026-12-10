package catalog

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// totalsKeep bounds how long a total is trusted without a change being heard: a
// net, should a change ever be made without saying so.
const totalsKeep = 10 * time.Minute

// totalCache keeps the count of a list until the catalogue changes (audit V1 13.1).
// Counting a grid of 50 000 titles costs about 640 ms, on every first page. A cache of
// 30 s was tried, then removed: it gave a wrong total just after a scan. This one is
// forgotten as soon as a library says it changed (ForgetTotals), before the event
// that has clients read again goes out.
//
// The count depends only on the query (libraries, filters, age limit, works left out),
// never on who asks, so two accounts with the same view share an entry.
type totalCache struct {
	mu  sync.Mutex
	gen uint64
	m   map[string]totalEntry
}

type totalEntry struct {
	n   int
	gen uint64
	at  time.Time
}

// totalKey names what a count depends on; "" when it is not kept (a text search:
// each query is its own, and the index moves with every identification).
func totalKey(q Query) string {
	if q.Text != "" {
		return ""
	}
	var b strings.Builder
	for _, l := range q.Libraries {
		b.WriteString(l.String())
		b.WriteByte(',')
	}
	b.WriteByte('|')
	for _, h := range q.Hidden {
		b.WriteString(h.String())
		b.WriteByte(',')
	}
	fmt.Fprintf(&b, "|%s|%s|%d|%d|%s|%d|%s", q.Kind, q.Genre, q.YearMin, q.YearMax, q.Quality, q.AgeLimit, q.Origin)
	if q.Person != nil {
		b.WriteString("|p" + q.Person.String())
	}
	if q.Saga != nil {
		b.WriteString("|s" + q.Saga.String())
	}
	return b.String()
}

// total returns the count of q, kept or counted.
func (s *Service) total(ctx context.Context, q Query) (int, error) {
	key := totalKey(q)
	if key == "" {
		return s.store.CountTop(ctx, q)
	}
	n, gen, ok := s.totals.get(key)
	if ok {
		return n, nil
	}
	n, err := s.store.CountTop(ctx, q)
	if err != nil {
		return 0, err
	}
	s.totals.put(key, n, gen)
	return n, nil
}

// get returns a kept count, or the generation to count under.
func (c *totalCache) get(key string) (n int, gen uint64, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, found := c.m[key]; found && e.gen == c.gen && time.Since(e.at) < totalsKeep {
		return e.n, c.gen, true
	}
	return 0, c.gen, false
}

// put keeps a count made under gen; a change heard meanwhile leaves it out.
func (c *totalCache) put(key string, n int, gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen != gen {
		return
	}
	if c.m == nil {
		c.m = map[string]totalEntry{}
	}
	c.m[key] = totalEntry{n: n, gen: gen, at: time.Now()}
}

// musicTotalKey names what the count of a music list depends on ("" for a search).
func musicTotalKey(list string, q MusicQuery) string {
	if q.Text != "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("music:" + list + "|")
	for _, l := range q.Libs {
		b.WriteString(l.String())
		b.WriteByte(',')
	}
	fmt.Fprintf(&b, "|%d|%s", q.AgeLimit, q.Genre)
	if q.Artist != nil {
		b.WriteString("|a" + q.Artist.String())
	}
	return b.String()
}

// ForgetTotals: a catalogue changed; every kept count is dropped.
func (s *Service) ForgetTotals() {
	c := &s.totals
	c.mu.Lock()
	c.gen++
	clear(c.m)
	c.mu.Unlock()
}
