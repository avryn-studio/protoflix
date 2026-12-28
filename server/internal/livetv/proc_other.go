//go:build !linux

package livetv

import (
	"os"
	"os/exec"
	"runtime"

	"protoflix/server/internal/platform/mediaexec"
)

// setProcAttr: no parent-death signal outside Linux. Under Windows the
// server's job ends every engine with it (mediaexec.EndWithServer), and the
// engine is confined as under Linux, with the box's channel alone on the network
// (mediaexec.Confine, which does nothing elsewhere). Elsewhere a server crash
// can leave ffmpeg running until its RTSP input ends; the stream counter itself
// restarts at zero.
func setProcAttr(cmd *exec.Cmd, network bool) {
	if runtime.GOOS == "windows" {
		mediaexec.Confine(cmd, network)
	}
}

func interrupt(cmd *exec.Cmd) error {
	if runtime.GOOS == "windows" {
		return mediaexec.Kill(cmd) // no SIGTERM on Windows
	}
	return cmd.Process.Signal(os.Interrupt)
}
