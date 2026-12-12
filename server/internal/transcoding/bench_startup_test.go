package transcoding

import (
	"context"
	"path/filepath"
	"testing"
)

// slowDetection names its card only once told to, as the real detection does
// after several seconds.
type slowDetection struct {
	paceEngine
	found chan struct{}
}

func (e *slowDetection) Hardware(context.Context) Hardware {
	<-e.found
	return Hardware{Name: "card", MaxEncodes: 2, HybridDecode: true}
}

// At startup, the bench kept in the settings is given before the card is
// named: what it measured of the hybrid conversions holds all the same.
func TestABenchGivenBeforeTheDetectionHolds(t *testing.T) {
	e := &slowDetection{found: make(chan struct{})}
	m, err := NewManager(e, Options{Dir: filepath.Join(t.TempDir(), "t"), Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	m.SetBench(&Bench{Chains: map[string]ChainBench{"card": {HybridMeasured: true, Hybrid4K: 0}}})
	close(e.found)
	<-m.ready
	if n := m.hybridCap(); n != 0 {
		t.Fatalf("%d hybrid ones allowed, the bench saw none hold", n)
	}
}
