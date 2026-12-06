package identity

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
)

// A burst of sign-ins waits in a bounded queue: past it, requests are turned away at once as
// "too many attempts", instead of each holding a goroutine and a connection (audit V1, 2.9).
func TestHashQueueIsBounded(t *testing.T) {
	h := NewHasher(Argon2Params{MemoryKiB: 8, Iterations: 1, Parallelism: 1}, 1)
	h.slots <- struct{}{} // the only slot is busy
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(context.Background())
	for i := 0; i < waitPerSlot; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = h.Hash(ctx, "x") }()
	}
	for h.waiting.Load() < waitPerSlot {
		runtime.Gosched()
	}
	_, err := h.Hash(context.Background(), "x")
	var e *Error
	if !errors.As(err, &e) || e.Code != ErrRateLimited.Code || e.RetryAfter == 0 {
		t.Fatalf("a request past the queue: %v, want rate_limited with a delay", err)
	}
	cancel()
	wg.Wait()
	<-h.slots
	if _, err := h.Hash(context.Background(), "x"); err != nil {
		t.Fatalf("once the queue is empty: %v", err)
	}
}
