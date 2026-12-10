package livetv

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// How soon the first segment of an MPEG-TS channel is there, the stream
// coming at its own pace and joined in the middle of a picture group, as a
// tuner or an IPTV server gives it. A measurement, not a check:
//
//	PROTOFLIX_LIVE_BENCH=1 go test -run TestLiveFirstSegmentTS -v
func TestLiveFirstSegmentTS(t *testing.T) {
	if os.Getenv("PROTOFLIX_LIVE_BENCH") == "" {
		t.Skip("PROTOFLIX_LIVE_BENCH not set")
	}
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not found")
	}
	src := t.TempDir()
	for _, gop := range []string{"25", "50", "125"} {
		ts := filepath.Join(src, "g"+gop+".ts")
		if out, err := exec.Command(ff, "-nostdin", "-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "testsrc2=s=1920x1080:r=25:d=40", "-f", "lavfi", "-i", "sine=f=440:r=48000:d=40",
			"-c:v", "libx264", "-preset", "veryfast", "-b:v", "6M", "-g", gop, "-keyint_min", gop, "-sc_threshold", "0",
			"-c:a", "ac3", "-b:a", "384k", "-f", "mpegts", "-y", ts).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	variants := map[string][]string{"now": nil}
	if v := os.Getenv("PROTOFLIX_LIVE_BENCH_INPUT"); v != "" {
		variants["try"] = strings.Fields(v)
	}
	out := strings.Fields(os.Getenv("PROTOFLIX_LIVE_BENCH_OUTPUT"))
	for _, gop := range []string{"25", "50", "125"} {
		data, _ := os.ReadFile(filepath.Join(src, "g"+gop+".ts"))
		rate := float64(len(data)) / 40 // bytes a second
		for name, extra := range variants {
			for _, at := range []float64{0.3, 0.55, 0.8} { // where the viewer joins, in the GOP
				off := int(rate*(10+at*atoi(gop)/25)) / 188 * 188
				d := firstSegment(t, ff, data[off:], rate, extra, out)
				t.Logf("GOP %s images, joined at %.0f %% of it, %s: first segment after %.2f s", gop, at*100, name, d.Seconds())
			}
		}
	}
}

func atoi(s string) float64 {
	n := 0.0
	for _, c := range s {
		n = n*10 + float64(c-'0')
	}
	return n
}

// firstSegment pipes data at rate into the server's FFmpeg for an IPTV
// channel (extra before its input) and times the first segment listed.
func firstSegment(t *testing.T, ff string, data []byte, rate float64, extra, out []string) time.Duration {
	t.Helper()
	args, err := FFmpegArgs(StreamSpec{InputURL: "http://example.org/live.ts"})
	if err != nil {
		t.Fatal(err)
	}
	if extra != nil {
		i := 0
		for i < len(args) && args[i] != "-fflags" {
			i++
		}
		args = append(append(append([]string{}, args[:i]...), extra...), args[i:]...)
	}
	if out != nil {
		i := 0
		for i < len(args) && args[i] != "-f" {
			i++
		}
		args = append(append(append([]string{}, args[:i]...), out...), args[i:]...)
	}
	dir := t.TempDir()
	cmd := exec.Command(ff, args...)
	cmd.Dir = dir
	in, _ := cmd.StdinPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { in.Close(); cmd.Process.Kill(); cmd.Wait() }()
	begin := time.Now()
	go func() {
		chunk := int(rate/50) / 188 * 188
		for sent := 0; sent < len(data); sent += chunk {
			end := min(sent+chunk, len(data))
			if _, err := in.Write(data[sent:end]); err != nil {
				return
			}
			if wait := time.Duration(float64(end)/rate*float64(time.Second)) - time.Since(begin); wait > 0 {
				time.Sleep(wait)
			}
		}
		_, _ = io.WriteString(in, "")
	}()
	for time.Since(begin) < 20*time.Second {
		if b, _ := os.ReadFile(filepath.Join(dir, PlaylistName)); strings.Contains(string(b), "#EXTINF") {
			return time.Since(begin)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return -1
}

// The same on a real channel of the box, re-encoded as the server does it
// (RTSP, the encoder named): the first segment, then how long each segment
// lasts once the key frames follow the time (H-4). A measurement:
//
//	PROTOFLIX_LIVE_BENCH_RTSP='rtsp://mafreebox.freebox.fr/fbxtv_pub/stream?namespace=1&service=201' \
//	PROTOFLIX_LIVE_BENCH_ENCODER=h264_v4l2m2m PROTOFLIX_LIVE_BENCH_FFMPEG=/opt/…/ffmpeg go test -run TestLiveFirstSegmentRTSP -v
func TestLiveFirstSegmentRTSP(t *testing.T) {
	url := os.Getenv("PROTOFLIX_LIVE_BENCH_RTSP")
	if url == "" {
		t.Skip("PROTOFLIX_LIVE_BENCH_RTSP not set")
	}
	ff := os.Getenv("PROTOFLIX_LIVE_BENCH_FFMPEG")
	if ff == "" {
		ff, _ = exec.LookPath("ffmpeg")
	}
	url = localBoxInput(t.Context(), url, findLocalBox) // as FFmpegRunner.Start
	t.Logf("input %s", url)
	for pass := 1; pass <= 3; pass++ {
		args, err := FFmpegArgs(StreamSpec{InputURL: url, Encoder: os.Getenv("PROTOFLIX_LIVE_BENCH_ENCODER")})
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		cmd := exec.Command(ff, args...)
		cmd.Dir = dir
		var stderr strings.Builder
		cmd.Stderr = &stderr
		begin := time.Now()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		first := time.Duration(-1)
		var list string
		for time.Since(begin) < 30*time.Second {
			b, _ := os.ReadFile(filepath.Join(dir, PlaylistName))
			list = string(b)
			if first < 0 && strings.Contains(list, "#EXTINF") {
				first = time.Since(begin)
			}
			if strings.Count(list, "#EXTINF") >= 8 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		var durations []string
		for _, l := range strings.Split(list, "\n") {
			if d, ok := strings.CutPrefix(l, "#EXTINF:"); ok {
				durations = append(durations, strings.TrimSuffix(d, ","))
			}
		}
		t.Logf("pass %d: first segment after %.2f s; segments %s", pass, first.Seconds(), strings.Join(durations, " "))
		if first < 0 {
			t.Logf("ffmpeg: %s", stderr.String())
		}
		time.Sleep(3 * time.Second) // the box lets the stream go
	}
}
