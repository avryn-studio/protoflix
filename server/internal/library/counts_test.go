package library

import (
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// The works counted are kept until a library changes; a count made before a change is not kept after it
// (audit 2026-12).
func TestCountsAreKeptUntilAChange(t *testing.T) {
	s := &Service{}
	lib := id.New()
	_, gen, ok := s.counts.get(99)
	if ok {
		t.Fatal("kept before being counted")
	}
	s.counts.put(99, map[id.ID]Counts{lib: {Items: 3}}, gen)
	if c, _, ok := s.counts.get(99); !ok || c[lib].Items != 3 {
		t.Fatal("not kept")
	}
	if _, _, ok := s.counts.get(10); ok {
		t.Fatal("the count of one age limit serves another")
	}
	s.CatalogChanged(lib)
	_, now, ok := s.counts.get(99)
	if ok {
		t.Fatal("kept after a change")
	}
	s.counts.put(99, map[id.ID]Counts{lib: {Items: 3}}, gen)
	if _, _, ok := s.counts.get(99); ok {
		t.Fatal("a count made before the change is kept")
	}
	s.counts.put(99, nil, now)
	e := s.counts.m[99]
	e.at = time.Now().Add(-2 * countsKeep)
	s.counts.m[99] = e
	if _, _, ok := s.counts.get(99); ok {
		t.Fatal("trusted for ever")
	}
}
