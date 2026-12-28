//go:build windows

package ffmpeg

import (
	"os/exec"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/platform/mediaexec"
)

// setProcessOptions confines each engine. Its end with the server's is the work
// of the server's job (mediaexec.EndWithServer).
func setProcessOptions(cmd *exec.Cmd) { mediaexec.Confine(cmd, false) }

func holdProcess(*exec.Cmd) {}

func releaseProcess(*exec.Cmd) {}

// lowerPriority leaves the machine to what someone is watching: below normal,
// Windows' nearest class to the nice 10 given under Linux. The threads FFmpeg
// starts afterwards inherit it. Confined, this process is the launcher, which
// gives its class to the engine (appbox.Process.Wait).
func lowerPriority(cmd *exec.Cmd) {
	h, err := windows.OpenProcess(windows.PROCESS_SET_INFORMATION, false, uint32(cmd.Process.Pid))
	if err != nil {
		return
	}
	_ = windows.SetPriorityClass(h, windows.BELOW_NORMAL_PRIORITY_CLASS)
	_ = windows.CloseHandle(h)
}
