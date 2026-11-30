package ffmpeg

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/transcoding"
)

// The follower copies what is there, waits at its end, and stops at the
// whole size or once the download says it is over.
func TestFollowWaitsForTheBytesAndStopsAtTheEnd(t *testing.T) {
	src := &growingReader{}
	src.add([]byte("abc"))
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- follow(context.Background(), src, &out, transcoding.Follow{Total: 6}) }()
	time.Sleep(3 * followWait)
	src.add([]byte("def"))
	select {
	case err := <-done:
		if err != nil || out.String() != "abcdef" {
			t.Fatalf("%q %v", out.String(), err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop at the whole size")
	}
	// Size unknown, or never reached (a withdrawn download): stops when over.
	var over atomic.Bool
	src2 := &growingReader{}
	src2.add([]byte("xy"))
	out.Reset()
	go func() {
		done <- follow(context.Background(), src2, &out, transcoding.Follow{Total: 100, Over: over.Load})
	}()
	time.Sleep(3 * followWait)
	src2.add([]byte("z"))
	over.Store(true)
	select {
	case err := <-done:
		if err != nil || out.String() != "xyz" {
			t.Fatalf("over: %q %v", out.String(), err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop once over")
	}
	// A stop ends it.
	ctx, cancel := context.WithCancel(context.Background())
	go func() { done <- follow(ctx, &growingReader{}, io.Discard, transcoding.Follow{Total: 10}) }()
	cancel()
	if err := <-done; err == nil {
		t.Fatal("stopped without an error")
	}
}

type growingReader struct {
	mu   atomic.Pointer[[]byte]
	read int
}

func (g *growingReader) add(b []byte) {
	cur := g.mu.Load()
	var next []byte
	if cur != nil {
		next = append(append([]byte{}, *cur...), b...)
	} else {
		next = append([]byte{}, b...)
	}
	g.mu.Store(&next)
}

func (g *growingReader) Read(p []byte) (int, error) {
	cur := g.mu.Load()
	if cur == nil || g.read >= len(*cur) {
		return 0, io.EOF
	}
	n := copy(p, (*cur)[g.read:])
	g.read += n
	return n, nil
}

// A real film written while FFmpeg converts it: the playlist grows as the
// file does and ends, whole, once the file has.
func TestEngineFollowsAFileStillDownloading(t *testing.T) {
	ff, _ := tools(t)
	src := gen(t, ff, "film.mkv", "-f", "lavfi", "-t", "12", "-i", "testsrc2=size=640x360:rate=24", "-f", "lavfi", "-t", "12", "-i", "sine",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "48", "-c:a", "aac", "-shortest")
	whole, err := os.ReadFile(filepath.Join(src, "film.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	part := filepath.Join(dir, "film.part")
	if err := os.WriteFile(part, whole[:len(whole)/4], 0o644); err != nil {
		t.Fatal(err)
	}
	var over atomic.Bool
	go func() { // the rest arrives in four steps
		for i := 1; i <= 3; i++ {
			time.Sleep(400 * time.Millisecond)
			f, _ := os.OpenFile(part, os.O_WRONLY|os.O_APPEND, 0)
			end := len(whole) * (i + 1) / 4
			_, _ = f.Write(whole[len(whole)*i/4 : end])
			f.Close()
		}
		over.Store(true)
	}()
	spec := transcoding.Spec{Root: dir, RelPath: "film.part", VideoIndex: 0, VideoCodec: "h264", AudioIndex: 1, AudioCopy: true,
		Follow: &transcoding.Follow{Total: int64(len(whole)), Over: over.Load}}
	out := t.TempDir()
	run, err := (Engine{Path: ff}).Start(context.Background(), spec, out)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-run.Done():
	case <-time.After(time.Minute):
		run.Stop()
		t.Fatal("the run did not end with the file")
	}
	if err := run.Err(); err != nil {
		t.Fatal(err)
	}
	d, text := playlistDuration(t, filepath.Join(out, transcoding.PlaylistName))
	if !strings.Contains(text, "#EXT-X-ENDLIST") || d < 11.5 {
		t.Fatalf("playlist %.1f s:\n%s", d, text)
	}
	// Sought into what has arrived: read from the start, cut there.
	out2 := t.TempDir()
	spec.Seek = 6 * time.Second
	run, err = (Engine{Path: ff}).Start(context.Background(), spec, out2)
	if err != nil {
		t.Fatal(err)
	}
	<-run.Done()
	if err := run.Err(); err != nil {
		t.Fatal(err)
	}
	if d, text := playlistDuration(t, filepath.Join(out2, transcoding.PlaylistName)); d < 5 || d > 7.5 {
		t.Fatalf("sought: %.1f s:\n%s", d, text)
	}
}

// A seek into a Matroska file still downloading starts from the cluster just
// before the position, not from the start of the film.
func TestSpliceFindsTheClusterBeforeThePosition(t *testing.T) {
	ff, _ := tools(t)
	src := gen(t, ff, "film.mkv", "-f", "lavfi", "-t", "60", "-i", "testsrc2=size=320x180:rate=24", "-f", "lavfi", "-t", "60", "-i", "sine",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "48", "-c:a", "aac", "-shortest")
	f, err := os.Open(filepath.Join(src, "film.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	head, from, ok := mkvSplice(f, st.Size(), 30*time.Second)
	if !ok || head <= 0 || from <= head {
		t.Fatalf("splice: %d %d %v", head, from, ok)
	}
	_, scale, _ := mkvHead(f, st.Size())
	at, when, ok := nextCluster(f, from, st.Size(), scale)
	if !ok || at != from || when > 30*time.Second || when < 20*time.Second {
		t.Fatalf("cluster at %d: %v %v", at, when, ok)
	}
	// Not Matroska: not spliced.
	if _, _, ok := mkvSplice(bytes.NewReader(make([]byte, 4096)), 4096, time.Second); ok {
		t.Fatal("spliced a file that is not Matroska")
	}
	// Through the engine: the playlist starts at the position, from far fewer
	// bytes than the film's start.
	spec := transcoding.Spec{Root: src, RelPath: "film.mkv", VideoIndex: 0, VideoCodec: "h264", AudioIndex: 1, AudioCopy: true, Seek: 40 * time.Second,
		Follow: &transcoding.Follow{Total: st.Size()}}
	out := t.TempDir()
	run, err := (Engine{Path: ff}).Start(context.Background(), spec, out)
	if err != nil {
		t.Fatal(err)
	}
	<-run.Done()
	if err := run.Err(); err != nil {
		t.Fatal(err)
	}
	if d, text := playlistDuration(t, filepath.Join(out, transcoding.PlaylistName)); d < 18 || d > 21 || !strings.Contains(text, "#EXT-X-ENDLIST") {
		t.Fatalf("sought to 40 s of 60: %.1f s:\n%s", d, text)
	}
}

// On a real film (PROTOFLIX_FOLLOW_SAMPLE, a large Matroska file): a seek far
// into it reaches its first segment in a few seconds, as the request needs.
func TestASeekFarIntoAFilmArrivingIsQuick(t *testing.T) {
	sample := os.Getenv("PROTOFLIX_FOLLOW_SAMPLE")
	if sample == "" {
		t.Skip("PROTOFLIX_FOLLOW_SAMPLE not set")
	}
	ff, _ := tools(t)
	st, err := os.Stat(sample)
	if err != nil {
		t.Fatal(err)
	}
	spec := transcoding.Spec{Root: filepath.Dir(sample), RelPath: filepath.Base(sample), VideoIndex: 0, VideoCodec: "hevc", AudioIndex: -1,
		Seek: 240 * time.Second, Follow: &transcoding.Follow{Total: st.Size()}}
	out := t.TempDir()
	start := time.Now()
	run, err := (Engine{Path: ff}).Start(context.Background(), spec, out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		run.Stop()
		<-run.Done() // its folder is removed after
	}()
	for time.Since(start) < 30*time.Second {
		if _, err := os.Stat(filepath.Join(out, "seg00001.m4s")); err == nil {
			t.Logf("first segments after %v", time.Since(start))
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no segment after 30 s")
}
