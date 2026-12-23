package ffmpeg

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"protoflix/server/internal/transcoding"
)

func TestParseLoudness(t *testing.T) {
	out := `[Parsed_ebur128_0 @ 0x1] Summary:

  Integrated loudness:
    I:         -21.8 LUFS
    Threshold: -31.8 LUFS

  Loudness range:
    LRA:         0.0 LU

  True peak:
    Peak:      -18.1 dBFS
`
	l, ok := parseLoudness(out)
	if !ok || l.LUFS == nil || *l.LUFS != -21.8 || l.PeakDB == nil || *l.PeakDB != -18.1 {
		t.Fatalf("%v %+v", ok, l)
	}
	l, ok = parseLoudness("  Integrated loudness:\n    I:         -70.0 LUFS\n  True peak:\n    Peak:       -inf dBFS\n")
	if !ok || l.LUFS != nil || l.PeakDB != nil {
		t.Fatalf("silence: %v %+v", ok, l)
	}
	if _, ok := parseLoudness("Invalid data found when processing input"); ok {
		t.Fatal("a failure read as a measure")
	}
}

// TestLoudnessEngine measures a generated tone with the ffmpeg of the machine,
// when there is one: the sine filter (1/8, -18 dBFS) times 0.1 is -38 dBFS: about -41 LUFS.
func TestLoudnessEngine(t *testing.T) {
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	path, _ = filepath.Abs(path)
	dir := t.TempDir()
	gen := exec.Command(path, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=1000:duration=5,volume=0.1", "-c:a", "flac", filepath.Join(dir, "tone.flac"))
	if out, err := gen.CombinedOutput(); err != nil {
		t.Skipf("cannot make the tone: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "tone.flac")); err != nil {
		t.Fatal(err)
	}
	l, err := Engine{Path: path}.Loudness(context.Background(), dir, "tone.flac")
	if err != nil {
		t.Fatal(err)
	}
	if l.LUFS == nil || l.PeakDB == nil {
		t.Fatalf("%+v", l)
	}
	if *l.LUFS < -44 || *l.LUFS > -38 {
		t.Fatalf("%.1f LUFS", *l.LUFS)
	}
	t.Logf("%.1f LUFS, peak %.1f dBFS", *l.LUFS, *l.PeakDB)
}

// An FFmpeg without the filter is not the song's fault: the pass must stop,
// not note every song as unreadable.
func TestLoudnessWithoutFilter(t *testing.T) {
	said := func(s string) error {
		var stderr tail
		_, _ = stderr.Write([]byte(s))
		return loudnessFailure(&exec.ExitError{ProcessState: &os.ProcessState{}}, nil, &stderr)
	}
	if err := said("Input #0, flac, from 'fd:':\n[AVFilterGraph @ 0x1] No such filter: 'ebur128'\nError opening output files: Filter not found\n"); errors.Is(err, transcoding.ErrUnreadable) || !errors.Is(err, transcoding.ErrFailed) {
		t.Errorf("no filter: %v", err)
	}
	if err := said("Error opening input files: End of file\n"); !errors.Is(err, transcoding.ErrUnreadable) {
		t.Errorf("a broken song: %v", err)
	}
}
