//go:build linux && (amd64 || arm64)

package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestMain lets this test binary stand for "protoflix module-exec".
func TestMain(m *testing.M) {
	if os.Getenv("SANDBOX_TEST_LAUNCHER") == "1" {
		os.Exit(Main(os.Args[1:], os.Stderr))
	}
	if os.Getenv("SANDBOX_TEST_FILTER_ONLY") == "1" {
		runtime.LockOSThread()
		if err := limitResources(false, 0, 0); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		// Version 0: the rules of a kernel that cannot scope signals.
		if err := installFilter(Policy{}, 0, os.Getpid()); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, unix.Exec(os.Args[1], os.Args[1:], nil))
		os.Exit(1)
	}
	if os.Getenv("SANDBOX_TEST_NICE") == "1" {
		runtime.LockOSThread()
		if err := unix.Setpriority(unix.PRIO_PROCESS, 0, 15); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := limitResources(false, 0, 0); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		prio, _ := unix.Getpriority(unix.PRIO_PROCESS, 0)
		fmt.Print(20 - prio)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// A server already running lower than nice 10 (Nice=15 in its unit) starts
// its modules all the same, and they stay as low.
func TestModuleUnderALowerServerStarts(t *testing.T) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "SANDBOX_TEST_NICE=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: %s", err, err.(*exec.ExitError).Stderr)
	}
	if string(out) != "15" {
		t.Fatalf("nice %s, want 15", out)
	}
}

// The seccomp filter alone, also on a kernel without Landlock: the filter is
// written per architecture, and must not stop the Go runtime.
func TestFilterAloneOnThisArchitecture(t *testing.T) {
	f := newFixture(t)
	victim := exec.Command("sleep", "120")
	if err := victim.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { victim.Process.Kill(); victim.Wait() }()
	cmd := exec.Command(launcher(t), f.probe, "-mode", "filter", "-secret", f.secret, "-victim", fmt.Sprint(victim.Process.Pid))
	cmd.Env = []string{"SANDBOX_TEST_FILTER_ONLY=1"}
	cmd.Dir = f.dataDir
	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)
	if err != nil || !bytes.Contains(out, []byte("RESULT OK")) {
		t.Errorf("filter report not clean (%v)", err)
	}
}

type fixture struct {
	probe, secret, execDir, dataDir, socket string
}

// buildProbe compiles the hostile module, unless SANDBOX_PROBE names a binary:
// a target machine has the test binary and the probe, and no compiler.
func buildProbe(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("SANDBOX_PROBE"); p != "" {
		return p
	}
	out := filepath.Join(t.TempDir(), "probe")
	cmd := exec.Command("go", "build", "-o", out, "./testdata/probe")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build probe: %v\n%s", err, b)
	}
	return out
}

func requireLandlock(t *testing.T) {
	t.Helper()
	if _, err := landlockABI(); err != nil {
		t.Skipf("no usable Landlock here: %v", err)
	}
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	f := fixture{
		secret:  filepath.Join(root, "secret"),
		execDir: filepath.Join(root, "module", "bin"),
		dataDir: filepath.Join(root, "module", "data"),
		socket:  filepath.Join(root, "outside.sock"),
	}
	for _, d := range []string{f.secret, f.execDir, f.dataDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(f.secret, "protoflix.db"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	bin, err := os.ReadFile(buildProbe(t))
	if err != nil {
		t.Fatal(err)
	}
	f.probe = filepath.Join(f.execDir, "probe")
	if err := os.WriteFile(f.probe, bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.execDir, "resource"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func launcher(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return self
}

// attack runs the hostile module and returns its report.
func attack(t *testing.T, f fixture, p Policy) (string, error) {
	t.Helper()
	l, err := net.Listen("unix", f.socket)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	victim := exec.Command("sleep", "120")
	if err := victim.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { victim.Process.Kill(); victim.Wait() }()

	parent, child, err := channel()
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	go func() {
		r := bufio.NewReader(parent)
		if _, err := r.ReadString('\n'); err == nil {
			fmt.Fprintln(parent, "pong")
		}
	}()

	args := append(p.args(), "--", f.probe, "-secret", f.secret, "-socket", f.socket, "-victim", fmt.Sprint(victim.Process.Pid))
	if p.Network {
		args = append(args, "-net")
	}
	if p.OwnProc {
		args = append(args, "-own-proc")
	}
	if p.UnixPackets {
		args = append(args, "-unix-packets")
	}
	cmd := exec.Command(launcher(t), args...)
	cmd.Env = []string{"SANDBOX_TEST_LAUNCHER=1", "SECRET_ENV=must-not-reach-the-module"}
	// A descriptor on the base left open by mistake must not reach the module.
	leak, err := os.Open(filepath.Join(f.secret, "protoflix.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer leak.Close()
	cmd.ExtraFiles = []*os.File{child, leak}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	child.Close()
	return out.String(), err
}

func checkIntact(t *testing.T, f fixture, before os.FileInfo) {
	t.Helper()
	db := filepath.Join(f.secret, "protoflix.db")
	b, err := os.ReadFile(db)
	if err != nil {
		t.Fatalf("base gone: %v", err)
	}
	if string(b) != "secret" {
		t.Errorf("base changed: %q", b)
	}
	after, err := os.Stat(db)
	if err != nil {
		t.Fatal(err)
	}
	if after.Mode() != before.Mode() || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("base metadata changed: %v %v -> %v %v", before.Mode(), before.ModTime(), after.Mode(), after.ModTime())
	}
}

func runAttack(t *testing.T, p func(fixture) Policy) {
	requireLandlock(t)
	f := newFixture(t)
	before, err := os.Stat(filepath.Join(f.secret, "protoflix.db"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := attack(t, f, p(f))
	t.Log(out)
	if err != nil || !strings.Contains(out, "RESULT OK") {
		t.Errorf("attack report not clean (%v)", err)
	}
	checkIntact(t, f, before)
}

func TestHostileModuleStaysConfined(t *testing.T) {
	runAttack(t, func(f fixture) Policy { return Policy{ExecDir: f.execDir, DataDir: f.dataDir} })
}

// The rule used on kernels without Landlock's signal scope.
func TestSignalFilterStaysConfined(t *testing.T) {
	runAttack(t, func(f fixture) Policy { return Policy{ExecDir: f.execDir, DataDir: f.dataDir, SignalFilter: true} })
}

// Debian 12 (Landlock 2) and Ubuntu 22.04 (Landlock 1): Landlock without its
// control of truncation, which the filter makes up for (audit V1, zone 12.1).
// The launcher is held to each version, on a kernel that has the last.
func TestOlderLandlockStaysConfined(t *testing.T) {
	for _, abi := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("version %d", abi), func(t *testing.T) {
			runAttack(t, func(f fixture) Policy { return Policy{ExecDir: f.execDir, DataDir: f.dataDir, LandlockABI: abi} })
		})
		t.Run(fmt.Sprintf("version %d, CUDA", abi), func(t *testing.T) {
			runAttack(t, func(f fixture) Policy {
				return Policy{ExecDir: f.execDir, DataDir: f.dataDir, LandlockABI: abi, OwnProc: true}
			})
		})
	}
}

func TestRulesetHandlesOnlyWhatTheVersionKnows(t *testing.T) {
	if h := handledRights(1); h&(fsRefer|fsTruncate|fsIoctlDev) != 0 || h&fsWrite == 0 {
		t.Errorf("version 1: %#x", h)
	}
	if h := handledRights(2); h&fsRefer == 0 || h&fsTruncate != 0 {
		t.Errorf("version 2: %#x", h)
	}
	if h := handledRights(5); h&(fsTruncate|fsIoctlDev) != fsTruncate|fsIoctlDev {
		t.Errorf("version 5: %#x", h)
	}
}

// An engine on an Nvidia card: its own /proc and SEQPACKET sockets, for CUDA,
// and nothing more of the server's.
func TestCUDAEngineStaysConfined(t *testing.T) {
	runAttack(t, func(f fixture) Policy { return Policy{ExecDir: f.execDir, DataDir: f.dataDir, OwnProc: true} })
}

// An engine that decodes through a local daemon (p6-av1d): SEQPACKET sockets,
// and neither its own /proc nor anything else CUDA needs.
func TestDaemonDecoderStaysConfined(t *testing.T) {
	runAttack(t, func(f fixture) Policy { return Policy{ExecDir: f.execDir, DataDir: f.dataDir, UnixPackets: true} })
}

func TestNetworkModuleKeepsFilesConfined(t *testing.T) {
	runAttack(t, func(f fixture) Policy { return Policy{ExecDir: f.execDir, DataDir: f.dataDir, Network: true} })
}

func TestPolicyRefusesOverlapsAndRoot(t *testing.T) {
	for _, p := range []Policy{
		{ExecDir: "/m", DataDir: "/m/data"},
		{ExecDir: "/m/bin", DataDir: "/m"},
		{ExecDir: "/m", DataDir: "/m"},
		{ExecDir: "relative", DataDir: "/d"},
		{ExecDir: "/m", DataDir: "/d", ReadOnly: []string{"/"}},
	} {
		if err := p.Validate(); err == nil {
			t.Errorf("%+v was accepted", p)
		}
	}
	if err := (Policy{ExecDir: "/m/bin", DataDir: "/m/data"}).Validate(); err != nil {
		t.Errorf("a good policy was refused: %v", err)
	}
}

func TestProgramOutsideExecDirIsRefused(t *testing.T) {
	f := newFixture(t)
	cmd := exec.Command(launcher(t), "-exec-dir", f.execDir, "-data", f.dataDir, "--", "/bin/true")
	cmd.Env = []string{"SANDBOX_TEST_LAUNCHER=1"}
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != ExitUnavailable {
		t.Fatalf("got %v, %s", err, out)
	}
}

func supervisor(t *testing.T, f fixture, mode string) *Supervisor {
	t.Helper()
	return &Supervisor{
		Launcher:   launcher(t),
		Program:    f.probe,
		Args:       []string{"-mode", mode},
		Policy:     Policy{ExecDir: f.execDir, DataDir: f.dataDir},
		MinBackoff: 10 * time.Millisecond,
		MaxBackoff: 40 * time.Millisecond,
	}
}

func withLauncherEnv(t *testing.T, s *Supervisor) {
	t.Helper()
	// The supervisor clears the environment, as it must. The test binary then
	// needs another way to know it is the launcher: a wrapper script.
	wrap := filepath.Join(t.TempDir(), "launcher.sh")
	body := fmt.Sprintf("#!/bin/sh\nSANDBOX_TEST_LAUNCHER=1 exec %q \"$@\"\n", s.Launcher)
	if err := os.WriteFile(wrap, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	s.Launcher = wrap
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Criterion 7 of ADR 0024: kill -9 on a module, the server carries on and the
// module comes back.
func TestKilledModuleRestarts(t *testing.T) {
	f := newFixture(t)
	s := supervisor(t, f, "serve")
	withLauncherEnv(t, s)
	conns := make(chan net.Conn, 8)
	s.OnStart = func(c net.Conn) { conns <- c }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()

	ping := func(c net.Conn) error {
		c.SetDeadline(time.Now().Add(10 * time.Second))
		if _, err := fmt.Fprintln(c, "ping"); err != nil {
			return err
		}
		line, err := bufio.NewReader(c).ReadString('\n')
		if err == nil && line != "pong\n" {
			return fmt.Errorf("answer %q", line)
		}
		return err
	}
	first := <-conns
	if err := ping(first); err != nil {
		t.Fatalf("first process: %v", err)
	}
	if err := syscall.Kill(s.PID(), syscall.SIGKILL); err != nil {
		t.Fatalf("kill: %v", err)
	}
	second := <-conns
	if err := ping(second); err != nil {
		t.Fatalf("restarted process: %v", err)
	}
	if _, _, starts := s.Status(); starts != 2 {
		t.Errorf("%d starts, want 2", starts)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("supervisor did not stop")
	}
	if st, _, _ := s.Status(); st != StateStopped {
		t.Errorf("state %s", st)
	}
}

// Criterion 9 of ADR 0024: stopped, a module leaves no process, even one it
// started itself. Also checks that the kernel would sacrifice it first.
func TestStoppedModuleLeavesNothing(t *testing.T) {
	f := newFixture(t)
	s := supervisor(t, f, "family")
	withLauncherEnv(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()

	var pid int
	waitFor(t, "the descendant", func() bool {
		b, err := os.ReadFile(filepath.Join(f.dataDir, "child.pid"))
		if err != nil || len(b) == 0 {
			return false
		}
		_, err = fmt.Sscan(string(b), &pid)
		return err == nil
	})
	adj, err := os.ReadFile(fmt.Sprintf("/proc/%d/oom_score_adj", s.PID()))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(adj)) != "1000" {
		t.Errorf("oom_score_adj is %s", adj)
	}
	if !alive(pid) {
		t.Fatal("the descendant should be running")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("supervisor did not stop")
	}
	waitFor(t, "the descendant to die", func() bool { return !alive(pid) })
}

// alive: a killed process waiting to be reaped no longer counts.
func alive(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	_, after, ok := strings.Cut(string(b), ") ")
	return ok && !strings.HasPrefix(after, "Z")
}

func TestCrashingModuleIsGivenUp(t *testing.T) {
	f := newFixture(t)
	s := supervisor(t, f, "crash")
	withLauncherEnv(t, s)
	s.MaxCrashes = 3
	s.OnStart = func(c net.Conn) {
		fmt.Fprintln(c, "ping")
		go func() { bufio.NewReader(c).ReadString('\n'); c.Close() }()
	}
	s.Run(context.Background())
	st, reason, starts := s.Status()
	if st != StateError || starts != 3 {
		t.Errorf("state %s (%s), %d starts", st, reason, starts)
	}
}

// Where Landlock is missing, the module starts, under the filter, and the server
// knows: this is what the administrator's warning rests on.
func TestWithoutLandlockModuleRunsAndServerKnows(t *testing.T) {
	c := Current()
	if c.Files {
		t.Skip("Landlock works here")
	}
	t.Logf("reason on this machine: %s", c.Reason)
	if c.Reason == "" {
		t.Error("no reason given")
	}
	f := newFixture(t)
	victim := exec.Command("sleep", "120")
	if err := victim.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { victim.Process.Kill(); victim.Wait() }()
	p := Policy{ExecDir: f.execDir, DataDir: f.dataDir}
	args := append(p.args(), "--", f.probe, "-mode", "filter", "-secret", f.secret, "-victim", fmt.Sprint(victim.Process.Pid))
	cmd := exec.Command(launcher(t), args...)
	cmd.Env = []string{"SANDBOX_TEST_LAUNCHER=1"}
	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)
	if err != nil || !bytes.Contains(out, []byte("RESULT OK")) {
		t.Errorf("the module should run under the filter (%v)", err)
	}
	if !bytes.Contains(out, []byte("sandbox warning: ")) {
		t.Error("the launcher gave no warning")
	}
}

func TestCurrentMatchesTheKernel(t *testing.T) {
	_, err := landlockABI()
	if got := Current().Files; got != (err == nil) {
		t.Errorf("Current says %v, Landlock says %v", got, err)
	}
}

// A refusal of the launcher is final, not a crash.
func TestUnconfinableModuleNeverRuns(t *testing.T) {
	f := newFixture(t)
	marker := filepath.Join(f.dataDir, "ran")
	script := filepath.Join(f.execDir, "mod.sh")
	if err := os.WriteFile(script, fmt.Appendf(nil, "#!/bin/sh\ntouch %q\n", marker), 0o700); err != nil {
		t.Fatal(err)
	}
	s := supervisor(t, f, "")
	s.Program = "/bin/true" // outside ExecDir: the launcher must refuse
	s.Args = nil
	withLauncherEnv(t, s)
	s.Run(context.Background())
	st, reason, starts := s.Status()
	if st != StateUnavailable || !strings.Contains(reason, "outside") || starts != 1 {
		t.Errorf("state %s (%s), %d starts", st, reason, starts)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the module ran")
	}
}

// An engine keeps its VA drivers' variables (ADR 0054), when they name the
// drivers beside it or the system's, and nothing else of the caller's.
func TestEngineKeepsItsDrivers(t *testing.T) {
	f := newFixture(t)
	lib := filepath.Join(filepath.Dir(f.execDir), "lib")
	ours := filepath.Join(lib, "dri") + ":/usr/lib/x86_64-linux-gnu/dri"
	run := func(engine bool, drivers string) string {
		args := append(Policy{ExecDir: f.execDir, DataDir: f.dataDir}.args(), "--", f.probe, "-mode", "env")
		if engine {
			args = append([]string{"-engine"}, args...)
		}
		cmd := exec.Command(launcher(t), args...)
		cmd.Env = []string{"SANDBOX_TEST_LAUNCHER=1", "SECRET_ENV=must-not-reach-the-module", "LIBVA_DRIVERS_PATH=" + drivers}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	out := run(true, ours)
	if !strings.Contains(out, "LIBVA_DRIVERS_PATH="+ours+"\n") || !strings.Contains(out, "ONEVPL_SEARCH_PATH="+lib+"\n") || strings.Contains(out, "SECRET_ENV") {
		t.Errorf("engine's environment:\n%s", out)
	}
	// A release reached through a link: the program is resolved, its drivers too.
	if err := os.MkdirAll(filepath.Join(lib, "dri"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "current")
	if err := os.Symlink(filepath.Dir(f.execDir), link); err != nil {
		t.Fatal(err)
	}
	if out := run(true, filepath.Join(link, "lib", "dri")); !strings.Contains(out, "LIBVA_DRIVERS_PATH="+filepath.Join(lib, "dri")+"\n") {
		t.Errorf("drivers through a link:\n%s", out)
	}
	if out := run(true, "/tmp/elsewhere"); strings.Contains(out, "LIBVA") || strings.Contains(out, "ONEVPL") {
		t.Errorf("drivers from another folder reached the engine:\n%s", out)
	}
	if out := run(false, ours); strings.Contains(out, "LIBVA") || strings.Contains(out, "ONEVPL") {
		t.Errorf("a module got the engine's variables:\n%s", out)
	}
}

// The media service hands an engine its folder as a descriptor: the launcher
// enters it though the folders above it are closed, the engine writes there,
// and the descriptor itself does not reach it (audit V1, zone 12).
func TestDataFolderByDescriptor(t *testing.T) {
	f := newFixture(t)
	closed := filepath.Join(t.TempDir(), "closed")
	data := filepath.Join(closed, "job")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })
	run := func(execDir string) (string, error) {
		cmd := exec.Command(launcher(t), "-engine", "-exec-dir", execDir, "-data-fd", "3", "--", f.probe, "-mode", "write")
		cmd.ExtraFiles = []*os.File{dir}
		cmd.Env = []string{"SANDBOX_TEST_LAUNCHER=1"}
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	out, err := run(f.execDir)
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if strings.Contains(out, "OPEN 3") {
		t.Errorf("the folder's descriptor reached the engine:\n%s", out)
	}
	_ = os.Chmod(closed, 0o700)
	if b, err := os.ReadFile(filepath.Join(data, "written")); err != nil || string(b) != "ok" {
		t.Errorf("not written in its folder: %q %v\n%s", b, err, out)
	}
	// A folder that holds the program is refused, as by path.
	parent, err := os.Open(filepath.Dir(f.execDir))
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	dir = parent
	if out, err := run(f.execDir); err == nil || !strings.Contains(out, "overlap") {
		t.Errorf("exec folder inside the data folder: %v %s", err, out)
	}
	if err := (Policy{ExecDir: f.execDir, DataDir: f.dataDir, DataFD: 3}).Validate(); err == nil {
		t.Error("both a path and a descriptor accepted")
	}
}
