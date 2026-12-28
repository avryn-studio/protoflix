package mediaexec

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/appbox"
)

// Where the container cannot hold an engine, engines run plainly and the reason
// comes back for the log.
func TestCheckGivesUpPlainly(t *testing.T) {
	where, err := exec.LookPath("where.exe") // a program that is no launcher
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { current.Store(nil); _ = appbox.Unregister(EngineContainer) })
	if err := Configure(where); err != nil {
		t.Fatal(err)
	}
	if !Configured() {
		t.Fatal("not configured")
	}
	if err := Check("", filepath.Join(t.TempDir(), "absent.exe")); err != nil || !Configured() {
		t.Errorf("no engine at all: %v", err)
	}
	if err := Check(where); err == nil || Configured() {
		t.Errorf("a launcher that launches nothing: %v, configured %v", err, Configured())
	}
	cmd := exec.Command(where, "x")
	Confine(cmd, false)
	if cmd.Path != where || cmd.SysProcAttr != nil {
		t.Errorf("still through the launcher: %v", cmd.Args)
	}
}

func TestScratchOfServersThatAreGone(t *testing.T) {
	root, err := os.MkdirTemp("", "scratch-") // held by this process to its end: not t.TempDir
	if err != nil {
		t.Fatal(err)
	}
	mine, gone, starting := filepath.Join(root, scratchPrefix+"1"), filepath.Join(root, scratchPrefix+"2"), filepath.Join(root, scratchPrefix+"3")
	for _, d := range []string{mine, gone, starting} {
		if err := os.MkdirAll(filepath.Join(d, "NVIDIA"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keepScratch(mine)
	before := time.Now().Add(-2 * time.Hour)
	for _, d := range []string{mine, gone} {
		if err := os.Chtimes(d, before, before); err != nil {
			t.Fatal(err)
		}
	}
	keepScratch(starting) // another server starts
	for d, want := range map[string]bool{mine: true, gone: false, starting: true} {
		if _, err := os.Stat(d); (err == nil) != want {
			t.Errorf("%s: %v", filepath.Base(d), err)
		}
	}
}

func TestConfineOnWindows(t *testing.T) {
	bin := t.TempDir()
	program := filepath.Join(bin, "ffmpeg.exe")
	if err := os.WriteFile(program, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	program, err := filepath.EvalSymlinks(program)
	if err != nil {
		t.Fatal(err)
	}
	current.Store(&config{launcher: `C:\pf\protoflix-engine.exe`, scratch: t.TempDir()})
	t.Cleanup(func() { current.Store(nil) })
	film, err := os.Open(program)
	if err != nil {
		t.Fatal(err)
	}
	defer film.Close()
	t.Setenv("PROTOFLIX_SECRET", "x")
	for _, network := range []bool{false, true} {
		cmd := exec.Command(program, "-i", "fd:", "--net")
		if err := Give(cmd, film); err != nil {
			t.Fatal(err)
		}
		Confine(cmd, network)
		cut := slices.Index(cmd.Args, "--")
		if cmd.Path != `C:\pf\protoflix-engine.exe` || cut < 0 || !slices.Equal(cmd.Args[cut+1:], []string{program, "-i", "fd:", "--net"}) {
			t.Fatalf("%s %v", cmd.Path, cmd.Args)
		}
		ours := cmd.Args[:cut]
		if slices.Contains(ours, "--net") != network {
			t.Errorf("network %v: %v", network, ours)
		}
		if i := slices.Index(ours, "--handle"); i < 0 || ours[i+1] != strconv.FormatUint(uint64(film.Fd()), 10) {
			t.Errorf("the film is not handed over: %v", ours)
		}
		if cmd.Dir != current.Load().scratch || strings.Contains(strings.Join(cmd.Env, " "), "SECRET") || len(cmd.Env) == 0 {
			t.Errorf("in %q with %v", cmd.Dir, cmd.Env)
		}
	}
}

// What the container costs at each start. PROTOFLIX_BENCH_FFMPEG is the
// program, PROTOFLIX_BENCH_LAUNCHERS the launchers, separated by semicolons:
//
//	go test -run TestLauncherCost -v ./internal/platform/mediaexec
func TestLauncherCost(t *testing.T) {
	ff, launchers := os.Getenv("PROTOFLIX_BENCH_FFMPEG"), os.Getenv("PROTOFLIX_BENCH_LAUNCHERS")
	if ff == "" || launchers == "" {
		t.Skip("PROTOFLIX_BENCH_FFMPEG and PROTOFLIX_BENCH_LAUNCHERS not set")
	}
	t.Cleanup(func() { current.Store(nil); _ = appbox.Unregister(EngineContainer) })
	ways := append([]string{""}, strings.Split(launchers, ";")...)
	took := map[string][]time.Duration{}
	dir := t.TempDir()
	for i := range 31 { // one after the other, so that what else runs weighs on all
		for _, way := range ways {
			current.Store(nil)
			if way != "" {
				c := &config{launcher: way, scratch: dir}
				if err := c.registerEngines(); err != nil {
					t.Fatal(err)
				}
				current.Store(c)
			}
			cmd := exec.Command(ff, "-hide_banner", "-version")
			cmd.Dir, cmd.Env = dir, []string{"SystemRoot=" + os.Getenv("SystemRoot")}
			Confine(cmd, false)
			start := time.Now()
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s: %v\n%s", way, err, out)
			}
			if i > 0 { // the first reads the programs from the disk
				took[way] = append(took[way], time.Since(start))
			}
		}
	}
	for _, way := range ways {
		slices.Sort(took[way])
		t.Logf("%q: median %v, from %v to %v", way, took[way][15], took[way][0], took[way][29])
	}
}
