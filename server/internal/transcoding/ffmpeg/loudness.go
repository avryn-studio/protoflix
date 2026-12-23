package ffmpeg

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/transcoding"
)

// loudnessTime: a song is decoded at tens of times its speed, even on the
// Pixel; a file that takes longer is a long mix or a hostile one.
const loudnessTime = 5 * time.Minute

// Loudness is what EBU R128 says of a file's first audio stream.
type Loudness struct {
	LUFS   *float64 // integrated loudness; nil for silence
	PeakDB *float64 // true peak, dBFS
}

// Loudness measures a file's first audio stream (ebur128, true peak), at low
// priority and on two threads: for the gain of music without ReplayGain tags
// (ADR 0057, lot 4). Nothing is written.
func (e Engine) Loudness(ctx context.Context, root, rel string) (Loudness, error) {
	if e.Path == "" {
		return Loudness{}, transcoding.ErrStart
	}
	ctx, cancel := context.WithTimeout(ctx, loudnessTime)
	defer cancel()
	before := []string{"-nostdin", "-hide_banner", "-nostats", "-loglevel", "info", "-max_alloc", maxPreviewAlloc, "-threads", "2"}
	after := []string{"-map", "0:a:0", "-vn", "-sn", "-dn", "-af", "ebur128=peak=true:framelog=quiet", "-f", "null", "-"}
	cmd, closeInput, err := command(ctx, e.Path, transcoding.Spec{Root: root, RelPath: rel}, before, after)
	if err != nil {
		return Loudness{}, fmt.Errorf("%w: %v", transcoding.ErrUnreadable, err)
	}
	defer closeInput()
	cmd.Env = environment()
	cmd.WaitDelay = stopGrace
	setProcessOptions(cmd)
	var stderr tail
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return Loudness{}, fmt.Errorf("%w: %v", transcoding.ErrStart, err)
	}
	lowerPriority(cmd)
	if err := cmd.Wait(); err != nil {
		return Loudness{}, loudnessFailure(err, cmd, &stderr)
	}
	l, ok := parseLoudness(stderr.all())
	if !ok {
		return Loudness{}, fmt.Errorf("%w: no loudness summary", transcoding.ErrUnreadable)
	}
	return l, nil
}

// loudnessFailure blames the file, except when this FFmpeg has no ebur128: it
// then fails on every song, and none must be noted as unreadable for good.
func loudnessFailure(err error, cmd *exec.Cmd, stderr *tail) error {
	return failure(err, cmd, stderr, !strings.Contains(stderr.all(), "No such filter"))
}

// The summary ebur128 prints at the end:
//
//	Integrated loudness:
//	  I:         -21.8 LUFS
//	…
//	True peak:
//	  Peak:      -18.1 dBFS
var (
	reIntegrated = regexp.MustCompile(`(?s)Integrated loudness:\s*I:\s*(-?inf|-?[0-9.]+) LUFS`)
	rePeak       = regexp.MustCompile(`(?s)True peak:\s*Peak:\s*(-?inf|-?[0-9.]+) dBFS`)
)

// parseLoudness reads the last summary; false when there is none.
func parseLoudness(out string) (Loudness, bool) {
	all := reIntegrated.FindAllStringSubmatch(out, -1)
	if all == nil {
		return Loudness{}, false
	}
	var l Loudness
	l.LUFS = finite(all[len(all)-1][1], -70)
	if p := rePeak.FindAllStringSubmatch(out, -1); p != nil {
		l.PeakDB = finite(p[len(p)-1][1], -200)
	}
	return l, true
}

// finite: nil for -inf and for values at or under floor (silence: ebur128
// answers -70 LUFS when nothing passes its gate).
func finite(v string, floor float64) *float64 {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f != f || f <= floor || f > 100 {
		return nil
	}
	return &f
}
