package main

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// YTM_SOLVE_PARALLEL names videos, comma-separated, asked at once with no
// prepared player: what the radio or a queue does when YouTube changes its
// player. Run it with the memory watched, as in « Mémoire du module ».
func TestSolverLiveParallel(t *testing.T) {
	ids := os.Getenv("YTM_SOLVE_PARALLEL")
	if ids == "" {
		t.Skip("YTM_SOLVE_PARALLEL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	c := newClient(t.TempDir())
	serverNet(t, c)
	start := time.Now()
	var wg sync.WaitGroup
	for _, id := range strings.Split(ids, ",") {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.audio(ctx, id); err != nil {
				t.Errorf("%s: %v", id, err)
				return
			}
			t.Logf("%s solved after %v", id, time.Since(start).Round(time.Millisecond))
		}()
	}
	wg.Wait()
}
