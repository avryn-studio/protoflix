package ffmpeg

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"protoflix/server/internal/transcoding"
)

const (
	// maxThumbnail bounds a small copy of a picture.
	maxThumbnail = 8 << 20
	// thumbnailTime: a decoder that takes longer is on a hostile file.
	thumbnailTime = 30 * time.Second
)

// Thumbnail makes a small JPEG of a picture, the right way up, without any of
// its metadata. It never enlarges.
func (e Engine) Thumbnail(ctx context.Context, root, rel string, width int) ([]byte, error) {
	if e.Path == "" || width <= 0 {
		return nil, transcoding.ErrStart
	}
	ctx, cancel := context.WithTimeout(ctx, thumbnailTime)
	defer cancel()
	// The same bound on one allocation as the previews: a picture declaring a huge size fails to decode
	// instead of taking the machine's memory (audit V1, 3.6).
	before := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-max_alloc", maxPreviewAlloc, "-threads", "2"}
	filter := "scale='min(" + strconv.Itoa(width) + ",iw)':-2:flags=lanczos,format=yuvj420p"
	after := []string{"-map", "0:v:0", "-an", "-sn", "-dn", "-frames:v", "1", "-vf", filter, "-map_metadata", "-1", "-map_chapters", "-1",
		"-c:v", "mjpeg", "-q:v", "4", "-f", "image2pipe", "pipe:1"}
	cmd, closeInput, err := command(ctx, e.Path, transcoding.Spec{Root: root, RelPath: rel}, before, after)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", transcoding.ErrUnreadable, err)
	}
	defer closeInput()
	cmd.Env = environment()
	cmd.WaitDelay = stopGrace
	setProcessOptions(cmd)
	var out limited
	out.left = maxThumbnail + 1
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
		return nil, fmt.Errorf("%w: thumbnail too large", transcoding.ErrUnreadable)
	}
	return out.Bytes(), nil
}
