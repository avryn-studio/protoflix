package ffmpeg

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/mediaexec"
	"protoflix/server/internal/transcoding"
)

// box walks the ISO BMFF boxes of b, calling f with each type and payload.
func box(b []byte, f func(typ string, payload []byte)) {
	for len(b) >= 8 {
		size := int(binary.BigEndian.Uint32(b))
		typ := string(b[4:8])
		hdr := 8
		if size == 1 && len(b) >= 16 {
			size, hdr = int(binary.BigEndian.Uint64(b[8:])), 16
		}
		if size < hdr || size > len(b) {
			return
		}
		f(typ, b[hdr:size])
		b = b[size:]
	}
}

// timescales reads each track's timescale from an init segment.
func timescales(t *testing.T, init []byte) map[uint32]uint32 {
	t.Helper()
	out := map[uint32]uint32{}
	box(init, func(typ string, p []byte) {
		if typ != "moov" {
			return
		}
		box(p, func(typ string, trak []byte) {
			if typ != "trak" {
				return
			}
			var track, scale uint32
			box(trak, func(typ string, p []byte) {
				switch typ {
				case "tkhd":
					if p[0] == 1 {
						track = binary.BigEndian.Uint32(p[20:])
					} else {
						track = binary.BigEndian.Uint32(p[12:])
					}
				case "mdia":
					box(p, func(typ string, p []byte) {
						if typ == "mdhd" {
							if p[0] == 1 {
								scale = binary.BigEndian.Uint32(p[20:])
							} else {
								scale = binary.BigEndian.Uint32(p[12:])
							}
						}
					})
				}
			})
			out[track] = scale
		})
	})
	return out
}

// starts reads where each track of a media segment starts, in seconds, from
// its tfdt: what a player that ignores edit lists goes by.
func starts(t *testing.T, seg []byte, scales map[uint32]uint32) map[uint32]float64 {
	t.Helper()
	out := map[uint32]float64{}
	box(seg, func(typ string, p []byte) {
		if typ != "moof" {
			return
		}
		box(p, func(typ string, traf []byte) {
			if typ != "traf" {
				return
			}
			var track uint32
			var at uint64
			box(traf, func(typ string, p []byte) {
				switch typ {
				case "tfhd":
					track = binary.BigEndian.Uint32(p[4:])
				case "tfdt":
					if p[0] == 1 {
						at = binary.BigEndian.Uint64(p[4:])
					} else {
						at = uint64(binary.BigEndian.Uint32(p[4:]))
					}
				}
			})
			if _, seen := out[track]; !seen && scales[track] > 0 {
				out[track] = float64(at) / float64(scales[track])
			}
		})
	})
	return out
}

// After a seek, copied video starts at the keyframe before the target, and
// converted audio at the target. The segments must carry that gap in their
// own times, not in an edit list Chrome ignores: there the audio played early
// by up to a GOP.
func TestSeekKeepsAudioWithTheCopiedVideo(t *testing.T) {
	ff, probe := tools(t)
	src := t.TempDir()
	// A keyframe every 10 s and B-frames: the first keyframe is decoded a
	// little before it is shown. AC-3 audio at 44.1 kHz, converted to AAC for
	// the web: a click of 50 ms at each whole second.
	if out, err := exec.Command(ff, "-nostdin", "-hide_banner", "-v", "error", "-y",
		"-f", "lavfi", "-t", "60", "-i", "testsrc2=size=320x240:rate=24",
		"-f", "lavfi", "-t", "60", "-i", `aevalsrc=if(lt(mod(t\,1)\,0.05)\,sin(2*PI*1000*t)\,0):s=44100`,
		"-map", "0:v", "-map", "1:a", "-c:v", "libx264", "-preset", "fast", "-bf", "3", "-g", "240", "-keyint_min", "240",
		"-sc_threshold", "0", "-pix_fmt", "yuv420p", "-c:a", "ac3", filepath.Join(src, "film.mkv")).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v\n%s", err, out)
	}
	m, err := transcoding.NewManager(Engine{Path: ff}, transcoding.Options{Dir: filepath.Join(t.TempDir(), "transcode")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	f := &fixture{t: t, mgr: m, sessionID: id.New()}
	spec := transcoding.Spec{Root: src, RelPath: "film.mkv", VideoIndex: 0, VideoCodec: "h264", AudioIndex: 1, AudioChannels: 2,
		Seek: 47 * time.Second}
	if err := m.Start(context.Background(), f.sessionID, spec); err != nil {
		t.Fatal(err)
	}
	in, _ := m.Info(f.sessionID)
	if in.Offset >= 40*time.Second || in.Offset < 39800*time.Millisecond {
		t.Fatalf("offset %v: the keyframe shown at 40 s, decoded a little before, expected", in.Offset)
	}
	f.waitEnd()
	dir := filepath.Dir(f.playlist())
	init, err := os.ReadFile(filepath.Join(dir, transcoding.InitName))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(init, []byte("elst")) {
		t.Fatal("an edit list in init.mp4")
	}
	scales := timescales(t, init)
	if len(scales) != 2 {
		t.Fatalf("tracks: %v", scales)
	}
	// From the second segment on, both tracks are past the start: they must
	// say the same time.
	seg, err := os.ReadFile(filepath.Join(dir, "seg00001.m4s"))
	if err != nil {
		t.Fatal(err)
	}
	at := starts(t, seg, scales)
	if len(at) != 2 {
		t.Fatalf("tracks in seg00001: %v", at)
	}
	var times []float64
	for _, v := range at {
		times = append(times, v)
	}
	if gap := math.Abs(times[0] - times[1]); gap > 0.1 {
		t.Fatalf("audio and video %.3f s apart in seg00001: %v", gap, at)
	}
	// Equal times are not enough: an audio track starting at the target would
	// have its first sample stretched over the gap, and players that count
	// samples (Chrome) would play it early by as much. It starts at the
	// keyframe, in samples of their own length.
	first, err := os.ReadFile(filepath.Join(dir, "seg00000.m4s"))
	if err != nil {
		t.Fatal(err)
	}
	joined := filepath.Join(t.TempDir(), "start.mp4")
	if err := os.WriteFile(joined, append(init, first...), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(probe, "-v", "error", "-select_streams", "a", "-show_entries", "packet=pts_time,duration_time",
		"-of", "csv=p=0", "-read_intervals", "%+#2", joined).Output()
	if err != nil {
		t.Fatal(err)
	}
	// FFmpeg 7.1 gives the first packet no duration: the next one's start
	// says it.
	var pts, dur, next float64
	lines := strings.Split(string(out), "\n")
	if len(lines) < 2 {
		t.Fatalf("first audio packets %q", out)
	}
	start0, _, _ := strings.Cut(lines[0], ",")
	start1, _, _ := strings.Cut(lines[1], ",")
	if _, err := fmt.Sscanf(start0, "%g", &pts); err != nil {
		t.Fatalf("first audio packet %q: %v", out, err)
	}
	if _, err := fmt.Sscanf(start1, "%g", &next); err != nil {
		t.Fatalf("second audio packet %q: %v", out, err)
	}
	if _, err := fmt.Sscanf(lines[0], "%g,%g", &pts, &dur); err != nil {
		dur = next - pts
	}
	if pts > 0.1 || dur > 0.1 {
		t.Fatalf("first audio sample at %.3f s, %.3f s long: the audio starts at the target, not the keyframe", pts, dur)
	}
	// Counting samples from the start, as Chrome does, the click of second 41
	// falls where the picture of second 41 is: 41 s minus the offset.
	var segs []string
	for i := range 2 { // 40 to 50 s, then to the end
		segs = append(segs, filepath.Join(dir, fmt.Sprintf("seg%05d.m4s", i)))
	}
	whole := append([]byte(nil), init...)
	for _, p := range segs {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		whole = append(whole, b...)
	}
	if err := os.WriteFile(joined, whole, 0o644); err != nil {
		t.Fatal(err)
	}
	log, err := exec.Command(ff, "-nostdin", "-hide_banner", "-i", joined, "-map", "0:a",
		"-af", "asetpts=N/SR/TB,silencedetect=n=-30dB:d=0.2", "-f", "null", "-").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, log)
	}
	_, after, ok := strings.Cut(string(log), "silence_end: ")
	var click float64
	if !ok {
		t.Fatalf("no click found: %s", log)
	}
	if _, err := fmt.Sscanf(after, "%g", &click); err != nil {
		t.Fatal(err)
	}
	want := 41 - in.Offset.Seconds()
	tolerance := 0.005
	if !mediaexec.EngineAtLeast(ff, 6, 0) {
		tolerance = 0.010 // 6 ms measured with FFmpeg 5.1, far below what is heard
	}
	if math.Abs(click-want) > tolerance {
		t.Fatalf("the click of second 41 at %.4f s, the picture at %.4f s: audio %+.0f ms", click, want, (want-click)*1000)
	}
}
