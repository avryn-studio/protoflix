package mediaexec

import (
	"path"
	"strings"
)

// SystemVADriverDirs: where the distributions put their VA drivers (ADR 0054).
var SystemVADriverDirs = []string{"/usr/lib/x86_64-linux-gnu/dri", "/usr/lib64/dri", "/usr/lib/dri", "/usr/local/lib/dri"}

// VADriversEnv gives the only variables an engine gets through the media
// service: LIBVA_DRIVERS_PATH, the folders FFmpeg's libva looks in for a VA
// driver, and ONEVPL_SEARCH_PATH, the program's own lib folder, where QSV's
// dispatcher finds Intel's runtime (ADR 0054), derived here, never taken
// from the caller. Only the drivers folder beside the program (the FFmpeg ProtoFlix
// ships, bin/../lib/dri) and the distributions' are taken: any other value,
// or one naming another folder, gives none.
func VADriversEnv(program, value string) []string {
	if value == "" {
		return nil
	}
	lib := path.Join(path.Dir(path.Dir(program)), "lib")
	ok := map[string]bool{path.Join(lib, "dri"): true}
	for _, d := range SystemVADriverDirs {
		ok[d] = true
	}
	for _, d := range strings.Split(value, ":") {
		if !ok[d] {
			return nil
		}
	}
	// QSV's dispatcher: Intel's runtime beside the program's libva.
	return []string{"LIBVA_DRIVERS_PATH=" + value, "ONEVPL_SEARCH_PATH=" + lib}
}
