package ffmpeg

import (
	"context"
	"io"
	"os"
	"sync"
	"time"

	"protoflix/server/internal/transcoding"
)

// A file another server holds (ADR 0050, conversion where it is received)
// reaches FFmpeg as a file still downloading does: through a pipe the server
// fills, here from ranges read over there. FFmpeg keeps its confinement, no
// network at all: the file is read by the server. A seek into Matroska is
// the server's too (splice.go), read by blocks over there; the caller offers
// only Matroska for that reason, which a pipe can enter at any cluster.

// remoteInput returns the read end of a pipe that carries spec.Remote from
// its start, or from its head then the cluster of spec.Follow.
func remoteInput(ctx context.Context, spec transcoding.Spec) (*os.File, func(), error) {
	src, err := spec.Remote.Open(ctx)
	if err != nil {
		return nil, nil, err
	}
	var in io.Reader = src
	var head io.ReadSeekCloser
	fl := *spec.Follow
	if fl.From > fl.Head {
		if head, err = spec.Remote.Open(ctx); err != nil {
			src.Close()
			return nil, nil, err
		}
		if _, err := src.Seek(fl.From, io.SeekStart); err != nil {
			src.Close()
			head.Close()
			return nil, nil, err
		}
		in = &spliced{head: io.LimitReader(head, fl.Head), rest: src}
		fl.Total = fl.Head + fl.Total - fl.From
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		src.Close()
		if head != nil {
			head.Close()
		}
		return nil, nil, err
	}
	go func() {
		defer src.Close()
		if head != nil {
			defer head.Close()
		}
		defer pw.Close()
		_ = follow(ctx, in, pw, fl)
	}()
	return pr, func() { pr.Close() }, nil
}

// spliceRemote: splice, on a file read over there.
func spliceRemote(spec transcoding.Spec, fl *transcoding.Follow) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	f, err := spec.Remote.Open(ctx)
	if err != nil {
		return
	}
	defer f.Close()
	r := &blocks{f: f, size: spec.Remote.Size, got: map[int64][]byte{}}
	size := spec.Remote.Size
	head, from, ok := mkvSplice(r, size, spec.Seek)
	if !ok || from <= head {
		return
	}
	_, scale, _ := mkvHead(r, size)
	if _, at, ok := nextCluster(r, from, size, scale); ok && at <= spec.Seek {
		fl.Head, fl.From, fl.At = head, from, at
	}
}

// blocks reads a file over there by blocks, and keeps the last ones: finding
// a cluster reads small pieces, close to each other.
type blocks struct {
	mu    sync.Mutex
	f     io.ReadSeeker
	size  int64
	got   map[int64][]byte
	order []int64
}

const (
	blockSize  = 256 << 10
	blocksKept = 64
)

func (b *blocks) ReadAt(p []byte, off int64) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for n < len(p) {
		at := off + int64(n)
		if at >= b.size {
			return n, io.EOF
		}
		start := at - at%blockSize
		blk, ok := b.got[start]
		if !ok {
			blk = make([]byte, min(blockSize, b.size-start))
			if _, err := b.f.Seek(start, io.SeekStart); err != nil {
				return n, err
			}
			if _, err := io.ReadFull(b.f, blk); err != nil {
				return n, err
			}
			b.got[start] = blk
			b.order = append(b.order, start)
			if len(b.order) > blocksKept {
				delete(b.got, b.order[0])
				b.order = b.order[1:]
			}
		}
		n += copy(p[n:], blk[at-start:])
	}
	return n, nil
}
