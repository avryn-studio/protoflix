package subject_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/modules/subject"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
)

type memStore struct {
	mu sync.Mutex
	m  map[string]json.RawMessage
}

func (s *memStore) Settings(_ context.Context, prefix string) (map[string]json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]json.RawMessage{}
	for k, v := range s.m {
		if strings.HasPrefix(k, prefix) {
			out[k] = v
		}
	}
	return out, nil
}

func (s *memStore) Put(_ context.Context, vals map[string]json.RawMessage, _ *id.ID, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range vals {
		if v == nil {
			delete(s.m, k)
		} else {
			s.m[k] = v
		}
	}
	return nil
}

func TestPseudonyms(t *testing.T) {
	ctx := context.Background()
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	store := &memStore{m: map[string]json.RawMessage{}}
	keys := subject.NewKeys(store, box)
	alice, bob := id.New(), id.New()
	a1, _ := keys.Of(ctx, "x.one", alice)
	a2, _ := keys.Of(ctx, "x.one", alice)
	b1, _ := keys.Of(ctx, "x.one", bob)
	other, _ := keys.Of(ctx, "x.two", alice)
	if a1 == "" || a1 != a2 || a1 == b1 || a1 == other {
		t.Fatalf("%q %q %q %q", a1, a2, b1, other)
	}
	if strings.Contains(a1, alice.String()) || len(a1) != 32 {
		t.Errorf("pseudonym %q", a1)
	}
	// Kept sealed: the stored value is not the key, and a new server reads it back.
	raw := string(store.m[subject.SettingKey("x.one")])
	if raw == "" {
		t.Fatal("key not stored")
	}
	again, _ := subject.NewKeys(store, box).Of(ctx, "x.one", alice)
	if again != a1 {
		t.Error("not stable across restarts")
	}
	// Purged: a new key, new pseudonyms.
	_ = store.Put(ctx, map[string]json.RawMessage{subject.SettingKey("x.one"): nil}, nil, time.Now())
	if fresh, _ := keys.Of(ctx, "x.one", alice); fresh == a1 {
		t.Error("same pseudonym after purge")
	}
	if _, err := keys.Of(ctx, "x.one", id.Nil); err == nil {
		t.Error("no account")
	}
}

// An account gone goes on the list of each module that has pseudonyms, and only
// those; the list empties as modules forget.
func TestForgetAccount(t *testing.T) {
	ctx := context.Background()
	box, _ := secretbox.New(make([]byte, 32))
	store := &memStore{m: map[string]json.RawMessage{}}
	keys := subject.NewKeys(store, box)
	gone, kept := id.New(), id.New()
	pa, _ := keys.Of(ctx, "x.one", gone)
	pb, _ := keys.Of(ctx, "x.two", gone)
	_, _ = keys.Of(ctx, "x.one", kept)
	before := keys.Round()
	if err := keys.ForgetAccount(ctx, gone); err != nil {
		t.Fatal(err)
	}
	_ = keys.ForgetAccount(ctx, gone) // twice: listed once
	if keys.Round() == before {
		t.Error("round not moved")
	}
	one, _ := keys.Pending(ctx, "x.one")
	two, _ := keys.Pending(ctx, "x.two")
	none, _ := keys.Pending(ctx, "x.three")
	if len(one) != 1 || one[0] != pa || len(two) != 1 || two[0] != pb || len(none) != 0 {
		t.Fatalf("%v %v %v", one, two, none)
	}
	if err := keys.Forgotten(ctx, "x.one", one); err != nil {
		t.Fatal(err)
	}
	if left, _ := keys.Pending(ctx, "x.one"); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	if _, ok := store.m[subject.ForgetKey("x.one")]; ok {
		t.Error("empty list kept")
	}
}
