package livetv

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/mediaexec"
)

// The real FFmpeg, fed by the server through its pipe: an HLS channel in TS
// segments, one in fMP4, and a progressive MPEG-TS stream all become the HLS
// the players read, FFmpeg never seeing an address.
func TestFFmpegReadsTheFeed(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not found")
	}
	src := t.TempDir()
	gen := func(args ...string) {
		t.Helper()
		base := []string{"-nostdin", "-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "testsrc2=s=320x240:r=25", "-f", "lavfi", "-i", "sine=f=440:r=48000",
			"-t", "6", "-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-c:a", "aac", "-b:a", "64k"}
		cmd := exec.Command(ff, append(base, args...)...)
		cmd.Dir = src
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("this ffmpeg cannot make the test stream: %v %s", err, out)
		}
	}
	gen("-f", "hls", "-hls_time", "1", "-hls_list_size", "0", "-hls_segment_filename", "ts%d.ts", "ts.m3u8")
	gen("-f", "hls", "-hls_time", "1", "-hls_list_size", "0", "-hls_segment_type", "fmp4",
		"-hls_fmp4_init_filename", "init.mp4", "-hls_segment_filename", "fm%d.m4s", "fm.m3u8")
	gen("-f", "mpegts", "whole.ts")
	srv := httptest.NewServer(http.FileServer(http.Dir(src)))
	defer srv.Close()

	for _, c := range []struct{ name, path string }{
		{"hls ts", "/ts.m3u8"},
		{"hls fmp4", "/fm.m3u8"},
		{"progressive ts", "/whole.ts"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			limits := testFeedLimits
			r := FFmpegRunner{Path: ff, feedLimits: &limits}
			p, err := r.Start(context.Background(), StreamSpec{InputURL: srv.URL + c.path, Dir: dir, AllowLocal: true})
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-p.Done(): // the source ends: FFmpeg finishes its output
			case <-time.After(60 * time.Second):
				p.Stop()
				t.Fatal("ffmpeg did not finish")
			}
			if err := p.Err(); err != nil {
				t.Fatal(err)
			}
			pl, err := os.ReadFile(filepath.Join(dir, PlaylistName))
			if err != nil {
				t.Fatal(err)
			}
			total := 0.0
			for _, line := range strings.Split(string(pl), "\n") {
				if d, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
					v, _ := strconv.ParseFloat(strings.TrimSuffix(d, ","), 64)
					total += v
				}
			}
			if total < 5 || total > 7 {
				t.Fatalf("%.1f s of output, want 6:\n%s", total, pl)
			}
			segs, _ := filepath.Glob(filepath.Join(dir, "seg*.ts"))
			if len(segs) < 2 {
				t.Fatalf("segments: %v", segs)
			}
		})
	}
}

// A real IPTV channel, fetched by this process and read by FFmpeg from its
// pipe. With a launcher (the server's program), FFmpeg is confined as by the
// server: Landlock and seccomp without the network, or the media service.
//
//	PROTOFLIX_LIVE_FFMPEG=<ffmpeg> PROTOFLIX_IPTV_URL=<http(s) channel> \
//	  [PROTOFLIX_LIVE_LAUNCHER=<protoflix>] [PROTOFLIX_MEDIA_SERVICE=<socket>] go test -run TestIPTVHere
func TestIPTVHere(t *testing.T) {
	ff, src := os.Getenv("PROTOFLIX_LIVE_FFMPEG"), os.Getenv("PROTOFLIX_IPTV_URL")
	if ff == "" || src == "" {
		t.Skip("PROTOFLIX_LIVE_FFMPEG and PROTOFLIX_IPTV_URL not set")
	}
	if launcher := os.Getenv("PROTOFLIX_LIVE_LAUNCHER"); launcher != "" {
		if err := mediaexec.Configure(launcher); err != nil {
			t.Fatal(err)
		}
		if socket := os.Getenv("PROTOFLIX_MEDIA_SERVICE"); socket != "" {
			mediaexec.UseService(socket)
		}
	}
	seconds := 20
	if s, err := strconv.Atoi(os.Getenv("PROTOFLIX_IPTV_SECONDS")); err == nil && s > 0 {
		seconds = s
	}
	dir := t.TempDir()
	p, err := FFmpegRunner{Path: ff}.Start(context.Background(), StreamSpec{InputURL: src, Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.Done():
		t.Fatalf("ended early: %v", p.Err())
	case <-time.After(time.Duration(seconds) * time.Second):
	}
	p.Stop()
	pl, _ := os.ReadFile(filepath.Join(dir, PlaylistName))
	segs, _ := filepath.Glob(filepath.Join(dir, "seg*.ts"))
	t.Logf("%d segments after %d s; playlist:\n%s", len(segs), seconds, pl)
	if len(segs) < 2 {
		t.Fatal("no output")
	}
}

// Stopping a stream stops FFmpeg and the fetch, a live source still sending.
func TestFFmpegFeedStops(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not found")
	}
	cmd := exec.Command(ff, "-nostdin", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=s=160x120:r=25",
		"-t", "2", "-c:v", "mpeg2video", "-f", "mpegts", "-")
	chunk, err := cmd.Output()
	if err != nil {
		t.Skipf("this ffmpeg cannot make the test stream: %v", err)
	}
	gone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(gone)
		for {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	p, err := FFmpegRunner{Path: ff}.Start(context.Background(), StreamSpec{InputURL: srv.URL + "/live.ts", Dir: dir, AllowLocal: true})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, PlaylistName)); err == nil {
			break
		}
		if time.Now().After(deadline) {
			p.Stop()
			t.Fatal("no playlist")
		}
		time.Sleep(100 * time.Millisecond)
	}
	p.Stop()
	if err := p.Err(); err != nil {
		t.Fatalf("stopped stream: %v", err)
	}
	select {
	case <-gone:
	case <-time.After(10 * time.Second):
		t.Fatal("the source is still being read")
	}
}
