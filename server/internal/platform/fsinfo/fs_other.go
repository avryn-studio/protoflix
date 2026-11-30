//go:build !linux && !windows

package fsinfo

// Detect is not implemented on this platform (Linux is the supported
// server target); the result is reported as uncertain.
func Detect(string) (Info, error) { return Info{Kind: Uncertain}, nil }
