package ffmpeg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/transcoding"
)

// Pictures of written words, for the translation of subtitles (ADR 0069): the
// bottom of the film, where a line may be burned in, and the subtitle tracks
// that hold pictures rather than text.

const (
	// maxLettering bounds the pictures read from one film: twelve hours of them
	// at four a second.
	maxLettering = 12 * 3600 * 4
	timesName    = "times.txt"
	packetsName  = "packets.txt"
	// A picture no one ends stays this long, and a packet that says less than
	// the shortest says nothing.
	longestPicture  = 7000
	shortestPicture = 300
)

// BottomPictures reads the bottom share of the picture, in grey, perSecond times
// a second, each brought to width × height. It decodes the film, at low priority.
func (e Engine) BottomPictures(ctx context.Context, root, rel string, video, width, height, perSecond int, share float64, length time.Duration, add func(frame []byte)) error {
	s := strconv.FormatFloat(share, 'f', 4, 64)
	filter := fmt.Sprintf("fps=%d,crop=iw:trunc(ih*%s/2)*2:0:ih-oh,scale=%d:%d:flags=area,format=gray", perSecond, s, width, height)
	after := []string{"-map", "0:" + strconv.Itoa(video), "-an", "-sn", "-dn", "-vf", filter, "-threads", "2",
		"-frames:v", strconv.Itoa(maxLettering), "-f", "rawvideo", "pipe:1"}
	return e.grey(ctx, root, rel, "", after, width*height, length, func(_ int, frame []byte) { add(frame) })
}

// SubtitlePictures reads a track of pictures (PGS, VobSub), each brought to width
// × height in grey on black, then says when each one shows. A picture may be
// empty, or the same as the one before.
func (e Engine) SubtitlePictures(ctx context.Context, root, rel string, stream, width, height int, length time.Duration, add func(n int, frame []byte)) ([]transcoding.Cue, error) {
	dir, err := os.MkdirTemp("", "protoflix-lettering-")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", transcoding.ErrStart, err)
	}
	defer os.RemoveAll(dir)
	// The pictures go through the pipe without their times: a second output
	// writes these, frame by frame, from the same graph.
	graph := fmt.Sprintf("[0:%d]scale=%d:%d:flags=area,format=gray,split[a][b]", stream, width, height)
	after := []string{"-filter_complex", graph,
		"-map", "[a]", "-fps_mode", "passthrough", "-frames:v", strconv.Itoa(maxLettering), "-f", "rawvideo", "pipe:1",
		"-map", "[b]", "-fps_mode", "passthrough", "-enc_time_base", "1:1000", "-frames:v", strconv.Itoa(maxLettering), "-f", "framecrc", "-y", timesName,
		"-map", "0:" + strconv.Itoa(stream), "-c", "copy", "-f", "framecrc", "-y", packetsName}
	if err := e.grey(ctx, root, rel, dir, after, width*height, length, add); err != nil {
		return nil, err
	}
	frames, err := os.ReadFile(filepath.Join(dir, timesName))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", transcoding.ErrFailed, err)
	}
	packets, _ := os.ReadFile(filepath.Join(dir, packetsName)) // without it, the next picture ends each
	return shown(frameTimes(string(frames)), frameTimes(string(packets))), nil
}

// shown gives each picture its end: the next picture's time, or the one its own
// packet says, as a VobSub track has no empty picture where a line goes.
func shown(frames, packets []transcoding.Cue) []transcoding.Cue {
	lasts := map[int64]int64{}
	for _, p := range packets {
		lasts[p.StartMs] = max(lasts[p.StartMs], p.EndMs)
	}
	for i := range frames {
		f := &frames[i]
		// Two pictures of one time: what was there, then what replaces it.
		if i+1 < len(frames) && frames[i+1].StartMs == f.StartMs {
			f.EndMs = f.StartMs
			continue
		}
		end := f.StartMs + longestPicture
		if said := lasts[f.StartMs]; said-f.StartMs >= shortestPicture {
			end = min(end, said)
		}
		for _, next := range frames[i+1:] {
			if next.StartMs > f.StartMs {
				end = min(end, next.StartMs)
				break
			}
		}
		f.EndMs = end
	}
	return frames
}

// frameTimes reads the times of a framecrc output, in milliseconds.
func frameTimes(text string) []transcoding.Cue {
	num, den := int64(1), int64(1000)
	var out []transcoding.Cue
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if tb, ok := strings.CutPrefix(line, "#tb 0: "); ok {
			a, b, _ := strings.Cut(tb, "/")
			n, err1 := strconv.ParseInt(a, 10, 64)
			d, err2 := strconv.ParseInt(b, 10, 64)
			if err1 == nil && err2 == nil && n > 0 && d > 0 {
				num, den = n, d
			}
			continue
		}
		f := strings.Split(line, ",")
		if strings.HasPrefix(line, "#") || len(f) < 4 {
			continue
		}
		pts, err := strconv.ParseInt(strings.TrimSpace(f[2]), 10, 64)
		if err != nil {
			continue
		}
		lasts, _ := strconv.ParseInt(strings.TrimSpace(f[3]), 10, 64)
		out = append(out, transcoding.Cue{StartMs: pts * 1000 * num / den, EndMs: (pts + max(lasts, 0)) * 1000 * num / den})
	}
	return out
}

// grey runs the engine and hands over each picture of size bytes; the slice is
// used again for the next one.
func (e Engine) grey(ctx context.Context, root, rel, dir string, after []string, size int, length time.Duration, add func(n int, frame []byte)) error {
	if e.Path == "" {
		return transcoding.ErrStart
	}
	// Decoding a film whole: slower than real time on no machine that plays it.
	limit := engineDeadline(max(length, time.Hour) * 2)
	run, cancel := yield.Timeout(ctx, limit, yield.Held(ctx))
	defer cancel()
	before := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-max_alloc", maxPreviewAlloc, "-threads", "2"}
	cmd, closeInput, err := command(run, e.Path, transcoding.Spec{Root: root, RelPath: rel}, before, after)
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
	out, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("%w: %v", transcoding.ErrStart, err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: %v", transcoding.ErrStart, err)
	}
	lowerPriority(cmd)
	defer giveWay(ctx, cmd)()
	frame := make([]byte, size)
	for n := 0; ; n++ {
		if _, err = io.ReadFull(out, frame); err != nil {
			break
		}
		add(n, frame)
	}
	if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		cancel()
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if run.Err() != nil {
			return fmt.Errorf("%w: engine still running after %s", transcoding.ErrFailed, limit)
		}
		return failure(err, cmd, &stderr, false)
	}
	return nil
}
