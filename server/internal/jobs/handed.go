package jobs

import (
	"sync"

	"protoflix/server/internal/platform/id"
)

// Handed remembers what a coordinator handed to each job run elsewhere (ADR
// 0020): a remote worker may report only on those, with what the coordinator
// saw of them. It lives in memory: a restarted coordinator has forgotten, and
// the worker's next attempt asks again.
type Handed[K comparable, V any] struct {
	mu sync.Mutex
	m  map[id.ID]map[K]V
}

// Give records v under k for the job.
func (h *Handed[K, V]) Give(job id.ID, k K, v V) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.m == nil {
		h.m = map[id.ID]map[K]V{}
	}
	got := h.m[job]
	if got == nil {
		got = map[K]V{}
		h.m[job] = got
	}
	got[k] = v
}

// Get returns what the job was given under k.
func (h *Handed[K, V]) Get(job id.ID, k K) (V, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	v, ok := h.m[job][k]
	return v, ok
}

// Take returns what the job was given under k and forgets it: a result is
// reported once.
func (h *Handed[K, V]) Take(job id.ID, k K) (V, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	v, ok := h.m[job][k]
	if ok {
		delete(h.m[job], k)
	}
	return v, ok
}

// Forget drops what the job was given, once it ended.
func (h *Handed[K, V]) Forget(job id.ID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.m, job)
}
