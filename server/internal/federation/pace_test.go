package federation

import (
	"net/http/httptest"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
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
