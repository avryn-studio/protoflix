package ffmpeg

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/transcoding"
)

// maxSubtitleBytes bounds one track: real ones are far smaller, a crafted
// file must not fill the cache. Past it, the end of the track is lost.
const maxSubtitleBytes = "33554432"

var (
	_ transcoding.SubtitleExtractor      = Engine{}
	_ transcoding.SubtitleGroupExtractor = Engine{}
)

// subtitleArgs: one text track, as WebVTT, flushed cue by cue so that a
// growing file can be served while the whole file is being read.
func subtitleArgs(stream int, name string) []string {
	return []string{"-map", "0:" + strconv.Itoa(stream), "-c:s", "webvtt", "-map_metadata", "-1", "-map_chapters", "-1",
		"-flush_packets", "1", "-fs", maxSubtitleBytes, "-y", "-f", "webvtt", name}
}

// ExtractSubtitle writes a text track as WebVTT in dir. Same confinement as
// a conversion: the file is opened by the server, the output name is fixed.
func (e Engine) ExtractSubtitle(ctx context.Context, src transcoding.SubtitleSource, dir, name string) error {
	if e.Path == "" {
		return transcoding.ErrStart
	}
	return e.extract(ctx, src, dir, subtitleArgs(src.Stream, name))
}

// ExtractSubtitles writes several text tracks of one file in one read of it,
// each as its own WebVTT output (PLAN-V2.md, A-2).
func (e Engine) ExtractSubtitles(ctx context.Context, src transcoding.SubtitleSource, streams []int, dir string, names []string) error {
	if e.Path == "" || len(streams) == 0 || len(streams) != len(names) {
		return transcoding.ErrStart
	}
	var after []string
	for i, st := range streams {
		after = append(after, subtitleArgs(st, names[i])...)
	}
	return e.extract(ctx, src, dir, after)
}

func (e Engine) extract(ctx context.Context, src transcoding.SubtitleSource, dir string, after []string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	before := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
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
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return failure(err, cmd, &stderr, false)
	}
	return nil
}

// firstFrame is the media time where a copied video really starts after a
// seek: the decoding time of the keyframe at or before the target, up to a
// whole GOP earlier (a little before its display time when there are B-frames).
// The output's zero is there: the client maps its player's time with it
// (timeline_offset_ms), and the audio is cut to it. ok is false when the
// probe failed.
func (e Engine) firstFrame(ctx context.Context, spec transcoding.Spec) (at time.Duration, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	before := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-ss", strconv.FormatFloat(spec.Seek.Seconds(), 'f', 3, 64), "-copyts"}
	after := []string{"-map", "0:" + strconv.Itoa(spec.VideoIndex), "-c", "copy", "-frames:v", "1", "-f", "framecrc", "-"}
	cmd, closeInput, err := command(ctx, e.Path, spec, before, after)
	if err != nil {
		return 0, false
	}
	defer closeInput()
	cmd.Env = environment()
	cmd.WaitDelay = stopGrace
	setProcessOptions(cmd)
	out, err := cmd.Output()
	if err != nil {
		return 0, false
	}
	at, ok = parseFramecrc(out)
	if !ok || at > spec.Seek || at < 0 {
		return 0, false
	}
	return at, true
}

// parseFramecrc reads the decoding time of the first packet: "#tb 0: 1/1000",
// then "0, 30000, 30083, 42, 1234, 0xabc" (stream, dts, pts, ...).
func parseFramecrc(b []byte) (time.Duration, bool) {
	var num, den int64
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if rest, ok := strings.CutPrefix(line, "#tb 0: "); ok {
			n, d, ok := strings.Cut(strings.TrimSpace(rest), "/")
			if !ok {
				return 0, false
			}
			var err1, err2 error
			num, err1 = strconv.ParseInt(n, 10, 64)
			den, err2 = strconv.ParseInt(d, 10, 64)
			if err1 != nil || err2 != nil || num <= 0 || den <= 0 {
				return 0, false
			}
			continue
		}
		if line == "" || line[0] == '#' {
			continue
		}
		fields := strings.Split(line, ",")
		if len(fields) < 3 || den == 0 {
			return 0, false
		}
		dts, err := strconv.ParseInt(strings.TrimSpace(fields[1]), 10, 64)
		if err != nil {
			return 0, false
		}
		return time.Duration(float64(dts) * float64(num) / float64(den) * float64(time.Second)), true
	}
	return 0, false
}
