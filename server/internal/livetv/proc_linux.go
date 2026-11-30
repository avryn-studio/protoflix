//go:build linux

package livetv

import (
	"os/exec"
	"syscall"

	"protoflix/server/internal/platform/mediaexec"
)

// setProcAttr confines ffmpeg and makes the kernel kill it if the server dies,
// so no orphan holds a multiposte stream after a crash or restart. network:
// the box's channel (RTSP), which FFmpeg reads itself; an IPTV channel comes
// by a pipe, and its FFmpeg has no network (the media service, or Landlock).
func setProcAttr(cmd *exec.Cmd, network bool) {
	mediaexec.Confine(cmd, network)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL, Setpgid: true}
}

// interrupt lets ffmpeg finish its output cleanly; WaitDelay then kills.
func interrupt(cmd *exec.Cmd) error { return cmd.Process.Signal(syscall.SIGTERM) }
