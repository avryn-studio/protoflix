package ffmpeg

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
)

// A file still downloading (ADR 0048) reaches FFmpeg through a pipe the
// server fills from it: FFmpeg's own file reading stops at the end of what is
// there, and its "follow" never stops at all. The pipe ends exactly when the
// download has, at the file's whole size or once it is said to be over.

const (
	followChunk = 1 << 20
	// followWait: how long the follower sleeps at the end of what has arrived.
	followWait = 100 * time.Millisecond
	// followAsk: how often, waiting there, it asks whether the download is over.
	followAsk = time.Second
)

// followInput opens the confined file and returns the read end of a pipe
// that carries it from its start as it grows.
func followInput(ctx context.Context, spec transcoding.Spec) (*os.File, func(), error) {
	if spec.Remote != nil {
		return remoteInput(ctx, spec)
	}
	root, err := storage.OpenRoot(spec.Root)
	if err != nil {
		return nil, nil, err
	}
	f, err := root.Open(spec.RelPath)
	root.Close()
	if err != nil {
		return nil, nil, err
	}
	// What has been passed on leaves the cache: read in this server's memory
	// limit, a film's pages would fill it and get the server held back, as
	// they did the downloads (downloads/stream.go).
	var src io.Reader = &forgetting{f: f}
	fl := *spec.Follow
	if fl.From > fl.Head {
		// A Matroska file: its head, then the cluster before the position
		// (splice), instead of everything before it.
		if _, err := f.Seek(fl.From, io.SeekStart); err != nil {
			f.Close()
			return nil, nil, err
		}
		src = &spliced{head: io.NewSectionReader(f, 0, fl.Head), rest: &forgetting{f: f, off: fl.From, mark: fl.From}}
		fl.Total = fl.Head + fl.Total - fl.From
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	go func() {
		defer f.Close()
		defer pw.Close() // FFmpeg reads the end of the file
		// ctx is the run's: a stop ends the copy; FFmpeg gone, the write fails.
		_ = follow(ctx, src, pw, fl)
	}()
	// The child has its own copy of the read end: the server's is closed
	// once FFmpeg has started.
	return pr, func() { pr.Close() }, nil
}

// follow copies src to dst as it grows, until total bytes or, at the end of
// what is there, the download says it is over; or until ctx ends.
func follow(ctx context.Context, src io.Reader, dst io.Writer, fl transcoding.Follow) error {
	buf := make([]byte, followChunk)
	var done int64
	var asked time.Time
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return werr // FFmpeg has gone
			}
			done += int64(n)
			if fl.Total > 0 && done >= fl.Total {
				return nil
			}
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		// The end of what has arrived: over, or more to come.
		if fl.Over != nil && time.Since(asked) >= followAsk {
			asked = time.Now()
			if fl.Over() {
				// Whatever was written between the last read and the answer.
				_, cerr := io.Copy(dst, src)
				return cerr
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(followWait):
		}
	}
}

// forgetting reads a file and drops from the cache what it has read, a
// chunk behind.
type forgetting struct {
	f         *os.File
	off, mark int64
}

func (r *forgetting) Read(p []byte) (int, error) {
	n, err := r.f.Read(p)
	r.off += int64(n)
	if r.off-r.mark >= 32<<20 {
		dropCache(r.f, r.mark, r.off-r.mark)
		r.mark = r.off
	}
	return n, err
}

// spliced reads head to its end, then rest for good: rest is a file still
// growing, whose end is only for now (io.MultiReader would drop it there).
type spliced struct {
	head io.Reader
	rest io.Reader
}

func (r *spliced) Read(p []byte) (int, error) {
	if r.head != nil {
		n, err := r.head.Read(p)
		if errors.Is(err, io.EOF) {
			r.head, err = nil, nil
		}
		if n > 0 || err != nil {
			return n, err
		}
	}
	return r.rest.Read(p)
}

// splice finds, for a seek into a Matroska file still arriving, where its
// head ends and the cluster to go on from (fl.Head, fl.From, fl.At). Not
// Matroska, or nothing found: left as they are, FFmpeg reads from the start.
func splice(spec transcoding.Spec, fl *transcoding.Follow) {
	if spec.Remote != nil {
		spliceRemote(spec, fl)
		return
	}
	root, err := storage.OpenRoot(spec.Root)
	if err != nil {
		return
	}
	defer root.Close()
	f, err := root.Open(spec.RelPath)
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return
	}
	head, from, ok := mkvSplice(f, st.Size(), spec.Seek)
	if !ok || from <= head {
		return
	}
	_, scale, _ := mkvHead(f, st.Size())
	if _, at, ok := nextCluster(f, from, st.Size(), scale); ok && at <= spec.Seek {
		fl.Head, fl.From, fl.At = head, from, at
	}
}
