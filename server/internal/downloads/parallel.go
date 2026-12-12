package downloads

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// One connection to a debrid's server tops out near 50-60 Mo/s (measured on
// the Pixel, 2026-11-11): a file is fetched over several, block by block, by
// ranges. The blocks are handed on in order, so the file still grows from its
// start, as the early extraction of an archive and a film watched while it
// arrives (ADR 0048) both need. A server that will not give ranges keeps the
// one connection; one that refuses more connections (403, 429, 503) is
// then asked by one only, for the rest of the file.

const (
	// parallelBlock: what one request asks for.
	parallelBlock = 16 << 20
	// parallelAhead: blocks fetched ahead of the one being written, at most
	// (memory: this many blocks).
	parallelAhead = 8
	// parallelTries: attempts at one block before the download fails (and is
	// retried by its job, from what was written).
	parallelTries = 4
)

// rangedBody reads [from, total) of url over several connections, in order.
type rangedBody struct {
	s      *Service
	url    string
	from   int64
	total  int64
	blocks int
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	cond    *sync.Cond
	claimed int   // next block to fetch
	back    []int // claimed, then handed back by a worker that left
	next    int   // next block to hand on
	got     map[int][]byte
	failed  map[int]error
	workers int // allowed at once
	running int
	cur     []byte
	solo    bool // refused: one connection from now on
}

// rangedOrNot says whether the answer to a first request allows ranges, and
// what is left to fetch is worth more connections.
func rangedOrNot(resp *http.Response, have, total int64, conns int) bool {
	if conns < 2 || total-have < 4*parallelBlock {
		return false
	}
	if resp.StatusCode == http.StatusPartialContent {
		return true
	}
	return resp.StatusCode == http.StatusOK && strings.EqualFold(strings.TrimSpace(resp.Header.Get("Accept-Ranges")), "bytes")
}

func (s *Service) newRangedBody(ctx context.Context, url string, from, total int64, conns int) *rangedBody {
	ctx, cancel := context.WithCancel(ctx)
	b := &rangedBody{s: s, url: url, from: from, total: total, ctx: ctx, cancel: cancel,
		blocks: int((total - from + parallelBlock - 1) / parallelBlock), got: map[int][]byte{}, failed: map[int]error{}, workers: conns}
	b.cond = sync.NewCond(&b.mu)
	// Counted before any starts: a running worker reads it under the lock.
	b.running = conns
	for i := 0; i < conns; i++ {
		go b.work()
	}
	go func() { // a stop wakes whoever waits
		<-ctx.Done()
		b.mu.Lock()
		b.cond.Broadcast()
		b.mu.Unlock()
	}()
	return b
}

// work claims blocks and fetches them, while there are some within reach.
func (b *rangedBody) work() {
	for {
		i, ok := b.claim()
		if !ok {
			return
		}
		data, left, err := b.fetchBlock(i)
		if left {
			return
		}
		b.mu.Lock()
		if err != nil {
			b.failed[i] = err
		} else {
			b.got[i] = data
		}
		b.cond.Broadcast()
		b.mu.Unlock()
	}
}

// claim gives the next block to fetch, those handed back first. When there is
// none, or when fewer connections are allowed now, the worker has left: it is
// no longer counted once the lock is released, so that two never leave
// together where one had to stay.
func (b *rangedBody) claim() (int, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for {
		switch {
		case b.ctx.Err() != nil || b.running > b.workers || (b.claimed >= b.blocks && len(b.back) == 0):
			b.leave()
			return 0, false
		case len(b.back) > 0:
			i := slices.Min(b.back)
			b.back = slices.DeleteFunc(b.back, func(j int) bool { return j == i })
			return i, true
		case b.claimed < b.next+parallelAhead:
			b.claimed++
			return b.claimed - 1, true
		}
		b.cond.Wait()
	}
}

// leave takes the worker off the count. Under the lock.
func (b *rangedBody) leave() {
	b.running--
	b.cond.Broadcast()
}

// handBack leaves block i to the workers that stay, when there are more than
// allowed. Once true, the worker has left.
func (b *rangedBody) handBack(i int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.running <= b.workers {
		return false
	}
	b.back = append(b.back, i)
	b.leave()
	return true
}

// fetchBlock asks for block i, a few times. left: the server wants fewer
// connections, this worker gave its block back and is gone. Were it to try
// again beside the others, each would get the others refused, until one block
// had used up its tries and the whole download failed.
func (b *rangedBody) fetchBlock(i int) (data []byte, left bool, err error) {
	start := b.from + int64(i)*parallelBlock
	end := min(start+parallelBlock, b.total) - 1
	var last error
	for try := 0; try < parallelTries; try++ {
		if try > 0 {
			select {
			case <-b.ctx.Done():
				return nil, false, b.ctx.Err()
			case <-time.After(time.Duration(try) * time.Second):
			}
			if b.handBack(i) { // refused to another meanwhile
				return nil, true, nil
			}
		}
		data, refused, err := b.get(start, end)
		if err == nil {
			return data, false, nil
		}
		last = err
		if refused {
			// The server wants fewer connections: one from now on.
			b.mu.Lock()
			if !b.solo {
				b.solo, b.workers = true, 1
				b.s.log.Info("download: the server refused more connections, one only")
			}
			b.cond.Broadcast()
			b.mu.Unlock()
			if b.handBack(i) {
				return nil, true, nil
			}
		}
	}
	return nil, false, last
}

// get fetches start..end inclusive. refused: the server said too many.
func (b *rangedBody) get(start, end int64) ([]byte, bool, error) {
	req, err := http.NewRequest(http.MethodGet, b.url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Range", "bytes="+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(end, 10))
	resp, err := b.s.http.Do(b.ctx, req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusPartialContent:
	case http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return nil, true, fmt.Errorf("HTTP %d", resp.StatusCode)
	default:
		return nil, false, fmt.Errorf("HTTP %d for a range", resp.StatusCode)
	}
	if cr := resp.Header.Get("Content-Range"); !strings.HasPrefix(cr, "bytes "+strconv.FormatInt(start, 10)+"-") {
		return nil, false, fmt.Errorf("range %q for %d", cr, start)
	}
	data := make([]byte, end-start+1)
	if _, err := io.ReadFull(resp.Body, data); err != nil {
		return nil, false, err
	}
	return data, false, nil
}

// Read hands the blocks on in order.
func (b *rangedBody) Read(p []byte) (int, error) {
	if len(b.cur) == 0 {
		b.mu.Lock()
		for {
			if b.next >= b.blocks {
				b.mu.Unlock()
				return 0, io.EOF
			}
			if data, ok := b.got[b.next]; ok {
				delete(b.got, b.next)
				b.cur = data
				b.next++
				b.cond.Broadcast() // room for one more ahead
				break
			}
			if err, ok := b.failed[b.next]; ok {
				b.mu.Unlock()
				return 0, err
			}
			if err := b.ctx.Err(); err != nil {
				b.mu.Unlock()
				return 0, err
			}
			if b.running == 0 {
				b.mu.Unlock()
				return 0, errors.New("download: no connection left")
			}
			b.cond.Wait()
		}
		b.mu.Unlock()
	}
	n := copy(p, b.cur)
	b.cur = b.cur[n:]
	return n, nil
}

// Close stops the connections.
func (b *rangedBody) Close() error {
	b.cancel()
	return nil
}

// connections a download may open.
func (s *Service) connections() int {
	if s.o.Connections <= 0 {
		return 4
	}
	return s.o.Connections
}
