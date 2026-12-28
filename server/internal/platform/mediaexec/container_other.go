//go:build !windows

package mediaexec

import "os/exec"

// confineContainer is Windows' way (container_windows.go).
func (c *config) confineContainer(*exec.Cmd, bool) (here, confined bool) { return false, false }

func (c *config) registerEngines() error { return nil }

func keepScratch(string) {}

// Check is Windows' (container_windows.go): elsewhere the launcher says itself
// what it cannot apply.
func Check(...string) error { return nil }

// Kill ends an engine: elsewhere the launcher has become it.
func Kill(cmd *exec.Cmd) error { return cmd.Process.Kill() }

const launcherName = EngineLauncher
