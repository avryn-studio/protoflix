//go:build windows

package ffmpeg

import (
	"os"
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

// A background job (previews, thumbnails, fingerprints) runs below normal, as
// under nice 10 on Linux: the conversions someone watches keep the processor.
func TestLowerPriorityOnWindows(t *testing.T) {
	cmd := exec.Command(os.Getenv("ComSpec"), "/c", "ping -n 3 127.0.0.1 >nul")
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	lowerPriority(cmd)
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	r, _, err := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetPriorityClass").Call(uintptr(h))
	if r == 0 {
		t.Fatal(err)
	}
	if uint32(r) != windows.BELOW_NORMAL_PRIORITY_CLASS {
		t.Fatalf("classe %#x, attendu BELOW_NORMAL (%#x)", r, windows.BELOW_NORMAL_PRIORITY_CLASS)
	}
}
