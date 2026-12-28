//go:build windows

package ffmpeg

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/mediaanalysis/ffprobe"
	"protoflix/server/internal/modules/sandbox"
	"protoflix/server/internal/platform/appbox"
	"protoflix/server/internal/platform/mediaexec"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
)

const confinedTests = "PROTOFLIX_TEST_CONFINED"

// The test binary stands for the launcher. With PROTOFLIX_TEST_CONFINED=1 every
// test of the package runs its engines confined, as the server does.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "module-exec" {
		os.Exit(sandbox.Main(os.Args[2:], os.Stderr))
	}
	if os.Getenv(confinedTests) == "1" {
		self, err := os.Executable()
		if err == nil {
			err = mediaexec.Configure(self)
		}
		if err == nil {
			ff, _ := exec.LookPath("ffmpeg")
			probe, _ := exec.LookPath("ffprobe")
			err = mediaexec.Check(ff, probe)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "not confined:", err)
			os.Exit(1)
		}
	}
	code := m.Run()
	if mediaexec.Configured() {
		_ = appbox.Unregister(mediaexec.EngineContainer)
	}
	os.Exit(code)
}

// inAConfinedProcess runs the calling test again where engines are confined:
// mediaexec.Configure is for a whole process.
func inAConfinedProcess(t *testing.T) bool {
	t.Helper()
	tools(t)
	if mediaexec.Configured() {
		return true
	}
	cmd := exec.Command(os.Args[0], "-test.run", "^"+t.Name()+"$", "-test.v", "-test.timeout", "100s")
	cmd.Env = append(os.Environ(), confinedTests+"=1")
	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)
	if err != nil {
		t.Error(err)
	}
	return false
}

func shortFilm(t *testing.T, ff, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(ff, "-nostdin", "-v", "error", "-f", "lavfi", "-t", "4", "-i", "testsrc2=size=320x240:rate=24",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "48", "-pix_fmt", "yuv420p", "-y", path).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// A confined engine reads the film it is handed, whatever its name, and opens
// neither another file nor the network.
func TestConfinedEngines(t *testing.T) {
	if !inAConfinedProcess(t) {
		return
	}
	ff, probe := tools(t)
	src := t.TempDir()
	rel := "Été à la mer (2026) 映画/" + strings.Repeat("long-", 30) + "/" + strings.Repeat("long-", 30) + "/l'été.mkv"
	film := filepath.Join(src, filepath.FromSlash(rel))
	shortFilm(t, ff, filepath.Join(src, "film.mkv"))
	if err := os.MkdirAll(filepath.Dir(film), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(src, "film.mkv"), film); err != nil {
		t.Fatal(err)
	}
	root, err := storage.OpenRoot(src)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx := context.Background()
	a, err := ffprobe.New(ctx, probe).Probe(ctx, root, rel)
	if err != nil || len(a.Streams) != 1 {
		t.Fatalf("ffprobe: %+v %v", a, err)
	}
	spec := transcoding.Spec{Root: src, RelPath: rel}
	run := func(before, after []string) (string, string, error) {
		cmd, done, err := command(ctx, ff, spec, before, after)
		if err != nil {
			t.Fatal(err)
		}
		defer done()
		cmd.Dir, cmd.Env = t.TempDir(), environment()
		setProcessOptions(cmd)
		out, err := cmd.CombinedOutput()
		return cmd.Dir, string(out), err
	}
	quiet := []string{"-nostdin", "-v", "error"}
	dir, out, err := run(quiet, []string{"-c", "copy", "-f", "hls", "out.m3u8"})
	if err != nil {
		t.Fatalf("conversion: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "out.m3u8")); err != nil {
		t.Error(err)
	}
	// Another file, by its path; then this machine, by the network.
	other := filepath.Join(src, "other.mkv")
	shortFilm(t, ff, other)
	if _, out, err := run(append(quiet, "-i", other), []string{"-f", "null", "-"}); err == nil || !strings.Contains(out, "ermission denied") {
		t.Errorf("a file outside its folder: %v\n%s", err, out)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	reached := make(chan struct{}, 1)
	go func() {
		if c, err := l.Accept(); err == nil {
			c.Close()
			reached <- struct{}{}
		}
	}()
	if _, out, err := run(append(quiet, "-timeout", "3000000", "-i", "tcp://"+l.Addr().String()), []string{"-f", "null", "-"}); err == nil {
		t.Errorf("the network: %s", out)
	}
	select {
	case <-reached:
		t.Error("a connection came")
	default:
	}
	if _, out, err := run(quiet, []string{"-c", "copy", "-y", filepath.Join(src, "written.mkv")}); err == nil {
		t.Errorf("written outside its folder: %s", out)
	}
}

// What a reserve relies on: an engine already running gets another file in the
// place of its descriptor 3. Several times: another of its threads may open
// something at that moment. It waits here for a first film on its standard input
// before it opens the second.
func TestSwapTheFileOfARunningEngine(t *testing.T) {
	if !inAConfinedProcess(t) {
		return
	}
	ff, _ := tools(t)
	src := t.TempDir()
	first, second := filepath.Join(src, "first.mkv"), filepath.Join(src, "second.mkv")
	shortFilm(t, ff, first)
	shortFilm(t, ff, second)
	data, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		dir := t.TempDir()
		args := append([]string{"-v", "error"}, mediaexec.PipeInputArgs()...)
		args = append(append(args, mediaexec.InputArgs(ff)...), "-map", "0:v", "-map", "1:v", "-c", "copy", "-y", "out.mkv")
		cmd := exec.CommandContext(ctx, ff, args...)
		cmd.Dir, cmd.Env = dir, environment()
		var stderr strings.Builder
		cmd.Stderr = &stderr
		ctl, err := newReserveControl(cmd)
		if err != nil {
			t.Fatal(err)
		}
		setProcessOptions(cmd)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond) // it waits by then
		if err := mediaexec.Swap(cmd, ctl.empty); err != nil {
			t.Fatalf("%d, the rehearsal: %v", i, err)
		}
		f, err := os.Open(second)
		if err != nil {
			t.Fatal(err)
		}
		err = ctl.send(data, f)
		f.Close()
		if err != nil {
			t.Fatalf("%d: %v", i, err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatalf("%d: %v\n%s", i, err, stderr.String())
		}
		cancel()
		if info, err := os.Stat(filepath.Join(dir, "out.mkv")); err != nil || info.Size() < int64(len(data))*3/2 {
			t.Errorf("%d: %v %v", i, info, err)
		}
	}
}

// A reserve gets its film in the place of an empty file.
func TestConfinedReserveOnARealCard(t *testing.T) {
	if !inAConfinedProcess(t) {
		return
	}
	ff, _ := tools(t)
	src, root := t.TempDir(), t.TempDir()
	shortFilm(t, ff, filepath.Join(src, "film.mkv"))
	spec := transcoding.Spec{Root: src, RelPath: "film.mkv"}
	for i := range 5 {
		r, err := startReserve(ff, root)
		if err != nil {
			t.Fatal(err)
		}
		<-r.ready
		if !r.ok {
			r.discard()
			if i == 0 {
				t.Skip("no Nvidia card, or an FFmpeg without reserves")
			}
			t.Fatal("not ready")
		}
		dir := filepath.Join(root, fmt.Sprint(i))
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := r.moveInto(dir); err != nil {
			r.discard()
			t.Fatal(err)
		}
		var stderr strings.Builder
		r.stderr.set(&stderr)
		began := time.Now()
		f, err := r.send(spec, ff, []string{"-nostdin", "-v", "error", "-hwaccel", "cuda", "-hwaccel_output_format", "cuda"},
			[]string{"-c:v", "h264_nvenc", "-y", "out.mp4"}, nil)
		if err != nil {
			r.discard()
			t.Fatal(err)
		}
		f.Close()
		if err := r.cmd.Wait(); err != nil {
			t.Fatalf("%v\n%s", err, stderr.String())
		}
		t.Logf("converted in %v", time.Since(began))
		if info, err := os.Stat(filepath.Join(dir, "out.mp4")); err != nil || info.Size() == 0 {
			t.Errorf("%v %v", info, err)
		}
		r.cancel()
	}
}

// Once a cancelled engine has been waited for, it is gone: its folder, where it
// was writing, can be deleted at once.
func TestCancelledEngineLeavesItsFolder(t *testing.T) {
	if !inAConfinedProcess(t) {
		return
	}
	ff, _ := tools(t)
	for i := range 15 {
		dir, err := os.MkdirTemp(t.TempDir(), "job-")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cmd := exec.CommandContext(ctx, ff, "-v", "error", "-re", "-f", "lavfi", "-i", "testsrc2=s=1280x720:r=25", "-c:v", "libx264", "-preset", "ultrafast", "-y", "out.mkv")
		cmd.Dir, cmd.Env = dir, environment()
		setProcessOptions(cmd)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(filepath.Join(dir, "out.mkv")); err == nil {
				break
			}
		}
		cancel()
		_ = cmd.Wait()
		if err := os.RemoveAll(dir); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
}
