package main

import (
	"crypto/sha3"
	"encoding/hex"
	"testing"
)

func TestSolverPinned(t *testing.T) {
	if err := checkSolver(); err != nil {
		t.Fatal(err)
	}
	// yt_dlp/extractor/youtube/jsc/_builtin/vendor/_info.py of yt-dlp
	// 2026.12.06 (yt-dlp-ejs 0.9.0): the same scripts as yt-dlp's own.
	for src, want := range map[*string]string{
		&solverLib:  "598d95a352b2dbdd2717ae55345ecb3518a1477dcec6793146871981c499bafe2febc192374db02084c9be17b6f79be63d77ce5bf891ea05a621b7f4c8a7fbbb",
		&solverCore: "cd871f794977551e678f0a4ab4be2200210ebdc6a577778c66ffc93b890ed95ace74f4c861d308e8624fd53330bb658ef2a593b2c84a636bab2bfa945ceb9ac2",
	} {
		sum := sha3.Sum512([]byte(*src))
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("sha3-512 %s, yt-dlp has %s", got, want)
		}
	}
	saved := solverCore
	defer func() { solverCore = saved }()
	solverCore += " "
	if checkSolver() == nil {
		t.Error("a changed script was accepted")
	}
}
