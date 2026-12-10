package transcoding

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// A card whose places are shared (N100, 2026-12-10): the administration
// counts the conversions running on it, though none is placed on a chain,
// and a viewer turned away leaves its reason in the journal.
func TestPooledCardCountsRunsAndLogsRefusal(t *testing.T) {
	m, _ := pooledManager(t, 4, 2, 0, true, 1, 10*time.Minute)
	var logged syncBuffer
	m.o.Logger = slog.New(slog.NewTextHandler(&logged, nil))
	for range 4 {
		if err := m.Start(context.Background(), id.New(), cardSpec()); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Start(context.Background(), id.New(), cardSpec()); !errors.Is(err, ErrBusy) {
		t.Fatalf("a fifth on four places: %v", err)
	}
	if s := logged.String(); !strings.Contains(s, "transcoding: refused") || !strings.Contains(s, "why=card_places") {
		t.Fatalf("refusal not logged: %q", s)
	}
	runs := -1
	for _, c := range m.Chains() {
		if c.Hardware.Name == "card" {
			runs = c.Runs
		}
	}
	if runs != 4 {
		t.Fatalf("runs on the card: %d, want 4", runs)
	}
}

// Hybrid adds no place to a card whose places are shared: the estimate
// stays where admission is (N100: 8 shown as 9, the 9th refused).
func TestEstimatePooledHybridAddsNone(t *testing.T) {
	hw := Hardware{Name: "vaapi:/dev/dri/renderD128", MaxEncodes: 8, DecodePlaces: 8, HybridDecode: true}
	chains := []ChainState{{Chain: Chain{Hardware: hw, Kind: "vaapi", Capacity: 8, Integrated: true}, Room: 8, MaxRuns: 8, Enabled: true}}
	off := Preset(ModeBalanced, chains, nil)
	off.Release, off.Hybrid = false, false
	on := off
	on.Hybrid = true
	if a, b := estimate(off, chains, nil, 4), estimate(on, chains, nil, 4); b.Viewers4K != a.Viewers4K {
		t.Fatalf("hybrid on a pooled card: %d viewers, %d without", b.Viewers4K, a.Viewers4K)
	}
	hw.DecodePlaces = 0
	chains[0].Hardware = hw
	if a, b := estimate(off, chains, nil, 4), estimate(on, chains, nil, 4); b.Viewers4K <= a.Viewers4K {
		t.Fatalf("hybrid on a card of its own places: %d viewers, %d without", b.Viewers4K, a.Viewers4K)
	}
}
