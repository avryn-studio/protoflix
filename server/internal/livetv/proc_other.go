//go:build !linux

package livetv

import (
	"os"
	"os/exec"
	"runtime"
)

// setProcAttr: no parent-death signal outside Linux. A server crash can
// leave ffmpeg running until its RTSP input ends; the stream counter itself
// restarts at zero. Windows: a job object would close this gap (to do).
func setProcAttr(*exec.Cmd, bool) {}

func interrupt(cmd *exec.Cmd) error {
	if runtime.GOOS == "windows" {
		return cmd.Process.Kill() // no SIGTERM on Windows
	}
	return cmd.Process.Signal(os.Interrupt)
}
