//go:build !linux

package mediaexec

// engineLimits: engines are confined on Linux only.
func engineLimits(string, bool) []string { return nil }
