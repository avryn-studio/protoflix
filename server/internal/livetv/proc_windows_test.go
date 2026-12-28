package livetv

import (
	"fmt"
	"os"
	"os/exec"
	"testing"

	"protoflix/server/internal/modules/sandbox"
	"protoflix/server/internal/platform/appbox"
	"protoflix/server/internal/platform/mediaexec"
)

// The test binary stands for the launcher. With PROTOFLIX_TEST_CONFINED=1 every
// test of the package runs its engines confined, as the server does.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "module-exec" {
		os.Exit(sandbox.Main(os.Args[2:], os.Stderr))
	}
	if os.Getenv("PROTOFLIX_TEST_CONFINED") == "1" {
		self, err := os.Executable()
		if err == nil {
			err = mediaexec.Configure(self)
		}
		if err == nil {
			ff, _ := exec.LookPath("ffmpeg")
			probe, _ := exec.LookPath("ffprobe")
			err = mediaexec.Check(ff, probe)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "not confined:", err)
			os.Exit(1)
		}
	}
	code := m.Run()
	if mediaexec.Configured() {
		_ = appbox.Unregister(mediaexec.EngineContainer)
	}
	os.Exit(code)
}
