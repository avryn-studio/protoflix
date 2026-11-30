package downloads

import "os"

// streamWriter writes a download in order without letting its pages pile up
// in memory. Everything written goes through the page cache, which counts
// against the server's memory limit (MemoryHigh, 700 Mio on the Pixel). A
// 37 Go film filled it with its own cache (596 Mio of the 700), and the kernel
// then made the server sleep, two seconds in every four: a download that
// stops and starts. Dropping that file's cache from outside made the rate
// steady at once (34 quarter-seconds in 80 under 10 Mo/s before, 2 after;
// 2026-11-11). So every chunk is handed to the disk as soon as it is whole,
// and the one before, sent by then, is waited for and dropped from the
// cache: some 64 Mio at most, and a steady rate, slowed by the disk if it is
// slower than the network rather than stopped.
type streamWriter struct {
	f     *os.File
	off   int64 // where the next byte goes
	start int64 // start of the chunk being filled
	prev  int64 // start of the chunk handed to the disk last; -1: none
}

// streamChunk: what is handed to the disk at a time.
const streamChunk = 32 << 20

// newStreamWriter writes to f, whose next byte is at off.
func newStreamWriter(f *os.File, off int64) *streamWriter {
	return &streamWriter{f: f, off: off, start: off, prev: -1}
}

func (w *streamWriter) Write(p []byte) (int, error) {
	n, err := w.f.Write(p)
	w.off += int64(n)
	for w.off-w.start >= streamChunk {
		w.prev = writeBack(w.f, w.start, streamChunk, w.prev)
		w.start += streamChunk
	}
	return n, err
}
