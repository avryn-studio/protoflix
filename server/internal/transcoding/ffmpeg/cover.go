package ffmpeg

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strconv"

	"protoflix/server/internal/transcoding"
)

// maxCover bounds a picture held inside an audio file.
const maxCover = 16 << 20

// ExtractCover copies the picture attached to a file, as it is.
func (e Engine) ExtractCover(ctx context.Context, root, rel string, stream int) ([]byte, error) {
	if e.Path == "" {
		return nil, transcoding.ErrStart
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	before := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	after := []string{"-map", "0:" + strconv.Itoa(stream), "-an", "-sn", "-dn", "-c", "copy", "-frames:v", "1", "-f", "image2pipe", "-"}
	cmd, closeInput, err := command(ctx, e.Path, transcoding.Spec{Root: root, RelPath: rel}, before, after)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", transcoding.ErrUnreadable, err)
	}
	defer closeInput()
	cmd.Env = environment()
	cmd.WaitDelay = stopGrace
	setProcessOptions(cmd)
	var out limited
	out.left = maxCover + 1
	var stderr tail
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: %v", transcoding.ErrStart, err)
	}
	lowerPriority(cmd)
	if err := cmd.Wait(); err != nil {
		return nil, failure(err, cmd, &stderr, true)
	}
	if out.left <= 0 {
		return nil, fmt.Errorf("%w: picture too large", transcoding.ErrUnreadable)
	}
	return out.Bytes(), nil
}

// limited keeps the start of what it receives and swallows the rest.
type limited struct {
	bytes.Buffer
	left int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.left <= 0 {
		return 0, io.ErrShortWrite // ffmpeg stops
	}
	n := min(len(p), l.left)
	l.left -= n
	if _, err := l.Buffer.Write(p[:n]); err != nil {
		return 0, err
	}
	if n < len(p) {
		return n, io.ErrShortWrite
	}
	return n, nil
}
