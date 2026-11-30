package ffprobe_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/mediaanalysis/ffprobe"
	"protoflix/server/internal/storage"
)

// A finished download is read under its partial name (<id>.part): the type
// must come from its content, whatever the name says.
func TestProbeJudgesTheContentNotTheName(t *testing.T) {
	ff, err1 := exec.LookPath("ffmpeg")
	probe, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		if os.Getenv("PROTOFLIX_REQUIRE_MEDIA_TESTS") != "" {
			t.Fatal("ffmpeg/ffprobe required but not found")
		}
		t.Skip("media tests run in the test image")
	}
	ctx := context.Background()
	dir := t.TempDir()
	film := filepath.Join(dir, "film.mkv")
	if out, err := exec.Command(ff, "-nostdin", "-v", "error", "-f", "lavfi", "-t", "1", "-i", "testsrc2=size=160x120:rate=10",
		"-c:v", "libx264", "-preset", "ultrafast", film).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v\n%s", err, out)
	}
	if err := os.Rename(film, filepath.Join(dir, "a.part")); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"text.part": "not a film at all", "page.part": "<html><body>Patientez</body></html>", "empty.part": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := storage.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	p := ffprobe.New(ctx, probe)
	a, err := p.Probe(ctx, root, "a.part")
	if err != nil {
		t.Fatalf("real film: %v", err)
	}
	video := false
	for _, st := range a.Streams {
		video = video || st.Kind == ma.Video
	}
	if !video {
		t.Fatalf("no video in %+v", a.Streams)
	}
	for _, name := range []string{"text.part", "page.part", "empty.part"} {
		if _, err := p.Probe(ctx, root, name); !errors.Is(err, ma.ErrUnreadable) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
