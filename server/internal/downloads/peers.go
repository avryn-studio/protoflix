package downloads

import (
	"sync"

	"protoflix/server/internal/platform/id"
)

// livePeers: how many peers each torrent being fetched has now, as its module
// or the debrid service last said. It lives as long as the fetch, not in the store: a count from
// before a restart would say nothing true.
type livePeers struct {
	mu sync.Mutex
	by map[id.ID]int
}

func (l *livePeers) set(did id.ID, n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.by == nil {
		l.by = map[id.ID]int{}
	}
	l.by[did] = max(n, 0)
}

func (l *livePeers) forget(did id.ID) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.by, did)
}

// of: the count while d arrives, nil otherwise (or for what has no peers).
func (l *livePeers) of(d Download) *int {
	if d.State != Downloading && d.State != Caching {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	n, ok := l.by[d.ID]
	if !ok {
		return nil
	}
	return &n
}
