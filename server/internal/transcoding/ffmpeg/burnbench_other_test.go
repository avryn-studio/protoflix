//go:build !linux

package ffmpeg

import "time"

// childCPU is measured on Linux only.
func childCPU() time.Duration { return 0 }
