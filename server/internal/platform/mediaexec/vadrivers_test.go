package mediaexec

import (
	"strings"
	"testing"
)

// Only our drivers folder, beside the program, and the distributions' pass.
func TestVADriversEnv(t *testing.T) {
	prog := "/usr/lib/protoflix/ffmpeg/bin/ffmpeg"
	ours := "/usr/lib/protoflix/ffmpeg/lib/dri"
	if got := VADriversEnv(prog, ours+":"+strings.Join(SystemVADriverDirs, ":")); len(got) != 2 || got[1] != "ONEVPL_SEARCH_PATH=/usr/lib/protoflix/ffmpeg/lib" || !strings.HasPrefix(got[0], "LIBVA_DRIVERS_PATH="+ours+":") {
		t.Errorf("ours then the system's: %v", got)
	}
	for _, bad := range []string{"/tmp/evil", ours + ":/home/x/dri", "../dri", ""} {
		if got := VADriversEnv(prog, bad); got != nil {
			t.Errorf("%q: %v", bad, got)
		}
	}
}
