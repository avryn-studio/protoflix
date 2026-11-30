package ffmpeg

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// The oldest FFmpeg this server works with, Debian 12's. Before 6.0 it reopens
// the file it is handed (mediaexec.InputArgs), before 6.1 it starts without
// reading ahead (withoutReadRate). Tested on 5.1 down to there; 4.4 is not.
const minMajor, minMinor = 5, 1

// MinimumVersion is for messages.
const MinimumVersion = "5.1"

var versionLine = regexp.MustCompile(`version n?(\d+)\.(\d+)`)

// TooOld reads a tool's version. A build without a number, as made from Git, is
// taken as recent.
func TooOld(ctx context.Context, path string) (version string, old bool) {
	out, err := exec.CommandContext(ctx, path, "-hide_banner", "-version").Output()
	if err != nil {
		return "", false
	}
	first, _, _ := strings.Cut(string(out), "\n")
	return versionIsOld(first)
}

func versionIsOld(line string) (string, bool) {
	m := versionLine.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	return m[1] + "." + m[2], major < minMajor || (major == minMajor && minor < minMinor)
}
