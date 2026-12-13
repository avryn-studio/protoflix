package federation

import (
	"net/http/httptest"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/yield"
)

// Two streams of one link share its cap: together they do not go faster.
func TestPaceSharedByALink(t *testing.T) {
	var ps pacers
	l := Link{ID: id.New(), MaxMbps: 8} // 1 MB/s
	done := make(chan struct{})
	start := time.Now()
	finished := make(chan struct{}, 2)
	for range 2 {
		go func() {
			w := pacedWriter{ResponseWriter: httptest.NewRecorder(), p: ps.get(l), done: done}
			_, _ = w.Write(make([]byte, 300_000))
			finished <- struct{}{}
		}()
	}
	<-finished
	<-finished
	// 600 kB at 1 MB/s, less the 250 ms burst: about 350 ms.
	if d := time.Since(start); d < 280*time.Millisecond || d > 2*time.Second {
		t.Fatalf("600 kB at 1 MB/s took %v", d)
	}
	if ps.get(Link{ID: l.ID}) != nil {
		t.Fatal("a link without a cap is not paced")
	}
}

// ADR 0068: a copy a linked server asks for leaves the line to what is watched
// from outside, and goes at full speed again when that stops.
func TestACopySentGivesWay(t *testing.T) {
	pace := yield.New(yield.Options{})
	film := id.New()
	pace.Begin(yield.Watch{ID: film, Remote: true})
	go func() {
		time.Sleep(400 * time.Millisecond)
		pace.End(film)
	}()
	start := time.Now()
	w := giveWay{ResponseWriter: httptest.NewRecorder(), lane: pace.Up(), ctx: t.Context()}
	if n, err := w.Write(make([]byte, 8<<20)); n != 8<<20 || err != nil {
		t.Fatalf("%d %v", n, err)
	}
	// 8 MiB at the 256 KiB/s of a start would take half a minute.
	if d := time.Since(start); d < 350*time.Millisecond || d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}
