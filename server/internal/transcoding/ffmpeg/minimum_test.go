package ffmpeg

import "testing"

func TestVersionsThatAreTooOld(t *testing.T) {
	for line, want := range map[string]bool{
		"ffmpeg version 5.0.3 Copyright":                         true,
		"ffmpeg version 5.1.9-0+deb12u1 Copyright (c) 2000-2025": false,
		"ffprobe version 4.4.2-0ubuntu0.22.04.1":                 true,
		"ffmpeg version 6.0 Copyright":                           false,
		"ffmpeg version 6.1.1-3ubuntu5 Copyright":                false,
		"ffmpeg version 7.1.5-0+deb13u1":                         false,
		"ffprobe version 8.1.3-Jellyfin-pixelserver":             false,
		"ffmpeg version n7.0 Copyright":                          false,
		"ffmpeg version N-112233-gabcdef Copyright":              false,
		"not a version": false,
	} {
		if _, got := versionIsOld(line); got != want {
			t.Errorf("%q: %v", line, got)
		}
	}
}
