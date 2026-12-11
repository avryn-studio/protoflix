package notify

import (
	"context"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

type repeatStore struct {
	mu   sync.Mutex
	kept []Notification
	keys map[string]bool
}

func (s *repeatStore) Add(_ context.Context, n Notification) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.keys == nil {
		s.keys = map[string]bool{}
	}
	if s.keys[n.Key] {
		return false, nil
	}
	s.keys[n.Key] = true
	s.kept = append(s.kept, n)
	return true, nil
}

func (s *repeatStore) List(context.Context, id.ID, bool, id.ID, int) ([]Notification, error) {
	return nil, nil
}
func (s *repeatStore) Purge(context.Context, time.Time) (int64, error) { return 0, nil }

// One error that keeps coming back is told once, with its count; warnings,
// slow errors and requests their client gave up are not; a second error at
// the same moment joins the same notification; the same error is not told
// again within the day.
func TestARepeatedErrorIsToldOnce(t *testing.T) {
	now := time.Date(2026, 12, 11, 14, 0, 0, 0, time.UTC)
	start := now
	groups := map[string]*ErrorGroup{}
	st := &repeatStore{}
	s := New(Options{Store: st, Now: func() time.Time { return now }, Errors: func() []ErrorGroup {
		var out []ErrorGroup
		for _, g := range groups {
			out = append(out, *g)
		}
		return out
	}})
	tick := func(d time.Duration) {
		now = now.Add(d)
		s.checkErrors(context.Background())
	}
	groups["a"] = &ErrorGroup{ID: "a", Level: "ERROR", Component: "playback", Message: "conversion failed", FirstSeen: start}
	groups["w"] = &ErrorGroup{ID: "w", Level: "WARN", Message: "slow disk", Counted: 500, FirstSeen: start}
	groups["slow"] = &ErrorGroup{ID: "slow", Level: "ERROR", Message: "scan failed", FirstSeen: start}
	// Nine lines in the hour, the slow one at one an hour: nothing.
	for i := range 9 {
		groups["a"].Counted++
		if i%3 == 0 {
			groups["slow"].Counted++
		}
		tick(time.Minute)
	}
	for range 3 {
		groups["slow"].Counted += 5
		tick(time.Hour)
	}
	if len(st.kept) != 0 {
		t.Fatalf("told too early: %+v", st.kept)
	}
	// A burst: the error and a second one, at the same minute.
	groups["a"].Counted += 25
	groups["b"] = &ErrorGroup{ID: "b", Level: "ERROR", Message: "artwork failed", Counted: 12, FirstSeen: now}
	tick(time.Minute)
	if len(st.kept) != 1 {
		t.Fatalf("%d notifications", len(st.kept))
	}
	n := st.kept[0]
	if n.Kind != ErrorsRepeated || n.Account != nil || n.Params["message"] != "conversion failed" || n.Params["count"] != "25" ||
		n.Params["others"] != "1" || n.Params["group"] != "a" || n.Params["component"] != "playback" {
		t.Fatalf("notification: %+v", n)
	}
	// Still repeating, and a third one: quiet for a while, then the new one only.
	for range 20 {
		groups["a"].Counted += 5
		tick(time.Minute)
	}
	groups["c"] = &ErrorGroup{ID: "c", Level: "ERROR", Message: "backup failed", Counted: 0, FirstSeen: now}
	for range 15 {
		groups["c"].Counted++
		tick(time.Minute)
	}
	if len(st.kept) != 2 || st.kept[1].Params["group"] != "c" || st.kept[1].Params["others"] != "0" {
		t.Fatalf("after: %+v", st.kept)
	}
	// The list cleared by the admin: counted from zero again.
	groups["c"].Counted = 2
	tick(time.Minute)
	if len(st.kept) != 2 {
		t.Fatalf("a cleared list told: %+v", st.kept[2:])
	}
}
