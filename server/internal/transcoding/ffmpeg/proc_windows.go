//go:build windows

package ffmpeg

import (
	"os/exec"

	"golang.org/x/sys/windows"
)

// setProcessOptions: nothing for each engine, the server's job stops them all
// with it (mediaexec.EndWithServer).
func setProcessOptions(*exec.Cmd) {}

func holdProcess(*exec.Cmd) {}

func releaseProcess(*exec.Cmd) {}

// lowerPriority leaves the machine to what someone is watching: below normal,
// Windows' nearest class to the nice 10 given under Linux. The threads FFmpeg
// starts afterwards inherit it.
func lowerPriority(cmd *exec.Cmd) {
	h, err := windows.OpenProcess(windows.PROCESS_SET_INFORMATION, false, uint32(cmd.Process.Pid))
	if err != nil {
		return
	}
	_ = windows.SetPriorityClass(h, windows.BELOW_NORMAL_PRIORITY_CLASS)
	_ = windows.CloseHandle(h)
}
