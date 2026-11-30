//go:build linux

package ffmpeg

import (
	"os/exec"
	"syscall"

	"protoflix/server/internal/platform/mediaexec"
)

// setProcessOptions: ffmpeg dies with the server, even after kill -9, so
// no orphan survives a crash (§8.3).
func setProcessOptions(cmd *exec.Cmd) {
	mediaexec.Confine(cmd, false)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}

// holdProcess pauses an engine. SIGTSTP rather than SIGSTOP: the media
// service's client passes it on, a SIGSTOP would only stop the client.
func holdProcess(cmd *exec.Cmd) { _ = cmd.Process.Signal(syscall.SIGTSTP) }

func releaseProcess(cmd *exec.Cmd) { _ = cmd.Process.Signal(syscall.SIGCONT) }

// lowerPriority leaves the machine to what someone is watching.
func lowerPriority(cmd *exec.Cmd) {
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, 10)
}
