//go:build !linux && !windows

package ffprobe

import "os/exec"

func setProcessOptions(*exec.Cmd) {}
