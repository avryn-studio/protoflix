package ffmpeg

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

func TestParseFramecrc(t *testing.T) {
	in := "#format: frame checksums\n#version: 2\n#hash: CRC-32\n#tb 0: 1/1000\n#media_type 0: video\n#codec_id 0: h264\n#stream#, dts,        pts, duration,     size, hash\n0,      29958,      30000,       42,     5000, 0x1\n"
	// The decoding time: with B-frames, the output starts a little before the
	// keyframe is shown.
	if d, ok := parseFramecrc([]byte(in)); !ok || d != 29958*time.Millisecond {
		t.Fatalf("%v %v", d, ok)
	}
	if d, ok := parseFramecrc([]byte("#tb 0: 1/90000\n0, 2700000, 2707500, 1, 1, 0x1\n")); !ok || d != 30*time.Second {
		t.Fatalf("90k: %v %v", d, ok)
	}
	for _, bad := range []string{"", "#tb 0: 1/0\n0, 1, 2, 3\n", "0, 1, 2, 3\n", "#tb 0: 1/1000\n0, x, y\n"} {
		if _, ok := parseFramecrc([]byte(bad)); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

const srt = "1\n00:00:01,000 --> 00:00:02,500\nDéjà vu à Noël\n\n2\n00:00:04,000 --> 00:00:05,000\n<i>Deuxième</i> réplique\n\n"

const ass = "[Script Info]\nScriptType: v4.00+\n\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\nStyle: Default,Arial,20,&H00FFFFFF,&H000000FF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,1,0,2,10,10,10,1\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,{\\b1}Stylé{\\b0} ici\n"

// subtitleFile muxes an MKV and an MP4 with text tracks.
func subtitleFile(t *testing.T) (dir string) {
	t.Helper()
	ff, _ := tools(t)
	dir = t.TempDir()
	in := t.TempDir()
	srtPath, assPath := filepath.Join(in, "a.srt"), filepath.Join(in, "b.ass")
	if err := os.WriteFile(srtPath, []byte(srt), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(assPath, []byte(ass), 0o600); err != nil {
		t.Fatal(err)
	}
	video := []string{"-f", "lavfi", "-t", "6", "-i", "testsrc2=size=160x120:rate=10"}
	mux := func(name string, args ...string) {
		t.Helper()
		all := append(append([]string{"-nostdin", "-hide_banner", "-v", "error", "-y"}, video...), args...)
		all = append(all, filepath.Join(dir, name))
		if out, err := exec.Command(ff, all...).CombinedOutput(); err != nil {
			t.Fatalf("fixture %s: %v\n%s", name, err, out)
		}
	}
	mux("film.mkv", "-i", srtPath, "-i", assPath, "-map", "0:v", "-map", "1:s", "-map", "2:s",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:s:0", "subrip", "-c:s:1", "ass")
	mux("film.mp4", "-i", srtPath, "-map", "0:v", "-map", "1:s", "-c:v", "libx264", "-preset", "ultrafast", "-c:s", "mov_text")
	return dir
}

func TestExtractSubtitleOfRealFiles(t *testing.T) {
	ff, _ := tools(t)
	dir := subtitleFile(t)
	cache, err := transcoding.NewSubtitleCache(Engine{Path: ff}, transcoding.SubtitleOptions{Dir: t.TempDir(), Wait: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cache.Shutdown)
	ctx := context.Background()
	for _, c := range []struct {
		name, file string
		stream     int
		want       []string
	}{
		{"srt in mkv", "film.mkv", 1, []string{"00:01.000 --> 00:02.500", "Déjà vu à Noël", "00:04.000 --> 00:05.000", "<i>Deuxième</i> réplique"}},
		{"ass in mkv", "film.mkv", 2, []string{"00:01.000 --> 00:02.000", "Stylé", " ici"}},
		{"mov_text in mp4", "film.mp4", 1, []string{"00:01.000 --> 00:02.500", "Déjà vu à Noël"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, err := cache.Read(ctx, transcoding.SubtitleSource{FileID: id.New(), Root: dir, RelPath: c.file, Stream: c.stream})
			if err != nil || !d.Complete {
				t.Fatalf("read: %v complete=%v", err, d.Complete)
			}
			body := string(d.Body)
			if !strings.HasPrefix(body, "WEBVTT") {
				t.Errorf("no header: %q", body)
			}
			for _, w := range c.want {
				if !strings.Contains(body, w) {
					t.Errorf("missing %q in %q", w, body)
				}
			}
			if strings.Contains(body, "{\\") {
				t.Errorf("style codes left: %q", body)
			}
		})
	}
}

func TestExtractSubtitleRefusals(t *testing.T) {
	ff, _ := tools(t)
	dir := subtitleFile(t)
	ctx := context.Background()
	work := t.TempDir()
	e := Engine{Path: ff}
	// Outside the source: never opened.
	if err := e.ExtractSubtitle(ctx, transcoding.SubtitleSource{Root: dir, RelPath: "../../etc/passwd", Stream: 0}, work, "o.part"); !errors.Is(err, transcoding.ErrUnreadable) {
		t.Fatalf("escape: %v", err)
	}
	// Not media.
	if err := os.WriteFile(filepath.Join(dir, "bad.mkv"), []byte("not a film"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.ExtractSubtitle(ctx, transcoding.SubtitleSource{Root: dir, RelPath: "bad.mkv", Stream: 1}, work, "o.part"); !errors.Is(err, transcoding.ErrUnreadable) {
		t.Fatalf("corrupt: %v", err)
	}
	// No such stream.
	if err := e.ExtractSubtitle(ctx, transcoding.SubtitleSource{Root: dir, RelPath: "film.mkv", Stream: 9}, work, "o.part"); err == nil {
		t.Fatal("missing stream accepted")
	}
}

// A copied video restarts on the keyframe before the target: the offset
// given to the client must be that one, or subtitles drift by the gap.
func TestSeekOffsetIsTheRealStartOfACopiedVideo(t *testing.T) {
	ff, _ := tools(t)
	src := t.TempDir()
	if out, err := exec.Command(ff, "-nostdin", "-hide_banner", "-v", "error", "-y",
		"-f", "lavfi", "-t", "40", "-i", "testsrc2=size=160x120:rate=24",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "240", "-keyint_min", "240", "-sc_threshold", "0", "-pix_fmt", "yuv420p",
		filepath.Join(src, "gop.mkv")).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v\n%s", err, out)
	}
	m, err := transcoding.NewManager(Engine{Path: ff}, transcoding.Options{Dir: filepath.Join(t.TempDir(), "t")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	sid := id.New()
	spec := transcoding.Spec{Root: src, RelPath: "gop.mkv", VideoIndex: 0, VideoCodec: "h264", AudioIndex: -1, Seek: 27 * time.Second}
	if err := m.Start(context.Background(), sid, spec); err != nil {
		t.Fatal(err)
	}
	if in, ok := m.Info(sid); !ok || in.Offset != 20*time.Second {
		t.Fatalf("copy: offset %v, want the keyframe at 20 s", in.Offset)
	}
	// What was produced agrees: the end of the film minus the offset.
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if in, _ := m.Info(sid); in.Ended {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	playlist, ok := m.File(sid, transcoding.PlaylistName)
	if !ok {
		t.Fatal("no playlist")
	}
	_, probe := tools(t)
	frames, err := exec.Command(probe, "-v", "error", "-select_streams", "v", "-count_packets", "-show_entries", "stream=nb_read_packets", "-of", "csv=p=0", playlist).Output()
	if err != nil {
		t.Fatal(err)
	}
	// One line per program of the playlist: the first is enough.
	if got := strings.Fields(string(frames)); len(got) == 0 || got[0] != "480" { // (40-20) s at 24 images/s
		t.Fatalf("%q frames produced", frames)
	}
	// An encode starts exactly on the target.
	spec.Encode = &transcoding.VideoEncode{Width: 160, Height: 120, Bitrate: 5e5}
	if err := m.Start(context.Background(), sid, spec); err != nil {
		t.Fatal(err)
	}
	if in, ok := m.Info(sid); !ok || in.Offset != 27*time.Second {
		t.Fatalf("encode: offset %v", in.Offset)
	}
}

// Both text tracks of a file come out of one read: the second is cached by
// the time it is asked for (PLAN-V2.md, A-2).
func TestExtractSubtitlesOfAFileTogether(t *testing.T) {
	ff, _ := tools(t)
	dir := subtitleFile(t)
	work := t.TempDir()
	if err := (Engine{Path: ff}).ExtractSubtitles(context.Background(), transcoding.SubtitleSource{Root: dir, RelPath: "film.mkv"},
		[]int{1, 2}, work, []string{"a.part", "b.part"}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a.part": "Déjà vu à Noël", "b.part": "Stylé"} {
		b, err := os.ReadFile(filepath.Join(work, name))
		if err != nil || !strings.HasPrefix(string(b), "WEBVTT") || !strings.Contains(string(b), want) {
			t.Errorf("%s: %v %q", name, err, b)
		}
	}
}
