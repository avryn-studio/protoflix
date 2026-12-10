package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// The SHA-256 of the yt-dlp scripts the module carries (solver/, yt-dlp-ejs
// 0.9.0), noted when they were copied. They also match the SHA3-512 that
// yt-dlp 2026.12.06 publishes for them (TestSolverPinned). A new release of
// the scripts changes both here, with solver/README.md.
var solverSums = map[string]string{
	"lib.min.js":  "e6fe4b2737342acc9d89fa5f92d396327f70e4eb440502559dd10698db4eeb92",
	"core.min.js": "0d53402acfb7633a0cef0f7721a4c6afcaf535e69b9929b3735cd91d86b4d304",
}

// checkSolver refuses scripts that are not the ones noted: the module does
// not start, rather than run code nobody read.
func checkSolver() error {
	for name, src := range map[string]string{"lib.min.js": solverLib, "core.min.js": solverCore} {
		sum := sha256.Sum256([]byte(src))
		if got := hex.EncodeToString(sum[:]); got != solverSums[name] {
			return fmt.Errorf("ytmusic: solver/%s is not the script noted (sha256 %s)", name, got)
		}
	}
	return nil
}
