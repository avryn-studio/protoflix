package ffmpeg

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/transcoding"
)

// Convert writes an offline copy into dir/name (an MP4 with its index first,
// so that a phone may start reading before the end). As fast as the machine
// allows, below other work: unlike playback, nobody waits second by second.
// progress gets the fraction done, from ffmpeg's own clock.
func (e Engine) Convert(ctx context.Context, s transcoding.ConvertSpec, dir, name string, progress func(float64)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	before := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-progress", "pipe:1", "-stats_period", "2"}
	cmd, closeInput, err := command(ctx, e.Path, transcoding.Spec{Root: s.Root, RelPath: s.RelPath}, before, convertArgs(s, name))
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
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: %v", transcoding.ErrFailed, err)
	}
	lowerPriority(cmd)
	go readConvertProgress(out, s.Duration, progress)
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return failure(err, cmd, &stderr, false)
	}
	return nil
}

// convertArgs are the options after the input, ending with the output's name.
func convertArgs(s transcoding.ConvertSpec, name string) []string {
	var a []string
	if s.VideoIndex >= 0 {
		a = append(a, "-map", "0:"+strconv.Itoa(s.VideoIndex))
	}
	if s.AudioIndex >= 0 {
		a = append(a, "-map", "0:"+strconv.Itoa(s.AudioIndex))
	}
	switch {
	case s.VideoIndex < 0:
	case s.CopyVideo:
		a = append(a, "-c:v", "copy")
	default:
		var filters []string
		if s.Deinterlace {
			filters = append(filters, "bwdif=mode=send_frame")
		}
		if s.ToneMap {
			filters = append(filters, toneMapChain)
		}
		if s.Height > 0 {
			filters = append(filters, "scale=-2:"+strconv.Itoa(s.Height))
		}
		if !s.ToneMap {
			filters = append(filters, "format=yuv420p")
		}
		rate := max(s.VideoBitrate, 500_000)
		a = append(a, "-vf", strings.Join(filters, ","), "-c:v", "libx264", "-preset", "veryfast", "-profile:v", "high",
			"-b:v", strconv.FormatInt(rate, 10), "-maxrate", strconv.FormatInt(rate*3/2, 10), "-bufsize", strconv.FormatInt(rate*2, 10))
	}
	switch {
	case s.AudioIndex < 0:
	case s.CopyAudio:
		a = append(a, "-c:a", "copy")
	default:
		ch := s.AudioChannels
		if ch <= 0 {
			ch = 2
		}
		a = append(a, "-c:a", "aac", "-ac", strconv.Itoa(ch), "-b:a", strconv.Itoa(64_000*min(ch, 6)))
		a = append(a, transcoding.AACRateArgs(s.AudioSampleRate)...)
	}
	// No subtitles in the file: text ones travel beside it.
	return append(a, "-sn", "-dn", "-map_metadata", "-1", "-movflags", "+faststart", "-f", "mp4", name)
}

func readConvertProgress(r io.Reader, total time.Duration, progress func(float64)) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		v, ok := strings.CutPrefix(sc.Text(), "out_time_us=")
		if !ok || total <= 0 || progress == nil {
			continue
		}
		us, err := strconv.ParseInt(v, 10, 64)
		if err != nil || us < 0 {
			continue
		}
		progress(min(float64(us)/float64(total.Microseconds()), 0.99))
	}
}
