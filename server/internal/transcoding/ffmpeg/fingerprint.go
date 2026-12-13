package ffmpeg

import (
	"context"
	"encoding/binary"
	"fmt"
	"strconv"
	"time"

	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/transcoding"
)

// maxFingerprintBytes bounds a fingerprint: Chromaprint gives 4 bytes about
// every eighth of a second, some 120 kB for an hour.
const maxFingerprintBytes = 1 << 20

// AudioFingerprint gives the Chromaprint fingerprint of a part of an audio track,
// at low priority. It decodes the audio only.
func (e Engine) AudioFingerprint(ctx context.Context, root, rel string, audio int, from, length time.Duration) ([]uint32, error) {
	if e.Path == "" {
		return nil, transcoding.ErrStart
	}
	limit := engineDeadline(length)
	run, cancel := yield.Timeout(ctx, limit, yield.Held(ctx))
	defer cancel()
	seconds := func(d time.Duration) string { return strconv.FormatFloat(d.Seconds(), 'f', 3, 64) }
	before := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-ss", seconds(from)}
	after := []string{"-t", seconds(length), "-map", "0:" + strconv.Itoa(audio), "-vn", "-sn", "-dn", "-ac", "2", "-f", "chromaprint", "-fp_format", "raw", "pipe:1"}
	cmd, closeInput, err := command(run, e.Path, transcoding.Spec{Root: root, RelPath: rel}, before, after)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", transcoding.ErrUnreadable, err)
	}
	defer closeInput()
	cmd.Env = environment()
	cmd.WaitDelay = stopGrace
	setProcessOptions(cmd)
	out := cappedOutput{max: maxFingerprintBytes}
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
	raw := out.Bytes()
	values := make([]uint32, len(raw)/4)
	for i := range values {
		values[i] = binary.LittleEndian.Uint32(raw[i*4:])
	}
	return values, nil
}
