package transcoding_test

import (
	"testing"

	"protoflix/server/internal/transcoding"
)

// Where the bench saw no hybrid one keep up beside the full card, the switch
// is not offered: it would change nothing (the N100, 2026-12-10).
func TestNoHybridSwitchWhereTheBenchSawNone(t *testing.T) {
	e := &hwEngine{hw: transcoding.Hardware{Name: "card", MaxEncodes: 4, HybridDecode: true}}
	m := hwManager(t, e, transcoding.Options{MaxRuns: 20})
	m.Chains() // detected
	if _, available := m.HybridState(); !available {
		t.Fatal("not offered before the bench")
	}
	m.SetBench(&transcoding.Bench{Chains: map[string]transcoding.ChainBench{
		"card": {Viewers4K: 4, Viewers1080: 4, HybridMeasured: true}}})
	if _, available := m.HybridState(); available {
		t.Fatal("offered where the bench saw none")
	}
	m.SetBench(&transcoding.Bench{Chains: map[string]transcoding.ChainBench{
		"card": {Viewers4K: 4, Viewers1080: 4, Hybrid4K: 1, HybridMeasured: true}}})
	if _, available := m.HybridState(); !available {
		t.Fatal("not offered where the bench saw one")
	}
}
