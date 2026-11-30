//go:build !linux

package mediaexec

import "os/exec"

// FastCPUs: nil outside Linux, which alone gives the cores' capacities.
func FastCPUs() []int { return nil }

// StartOn starts cmd; outside Linux, on any processor.
func StartOn(cmd *exec.Cmd, _ []int) error { return cmd.Start() }
