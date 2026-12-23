//go:build !linux

package livetv

import (
	"os"
	"os/exec"
	"runtime"
)

// setProcAttr: no parent-death signal outside Linux. Under Windows the
// server's job does it for every engine (mediaexec.EndWithServer). Elsewhere a
// server crash can leave ffmpeg running until its RTSP input ends; the stream
// counter itself restarts at zero.
func setProcAttr(*exec.Cmd, bool) {}

func interrupt(cmd *exec.Cmd) error {
	if runtime.GOOS == "windows" {
		return cmd.Process.Kill() // no SIGTERM on Windows
	}
	return cmd.Process.Signal(os.Interrupt)
}
