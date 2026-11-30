package mediaexec

import (
	"strings"
	"testing"
)

func TestInputArgsFollowTheEngine(t *testing.T) {
	engineVersions.Store("/old/ffmpeg", "ffmpeg version 5.1.9-0+deb12u1 Copyright (c) 2000-2025")
	engineVersions.Store("/new/ffmpeg", "ffmpeg version 6.0.1 Copyright")
	old := strings.Join(InputArgs("/old/ffmpeg"), " ")
	if !strings.Contains(old, "-protocol_whitelist file -format_whitelist ") || !strings.HasSuffix(old, "-i file:/dev/fd/3") {
		t.Errorf("FFmpeg 5.1: %s", old)
	}
	for _, opener := range []string{"hls", "dash", "concat", "vobsub", "tee", "sdp", "rtsp", "rtp", "ffmetadata", "lavfi", "image2pipe"} {
		for _, f := range strings.Split(mediaFormats, ",") {
			if f == opener {
				t.Errorf("%s may open other files", opener)
			}
		}
	}
	if got := strings.Join(InputArgs("/new/ffmpeg"), " "); got != "-protocol_whitelist fd -format_whitelist "+mediaFormats+" -fd 3 -i fd:" {
		t.Errorf("FFmpeg 6.0: %s", got)
	}
	if !EngineAtLeast("/new/ffmpeg", 6, 0) || EngineAtLeast("/new/ffmpeg", 6, 1) || !VersionAtLeast("ffmpeg version N-1234-gabc", 6, 1) {
		t.Error("versions")
	}
}
