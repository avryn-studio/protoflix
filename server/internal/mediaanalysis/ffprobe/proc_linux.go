//go:build linux

package ffprobe

import (
	"os/exec"
	"syscall"
)

// setProcessOptions: ffprobe dies with the server, even after kill -9.
func setProcessOptions(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
