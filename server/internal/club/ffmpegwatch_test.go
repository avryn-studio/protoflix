package club

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The status page reads the FFmpeg watch's last word: current, a release to take, or too old (audit V1, 12.3).
func TestTheFFmpegWatchOnTheStatusPage(t *testing.T) {
	s, _, c := newService(t)
	path := filepath.Join(t.TempDir(), "watch.json")
	w := &Watch{S: s, FFmpegWatch: path}
	if up, d := w.ffmpegWatch(); up || d != "pas encore passée" {
		t.Fatalf("no file: %v %q", up, d)
	}
	write := func(code int, at time.Time, lines string) {
		body := `{"checked":"` + at.UTC().Format(time.RFC3339) + `","code":` + string(rune('0'+code)) + `,"lines":[` + lines + `]}`
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(0, c.now(), ``)
	if up, _ := w.ffmpegWatch(); !up {
		t.Fatal("all current, said down")
	}
	write(1, c.now(), `"dpkg: warning: noise","NDK r27d est sorti (nous : r27c) : version corrective, à prendre"`)
	if up, d := w.ffmpegWatch(); up || !strings.Contains(d, "NDK r27d") {
		t.Fatalf("a release to take: %v %q", up, d)
	}
	write(0, c.now().Add(-48*time.Hour), ``)
	if up, d := w.ffmpegWatch(); up || !strings.HasPrefix(d, "pas passée depuis") {
		t.Fatalf("too old: %v %q", up, d)
	}
}
