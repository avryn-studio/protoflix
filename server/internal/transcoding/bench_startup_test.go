package transcoding

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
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

// The detection may take some 40 s: a run that copies the picture starts
// without it, one that encodes waits.
func TestACopyStartsBeforeTheDetection(t *testing.T) {
	e := &slowDetection{paceEngine: paceEngine{speeds: map[int]float64{0: 20, 360: 20}}, found: make(chan struct{})}
	m, err := NewManager(e, Options{Dir: filepath.Join(t.TempDir(), "t"), Free: func(string) (int64, bool) { return 1 << 40, true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	var once sync.Once
	found := func() { once.Do(func() { close(e.found) }) }
	t.Cleanup(found) // before Shutdown, which waits for it
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.Start(ctx, id.New(), Spec{}); err != nil {
		t.Fatalf("copy: %v", err)
	}
	if m.Detected() {
		t.Fatal("detection over already")
	}
	short, stop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer stop()
	if err := m.Start(short, id.New(), Spec{Encode: &VideoEncode{Width: 640, Height: 360}}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("an encode did not wait: %v", err)
	}
	found()
	if err := m.Start(ctx, id.New(), Spec{Encode: &VideoEncode{Width: 640, Height: 360}}); err != nil {
		t.Fatalf("encode, once detected: %v", err)
	}
}
