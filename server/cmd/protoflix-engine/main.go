// Command protoflix-engine launches the media engines confined (ADR 0028): the
// server's "module-exec" and "media-run", in a program of its own, installed
// beside protoflix. The server starts one for every FFmpeg and ffprobe, and the
// whole server takes 18 ms to start on an Intel N100 before it does anything
// (the initialisation of its packages); this one 1.5 ms
// (engine/ffmpeg/README.md, 2026-11-30). Without it, or of another build, the
// server launches itself, as before (mediaexec.EngineLauncher).
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"protoflix/server/internal/modules/sandbox"
	"protoflix/server/internal/platform/buildinfo"
)

func main() {
	if len(os.Args) >= 2 {
		switch os.Args[1] {
		case "module-exec":
			os.Exit(sandbox.Main(os.Args[2:], os.Stderr))
		case "media-run":
			os.Exit(mediaRun(os.Args[2:]))
		case "version":
			// The server compares it with its own before using this program.
			_ = json.NewEncoder(os.Stdout).Encode(buildinfo.Get())
			return
		}
	}
	fmt.Fprintln(os.Stderr, "protoflix-engine is started by protoflix: module-exec, media-run or version")
	os.Exit(2)
}
