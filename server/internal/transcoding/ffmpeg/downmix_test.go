package ffmpeg

import (
	"math"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/transcoding"
)

func audioSpec(downmix bool) transcoding.Spec {
	return transcoding.Spec{VideoIndex: 0, VideoCodec: "h264", AudioIndex: 1, AudioChannels: 2, AudioDownmix: downmix}
}

func afOf(t *testing.T, args []string) []string {
	t.Helper()
	var out []string
	for i, a := range args {
		if a == "-af" && i+1 < len(args) {
			out = append(out, args[i+1])
		}
	}
	return out
}

// 5.1 to stereo at the standard levels, with a limiter.
func TestDownmixAtStandardLevels(t *testing.T) {
	args := Args(audioSpec(true))
	af := afOf(t, args)
	if len(af) != 1 || !strings.HasPrefix(af[0], "aresample=rematrix_maxval=8:out_chlayout=stereo,alimiter=") ||
		!strings.Contains(af[0], "latency=true") {
		t.Fatalf("%q", af)
	}
	if i, j := slices.Index(args, "-af"), slices.Index(args, "-c:a"); i < 0 || i > j {
		t.Errorf("the filter must come with the audio: %v", args)
	}
	// Stereo kept as stereo is not touched: no limiter on a master that peaks at 0 dB.
	if af := afOf(t, Args(audioSpec(false))); len(af) != 0 {
		t.Errorf("no downmix, yet %q", af)
	}
	// 7.1 for a 5.1 client.
	s := audioSpec(true)
	s.AudioChannels = 6
	if af := afOf(t, Args(s)); len(af) != 1 || !strings.Contains(af[0], "out_chlayout=5.1,") {
		t.Errorf("%q", af)
	}
}

// After a seek over copied video, the audio's alignment and the downmix make
// one chain: a second -af would replace the first.
func TestAlignAudioKeepsTheDownmix(t *testing.T) {
	before, after := alignAudio(nil, Args(audioSpec(true)), 12*time.Second)
	af := afOf(t, after)
	if len(af) != 1 || !strings.HasPrefix(af[0], "aresample=rematrix_maxval=8") || !strings.Contains(af[0], ",aresample=48000,aresample=async=1") {
		t.Fatalf("%q", af)
	}
	if after[len(after)-1] != transcoding.PlaylistName || !slices.Contains(before, "-copyts") {
		t.Errorf("%v %v", before, after)
	}
	if af := afOf(t, func() []string { _, a := alignAudio(nil, Args(audioSpec(false)), time.Second); return a }()); len(af) != 1 || !strings.HasPrefix(af[0], "aresample=48000") {
		t.Errorf("without downmix: %q", af)
	}
}

// Through FFmpeg: a tone on the centre alone comes out 3 dB lower on each
// side (0.707), whatever the sample format (FFmpeg's own fold scales integer
// output 7.7 dB lower).
func TestDownmixLevelsInFFmpeg(t *testing.T) {
	ff, _ := tools(t)
	f := downmixFilter(audioSpec(true))
	out, err := exec.Command(ff, "-nostdin", "-hide_banner", "-f", "lavfi", "-i",
		"sine=frequency=1000:sample_rate=48000:duration=2,volume=0.5,pan=5.1(side)|FC=c0",
		"-af", f+",astats=measure_perchannel=Peak_level:measure_overall=none", "-f", "null", "-").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var peaks []float64
	for _, line := range strings.Split(string(out), "\n") {
		if _, v, ok := strings.Cut(line, "Peak level dB:"); ok {
			if p, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				peaks = append(peaks, p)
			}
		}
	}
	// lavfi's sine peaks at 1/8 (-18.06 dB), halved (-24.08 dB); at 0.707 on
	// each side, -27.09 dB.
	if len(peaks) != 2 || math.Abs(peaks[0]+27.09) > 0.2 || math.Abs(peaks[1]+27.09) > 0.2 {
		t.Fatalf("peaks %v\n%s", peaks, out)
	}
}

// The voice boost: the centre at full level on each side, 3 dB above the
// standard fold; a front channel is not touched.
func TestVoiceBoostInFFmpeg(t *testing.T) {
	ff, _ := tools(t)
	s := audioSpec(true)
	s.AudioVoiceBoost = true
	f := downmixFilter(s)
	if !strings.Contains(f, "center_mix_level=1:") {
		t.Fatalf("%q", f)
	}
	peak := func(pan string) []float64 {
		out, err := exec.Command(ff, "-nostdin", "-hide_banner", "-f", "lavfi", "-i",
			"sine=frequency=1000:sample_rate=48000:duration=2,volume=0.5,pan=5.1(side)|"+pan,
			"-af", f+",astats=measure_perchannel=Peak_level:measure_overall=none", "-f", "null", "-").CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		var peaks []float64
		for _, line := range strings.Split(string(out), "\n") {
			if _, v, ok := strings.Cut(line, "Peak level dB:"); ok {
				if p, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					peaks = append(peaks, p)
				}
			}
		}
		return peaks
	}
	// -24.08 dB: the tone itself, at 1.0 on each side.
	if p := peak("FC=c0"); len(p) != 2 || math.Abs(p[0]+24.08) > 0.2 || math.Abs(p[1]+24.08) > 0.2 {
		t.Errorf("centre: %v", p)
	}
	if p := peak("FL=c0"); len(p) != 2 || math.Abs(p[0]+24.08) > 0.2 || p[1] > -100 {
		t.Errorf("front left: %v", p)
	}
	// Not for a 5.1 output: the centre has its own channel there.
	s.AudioChannels = 6
	if f := downmixFilter(s); strings.Contains(f, "center_mix_level") {
		t.Errorf("5.1: %q", f)
	}
}
