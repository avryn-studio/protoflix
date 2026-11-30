package ffmpeg

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// Version asks the engine its version ("7.1.1", "9.0.2-full_build-…"),
// for the admin's server page. Same minimal environment as conversions.
func (e Engine) Version(ctx context.Context) (string, error) {
	if e.Path == "" {
		return "", errors.New("ffmpeg: no path")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.Path, "-hide_banner", "-version")
	cmd.Env = environment()
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(string(out), "\n")
	if f := strings.Fields(first); len(f) >= 3 && f[1] == "version" {
		return f[2], nil
	}
	return "", errors.New("ffmpeg: unexpected -version output")
}
