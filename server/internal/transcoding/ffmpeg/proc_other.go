//go:build !linux && !windows

package ffmpeg

import "os/exec"

func setProcessOptions(*exec.Cmd) {}

func lowerPriority(*exec.Cmd) {}

func holdProcess(*exec.Cmd) {}

func releaseProcess(*exec.Cmd) {}
