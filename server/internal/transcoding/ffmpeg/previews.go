package ffmpeg

import (
	"context"
	"fmt"
	"strconv"

	"protoflix/server/internal/transcoding"
)

// toneMapChain brings HDR frames to ordinary screens; needs zscale, which not
// every FFmpeg has.
//
// Colours outside BT.709 come out of tonemap below 0 or above 1. Taken in 16
// bits, they are held to the gamut's edge before the last zscale: FFmpeg 7.1
// (Debian 13, zimg 3.0.5) turned them into nonsense, a saturated blue into
// black, where later versions clip them. About 15 % slower.
const toneMapChain = "zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=hable:desat=0,format=gbrp16le,zscale=t=bt709:m=bt709:r=tv,format=yuv420p"

// GeneratePreviews reads the keyframes of a file only, at low priority, and
// writes sheets of small images. It costs a fraction of decoding the film.
const (
	maxPreviewSheets = 500
	// maxPreviewAlloc is one allocation, far above a frame of 8K in 10 bits.
	maxPreviewAlloc = "2147483648"
)

func (e Engine) GeneratePreviews(ctx context.Context, src transcoding.PreviewSource, l transcoding.PreviewLayout, dir string) error {
	if e.Path == "" {
		return transcoding.ErrStart
	}
	err := e.previews(ctx, src, l, dir, src.ToneMap)
	if err != nil && src.ToneMap && ctx.Err() == nil {
		// Without the filters, previews with pale colours beat none.
		return e.previews(ctx, src, l, dir, false)
	}
	return err
}

func (e Engine) previews(ctx context.Context, src transcoding.PreviewSource, l transcoding.PreviewLayout, dir string, toneMap bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	chain := ""
	if toneMap {
		chain = toneMapChain + ","
	}
	filter := fmt.Sprintf("fps=1000/%d,%sscale=%d:%d,tile=%dx%d", l.IntervalMs, chain, l.TileWidth, l.TileHeight, l.Columns, l.Rows)
	before := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-max_alloc", maxPreviewAlloc, "-threads", "2", "-skip_frame", "nokey"}
	// A hostile file can stretch its timeline without limit: the sheets are
	// bounded by what its duration needs, and that by a ceiling.
	sheets := min((l.Frames+l.Columns*l.Rows-1)/(l.Columns*l.Rows)+1, maxPreviewSheets)
	if l.Frames <= 0 {
		sheets = maxPreviewSheets
	}
	after := []string{"-map", "0:" + strconv.Itoa(src.VideoIndex), "-an", "-sn", "-dn", "-vf", filter, "-threads", "2",
		"-fps_mode", "vfr", "-q:v", "6", "-frames:v", strconv.Itoa(sheets), "-f", "image2", "sheet%03d.jpg"}
	cmd, closeInput, err := command(ctx, e.Path, transcoding.Spec{Root: src.Root, RelPath: src.RelPath}, before, after)
	if err != nil {
		return fmt.Errorf("%w: %v", transcoding.ErrUnreadable, err)
	}
	defer closeInput()
	cmd.Dir = dir
	cmd.Env = environment()
	cmd.WaitDelay = stopGrace
	setProcessOptions(cmd)
	var stderr tail
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: %v", transcoding.ErrStart, err)
	}
	lowerPriority(cmd)
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return failure(err, cmd, &stderr, false)
	}
	return nil
}
