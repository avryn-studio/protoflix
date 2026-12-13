package ffmpeg

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/transcoding"
)

// maxCueBytes bounds the subtitles read for a recap: a few minutes of them are
// some kilobytes.
const maxCueBytes = 4 << 20

// SubtitleCues reads the subtitles of the start of a text track, at low priority.
func (e Engine) SubtitleCues(ctx context.Context, root, rel string, stream int, length time.Duration) ([]transcoding.Cue, error) {
	if e.Path == "" {
		return nil, transcoding.ErrStart
	}
	limit := engineDeadline(length)
	run, cancel := yield.Timeout(ctx, limit, yield.Held(ctx))
	defer cancel()
	before := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	after := []string{"-t", strconv.FormatFloat(length.Seconds(), 'f', 3, 64), "-map", "0:" + strconv.Itoa(stream), "-vn", "-an", "-dn", "-f", "srt", "pipe:1"}
	cmd, closeInput, err := command(run, e.Path, transcoding.Spec{Root: root, RelPath: rel}, before, after)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", transcoding.ErrUnreadable, err)
	}
	defer closeInput()
	cmd.Env = environment()
	cmd.WaitDelay = stopGrace
	setProcessOptions(cmd)
	out := cappedOutput{max: maxCueBytes}
	var stderr tail
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: %v", transcoding.ErrStart, err)
	}
	lowerPriority(cmd)
	defer giveWay(ctx, cmd)()
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err := out.exceeded(run, limit); err != nil {
			return nil, err
		}
		return nil, failure(err, cmd, &stderr, false)
	}
	return parseSRT(out.String()), nil
}

var srtTimes = regexp.MustCompile(`^(\d+):(\d\d):(\d\d)[,.](\d{1,3})\s*-->\s*(\d+):(\d\d):(\d\d)[,.](\d{1,3})`)

// parseSRT reads what FFmpeg writes as SubRip. A block it cannot read is skipped.
func parseSRT(text string) []transcoding.Cue {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var cues []transcoding.Cue
	for _, block := range strings.Split(text, "\n\n") {
		lines := strings.Split(strings.Trim(block, "\n"), "\n")
		for i, l := range lines {
			m := srtTimes.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			cues = append(cues, transcoding.Cue{StartMs: srtMs(m[1:5]), EndMs: srtMs(m[5:9]), Text: strings.Join(lines[i+1:], "\n")})
			break
		}
	}
	return cues
}

func srtMs(p []string) int64 {
	h, _ := strconv.ParseInt(p[0], 10, 64)
	m, _ := strconv.ParseInt(p[1], 10, 64)
	s, _ := strconv.ParseInt(p[2], 10, 64)
	ms, _ := strconv.ParseInt((p[3] + "00")[:3], 10, 64)
	return (h*3600+m*60+s)*1000 + ms
}
