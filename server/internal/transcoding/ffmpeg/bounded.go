package ffmpeg

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"protoflix/server/internal/transcoding"
)

// engineDeadline bounds an engine that reads length of a file, decoding it at
// most (fingerprints, recaps): two minutes and as long again, slower than real
// time on any machine. A crafted file that keeps it busy is not followed for
// the 12 hours of its job (audit V1, zone 12.2).
func engineDeadline(length time.Duration) time.Duration { return 2*time.Minute + length }

// cappedOutput keeps what an engine writes on its standard output, up to max
// bytes. Past it, the write fails: the pipe closes and the engine stops, so a
// crafted file cannot make the server hold an output without end. The buffer
// is not embedded: its ReadFrom would let io.Copy (os/exec) go past Write.
type cappedOutput struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (o *cappedOutput) Write(p []byte) (int, error) {
	if o.buf.Len()+len(p) > o.max {
		o.over = true
		return 0, fmt.Errorf("engine output past %d bytes", o.max)
	}
	return o.buf.Write(p)
}

func (o *cappedOutput) Bytes() []byte  { return o.buf.Bytes() }
func (o *cappedOutput) String() string { return o.buf.String() }

// exceeded says why an engine stopped when it was not its own doing: its
// deadline (run) passed, or its output was too long. Neither is a cancellation:
// the caller goes on with the next file.
func (o *cappedOutput) exceeded(run context.Context, limit time.Duration) error {
	switch {
	case o.over:
		return fmt.Errorf("%w: engine output past %d bytes", transcoding.ErrFailed, o.max)
	case run.Err() != nil:
		return fmt.Errorf("%w: engine still running after %s", transcoding.ErrFailed, limit)
	}
	return nil
}
