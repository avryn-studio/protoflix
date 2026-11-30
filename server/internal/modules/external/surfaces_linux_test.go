//go:build linux && (amd64 || arm64)

package external

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/surfaces"
)

type forgets struct {
	mu      sync.Mutex
	pending []string
	round   uint64
}

func (f *forgets) Pending(context.Context, string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.pending), nil
}

func (f *forgets) Forgotten(_ context.Context, _ string, done []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pending = slices.DeleteFunc(f.pending, func(s string) bool { return slices.Contains(done, s) })
	return nil
}

func (f *forgets) Round() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.round
}

// An account gone is forgotten at start, and again as soon as another goes.
func TestAccountsGoneAreForgotten(t *testing.T) {
	f := &forgets{pending: []string{"gone-1"}, round: 1}
	m, _ := running(t, "testmod", Options{Forgets: f})
	m.def.Surfaces = append(m.def.Surfaces, SurfaceDef{Name: "echo", Placement: "nav", Clients: map[string]bool{"web": true},
		Audience: "everyone", Label: map[string]string{"fr": "e", "en": "e"}, Icon: "list"})
	report(t, m, map[string]any{})
	waitUntil(t, "first forgotten", func() bool { p, _ := f.Pending(context.Background(), ""); return len(p) == 0 })
	f.mu.Lock()
	f.pending, f.round = append(f.pending, "gone-2"), 2
	f.mu.Unlock()
	var asked string
	waitUntil(t, "second forgotten", func() bool {
		raw, err := m.Render(context.Background(), surfaces.Request{Surface: "echo", Subject: "someone"})
		asked = string(raw)
		return err == nil && strings.Contains(asked, "gone-2")
	})
	if !strings.Contains(asked, "gone-1") {
		t.Errorf("%s", asked)
	}
}

func TestSurfaceCallsReachTheProgram(t *testing.T) {
	m, _ := running(t, "testmod", Options{})
	for _, name := range []string{"echo", "slow", "big"} {
		m.def.Surfaces = append(m.def.Surfaces, SurfaceDef{Name: name, Placement: "nav", Clients: map[string]bool{"web": true},
			Audience: "everyone", Label: map[string]string{"fr": name, "en": name}, Icon: "list"})
	}
	report(t, m, map[string]any{})
	account := id.New()
	ctx := context.Background()
	raw, err := m.Render(ctx, surfaces.Request{Surface: "echo", Params: map[string]string{"scope": "all"},
		Context: surfaces.Context{ItemID: "itm_x", PositionMS: 60000}, Locale: "fr", Audience: "admin", Subject: "pseudo-test.good"})
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Blocks []struct{ Text string } `json:"blocks"`
	}
	if err := json.Unmarshal(raw, &page); err != nil || len(page.Blocks) != 1 {
		t.Fatalf("%s %v", raw, err)
	}
	asked := page.Blocks[0].Text
	for _, want := range []string{`"subject":"pseudo-test.good"`, `"scope":"all"`, `"item_id":"itm_x"`, `"position_ms":60000`, `"audience":"admin"`} {
		if !strings.Contains(asked, want) {
			t.Errorf("%s not in %s", want, asked)
		}
	}
	// Nothing names the account: the request has no field for it.
	if strings.Contains(asked, account.String()) || strings.Contains(asked, "ccount") {
		t.Errorf("account sent: %s", asked)
	}
	if _, err := m.Render(ctx, surfaces.Request{Surface: "echo"}); err == nil {
		t.Error("asked without a subject")
	}
	raw, err = m.Action(ctx, surfaces.Request{Surface: "echo", Subject: "pseudo-test.good"}, "retry", map[string]any{"n": 2})
	if err != nil || !strings.Contains(string(raw), `\"action\":\"retry\"`) || !strings.Contains(string(raw), `\"n\":2`) {
		t.Errorf("action: %s %v", raw, err)
	}
	// Slow: given up at the limit, not held.
	start := time.Now()
	if _, err := m.Render(ctx, surfaces.Request{Surface: "slow", Subject: "pseudo-test.good"}); err == nil {
		t.Error("slow surface answered")
	}
	if d := time.Since(start); d > surfaceTimeout+time.Second {
		t.Errorf("held %v", d)
	}
	if _, err := m.Render(ctx, surfaces.Request{Surface: "big", Subject: "pseudo-test.good"}); err == nil {
		t.Error("an answer over the limit was taken")
	}
	// Still answering after both.
	if _, err := m.Render(ctx, surfaces.Request{Surface: "echo", Subject: "pseudo-test.good"}); err != nil {
		t.Errorf("after: %v", err)
	}
}
