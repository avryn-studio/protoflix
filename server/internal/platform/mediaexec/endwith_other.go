//go:build !windows

package mediaexec

// EndWithServer has nothing to do here: under Linux each engine is started
// with Pdeathsig.
func EndWithServer() error { return nil }
