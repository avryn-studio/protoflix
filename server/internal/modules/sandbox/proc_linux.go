//go:build linux

package sandbox

import (
	"os/exec"
	"syscall"
)

// setProcAttr makes the kernel kill the module if the server dies.
func setProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL, Setpgid: true}
}
