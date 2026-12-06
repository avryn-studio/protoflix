package transcoding

import "time"

// The pictures' times in a segment, read from its own files (fmp4.go), for
// the joins' checks (TestProbeJoins). FFmpeg's own demuxer shows NVENC's
// parts written with negative composition offsets two pictures later than
// their files say (2026-12-06).
func readSegTimes(initPath, segPath string) (segTimes, error) {
	return readTrackTimes(initPath, segPath, "vide")
}

// firstPicture: a segment's earliest presentation time.
func firstPicture(initPath, segPath string) (time.Duration, error) {
	t, err := readSegTimes(initPath, segPath)
	return t.firstPTS, err
}
