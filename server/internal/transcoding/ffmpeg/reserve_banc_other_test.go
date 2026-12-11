//go:build !linux

package ffmpeg

import "testing"

func reserveTestService(t *testing.T, _ ...string) { t.Skip("the media service is Linux's") }
