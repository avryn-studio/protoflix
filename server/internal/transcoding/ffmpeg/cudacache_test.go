package ffmpeg

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// A run on the card gets its own copy of the filled cache, and the variable
// that points the driver to it; nothing before the cache is filled.
func TestEachRunGetsItsOwnCUDACache(t *testing.T) {
	defer cudaCache.Store(cudaCache.Load())
	cudaCache.Store(nil)
	run := t.TempDir()
	if env := seedCUDACache(run); env != nil {
		t.Fatalf("no cache yet, got %v", env)
	}
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "4", "e"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"index": "idx", filepath.Join("4", "e", "kernel"): "sass"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cudaCache.Store(&src)
	env := seedCUDACache(run)
	dst := filepath.Join(run, ".nv", "ComputeCache")
	if len(env) != 1 || env[0] != "CUDA_CACHE_PATH="+dst {
		t.Fatalf("env %v", env)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "4", "e", "kernel")); err != nil || string(b) != "sass" {
		t.Fatalf("copy: %q %v", b, err)
	}
	// The run's copy is its own: writing it leaves the filled cache as it was.
	if err := os.WriteFile(filepath.Join(dst, "index"), []byte("hostile"), 0o666); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(src, "index")); string(b) != "idx" {
		t.Fatalf("filled cache changed: %q", b)
	}
}

// Two servers of one program: the one that stops does not wait for the cache
// the other is filling.
func TestStoppingDoesNotWaitForTheCUDACache(t *testing.T) {
	filled, first := cudaFilled, false
	cudaWarmed.Do(func() { first = true })
	if !first {
		t.Skip("the cache was filled by another test")
	}
	cudaFilled = make(chan struct{}) // being filled, for ever
	defer func() { cudaFilled = filled; cudaWarmed = sync.Once{} }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() { Engine{}.fillCUDACache(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting")
	}
}
