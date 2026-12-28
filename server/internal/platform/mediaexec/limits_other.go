//go:build !linux && !windows

package mediaexec

// engineLimits: engines are confined on Linux and Windows only.
func engineLimits(string, bool) []string { return nil }
