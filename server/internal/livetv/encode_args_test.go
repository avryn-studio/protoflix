package livetv

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The encoder's keyframes follow the channel's time, whatever its picture
// rate (PLAN-V2, H-4): every segment lasts 2 s at 25, 50 and 29.97 images/s,
// where -g 50 gave 3.3 s segments at 29.97, and twice the keyframes needed
// at 50p.
func TestLiveKeyFramesFollowTime(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not found")
	}
	_, enc := encodeArgs("libx264")
	for _, rate := range []string{"25", "50", "30000/1001"} {
		t.Run(rate, func(t *testing.T) {
			dir := t.TempDir()
			args := append([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=s=320x240:r=" + rate + ":d=10"}, enc...)
			args = append(args, "-f", "hls", "-hls_time", "2", "-hls_list_size", "0", "-hls_segment_filename", "seg%d.ts", PlaylistName)
			cmd := exec.Command(ff, args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			pl, _ := os.ReadFile(filepath.Join(dir, PlaylistName))
			d := regexp.MustCompile(`#EXTINF:([0-9.]+),`).FindAllStringSubmatch(string(pl), -1)
			if len(d) != 5 {
				t.Fatalf("%d segments:\n%s", len(d), pl)
			}
			for _, m := range d {
				if v, _ := strconv.ParseFloat(m[1], 64); v < 1.95 || v > 2.05 {
					t.Errorf("segment of %.3f s:\n%s", v, pl)
				}
			}
		})
	}
}

// A loud 5.1 channel folds to stereo without clipping (PLAN-V2, SON-6): the
// limiter holds the peaks at -1 dBFS. Pink noise on all six channels, in
// AC-3 as from a box: -ac 2 alone sent the fold to +4.2 dBFS.
func TestLiveAudioFoldHoldsThePeaks(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not found")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		b, err := exec.Command(ff, append([]string{"-nostdin", "-hide_banner"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		return string(b)
	}
	src, out := filepath.Join(dir, "src.ac3"), filepath.Join(dir, "out.wav")
	run("-loglevel", "error", "-f", "lavfi", "-i", "anoisesrc=d=4:c=pink:r=48000:a=0.9,pan=5.1|c0=c0|c1=c0|c2=c0|c3=c0|c4=c0|c5=c0",
		"-c:a", "ac3", "-b:a", "448k", "-y", src)
	run("-loglevel", "error", "-i", src, "-af", audioFilter, "-c:a", "pcm_f32le", "-y", out)
	stats := run("-i", out, "-af", "astats=measure_perchannel=none", "-f", "null", "-")
	m := regexp.MustCompile(`Peak level dB: (-?[0-9.]+)`).FindStringSubmatch(stats)
	if m == nil {
		t.Fatalf("no peak: %s", stats)
	}
	if v, _ := strconv.ParseFloat(m[1], 64); v > -0.9 {
		t.Errorf("peak at %s dBFS", m[1])
	}
	if !strings.Contains(stats, "stereo") {
		t.Errorf("not stereo: %s", stats)
	}
}
