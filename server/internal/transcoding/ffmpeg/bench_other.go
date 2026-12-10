//go:build !linux && !windows

package ffmpeg

func cpuTimes() (busy, total float64, ok bool) { return 0, 0, false }

func cpuModel() string { return "" }
