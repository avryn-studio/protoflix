//go:build linux

package mediaexec

import (
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestMain lets this test binary play the client, as "protoflix media-run" does.
func TestMain(m *testing.M) {
	if s := os.Getenv("MEDIAEXEC_TEST_CLIENT"); s != "" {
		os.Exit(RunVia(s, os.Args[1], os.Args[2:]))
	}
	os.Exit(m.Run())
}

func startService(t *testing.T, o ServiceOptions) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "media.sock")
	l, err := Listen(sock, -1)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go Serve(ctx, l, o) //nolint:errcheck
	return sock
}

func client(sock, program string, args ...string) *exec.Cmd {
	c := exec.Command(os.Args[0], append([]string{program}, args...)...)
	c.Env = []string{"MEDIAEXEC_TEST_CLIENT=" + sock}
	return c
}

func TestRunThroughTheService(t *testing.T) {
	// Not dumpable, as the real service: the engine still enters its folder.
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Prctl(unix.PR_SET_DUMPABLE, 1, 0, 0, 0) })
	sock := startService(t, ServiceOptions{Programs: map[string]string{"sh": "/bin/sh"}})
	dir := t.TempDir()
	in := filepath.Join(t.TempDir(), "entrée")
	if err := os.WriteFile(in, []byte("le film"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c := client(sock, "sh", "-c", `cat <&3 > copie; printf sortie; printf erreur >&2; exit 7`)
	c.Dir = dir
	c.ExtraFiles = []*os.File{f}
	var stdout, stderr strings.Builder
	c.Stdout, c.Stderr = &stdout, &stderr
	err = c.Run()
	if code := c.ProcessState.ExitCode(); code != 7 {
		t.Fatalf("exit %d (%v), stderr %q", code, err, stderr.String())
	}
	if stdout.String() != "sortie" || !strings.Contains(stderr.String(), "erreur") {
		t.Errorf("%q %q", stdout.String(), stderr.String())
	}
	if b, err := os.ReadFile(filepath.Join(dir, "copie")); err != nil || string(b) != "le film" {
		t.Errorf("written in its folder from descriptor 3: %q %v", b, err)
	}
}

// Without an input file, descriptor 3 is whatever Go opened first: its
// processor limit (cpu.max) as a rule, the socket to the service when it could
// not read that limit (a named network mounted on the host is enough). Neither
// is an input: the run goes through, and the engine gets nothing.
func TestNoInputWhateverDescriptor3Is(t *testing.T) {
	sock := startService(t, ServiceOptions{Programs: map[string]string{"sh": "/bin/sh"}})
	for _, godebug := range []string{"", "containermaxprocs=0,updatemaxprocs=0"} {
		c := client(sock, "sh", "-c", `if [ -e /proc/$$/fd/3 ]; then readlink /proc/$$/fd/3; else echo rien; fi; exit 7`)
		c.Env = append(c.Env, "GODEBUG="+godebug)
		var stdout, stderr strings.Builder
		c.Stdout, c.Stderr = &stdout, &stderr
		_ = c.Run()
		if code := c.ProcessState.ExitCode(); code != 7 || strings.TrimSpace(stdout.String()) != "rien" {
			t.Errorf("GODEBUG=%q: exit %d, descriptor 3 %q, stderr %q", godebug, code, stdout.String(), stderr.String())
		}
	}
}

func TestOnlyKnownPrograms(t *testing.T) {
	sock := startService(t, ServiceOptions{Programs: map[string]string{"sh": "/bin/sh"}})
	c := client(sock, "/bin/sh", "-c", "exit 0")
	var stderr strings.Builder
	c.Stderr = &stderr
	_ = c.Run()
	if c.ProcessState.ExitCode() == 0 || !strings.Contains(stderr.String(), "unknown program") {
		t.Errorf("%d %q", c.ProcessState.ExitCode(), stderr.String())
	}
}

func TestRefusedCaller(t *testing.T) {
	sock := startService(t, ServiceOptions{Programs: map[string]string{"sh": "/bin/sh"}, AllowUIDs: []int{os.Getuid() + 12345}})
	c := client(sock, "sh", "-c", "exit 0")
	var stderr strings.Builder
	c.Stderr = &stderr
	_ = c.Run()
	if c.ProcessState.ExitCode() == 0 || !strings.Contains(stderr.String(), "not allowed") {
		t.Errorf("%d %q", c.ProcessState.ExitCode(), stderr.String())
	}
}

// pidOf waits for the engine to write its pid.
func pidOf(t *testing.T, dir string) int {
	t.Helper()
	for range 200 {
		if b, err := os.ReadFile(filepath.Join(dir, "pid")); err == nil && len(b) > 0 {
			var pid int
			for _, ch := range strings.TrimSpace(string(b)) {
				pid = pid*10 + int(ch-'0')
			}
			return pid
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no pid")
	return 0
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestSignalsReachTheEngine(t *testing.T) {
	sock := startService(t, ServiceOptions{Programs: map[string]string{"sh": "/bin/sh"}})
	dir := t.TempDir()
	c := client(sock, "sh", "-c", `echo $$ > pid; trap 'echo fin > fin; exit 3' TERM; while :; do sleep 0.05; done`)
	c.Dir = dir
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	pid := pidOf(t, dir)
	state := func() string {
		b, _ := os.ReadFile("/proc/" + itoa(pid) + "/stat")
		f := strings.Fields(string(b))
		if len(f) > 2 {
			return f[2]
		}
		return ""
	}
	_ = c.Process.Signal(syscall.SIGTSTP)
	waitFor(t, func() bool { return state() == "T" }, "paused")
	_ = c.Process.Signal(syscall.SIGCONT)
	waitFor(t, func() bool { return state() != "T" }, "resumed")
	_ = c.Process.Signal(syscall.SIGTERM)
	_ = c.Wait()
	if b, _ := os.ReadFile(filepath.Join(dir, "fin")); strings.TrimSpace(string(b)) != "fin" {
		t.Error("the engine did not get its SIGTERM")
	}
	if c.ProcessState.ExitCode() != 3 {
		t.Errorf("exit %d", c.ProcessState.ExitCode())
	}
}

func TestEngineGoesWithItsCaller(t *testing.T) {
	sock := startService(t, ServiceOptions{Programs: map[string]string{"sh": "/bin/sh"}})
	dir := t.TempDir()
	c := client(sock, "sh", "-c", `echo $$ > pid; while :; do sleep 0.05; done`)
	c.Dir = dir
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	pid := pidOf(t, dir)
	_ = c.Process.Kill()
	_ = c.Wait()
	waitFor(t, func() bool { return !alive(pid) || zombie(pid) }, "engine killed")
}

func TestPriorityFollowsTheCaller(t *testing.T) {
	sock := startService(t, ServiceOptions{Programs: map[string]string{"sh": "/bin/sh"}})
	dir := t.TempDir()
	c := client(sock, "sh", "-c", `echo $$ > pid; while :; do sleep 0.05; done`)
	c.Dir = dir
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Process.Kill(); _ = c.Wait() }()
	pid := pidOf(t, dir)
	if err := syscall.Setpriority(syscall.PRIO_PROCESS, c.Process.Pid, 10); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		p, err := syscall.Getpriority(syscall.PRIO_PROCESS, pid)
		return err == nil && 20-p == 10
	}, "nice 10")
}

func TestUnreachableService(t *testing.T) {
	c := client(filepath.Join(t.TempDir(), "absent.sock"), "sh")
	var stderr strings.Builder
	c.Stderr = &stderr
	_ = c.Run()
	if c.ProcessState.ExitCode() != 125 || !strings.Contains(stderr.String(), "unreachable") {
		t.Errorf("%d %q", c.ProcessState.ExitCode(), stderr.String())
	}
}

func TestBadPeerMessages(t *testing.T) {
	sock := startService(t, ServiceOptions{Programs: map[string]string{"sh": "/bin/sh"}})
	for _, raw := range [][]byte{{0xff, 0xff, 0xff, 0xff}, {0, 0, 0, 3, 'n', 'o', 'n'}, {0, 0}} {
		c, err := net.Dial("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = c.Write(raw)
		if uc, ok := c.(*net.UnixConn); ok {
			_ = uc.CloseWrite()
		}
		_ = c.SetReadDeadline(time.Now().Add(12 * time.Second))
		_, _ = io.ReadAll(c)
		c.Close()
	}
	// Still answering.
	c := client(sock, "sh", "-c", "exit 4")
	_ = c.Run()
	if c.ProcessState.ExitCode() != 4 {
		t.Errorf("%d", c.ProcessState.ExitCode())
	}
}

func itoa(n int) string { return fmtInt(n) }

func fmtInt(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func zombie(pid int) bool {
	b, err := os.ReadFile("/proc/" + fmtInt(pid) + "/stat")
	if err != nil {
		return true
	}
	f := strings.Fields(string(b))
	return len(f) > 2 && f[2] == "Z"
}

func waitFor(t *testing.T, ok func() bool, what string) {
	t.Helper()
	for range 400 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("never %s", what)
}

// A caller it does not allow is refused at once, before it sends anything:
// it never holds one of the slots, which are for the server's engines.
func TestRefusedBeforeASlot(t *testing.T) {
	sock := startService(t, ServiceOptions{Programs: map[string]string{"sh": "/bin/sh"}, AllowUIDs: []int{os.Getuid() + 12345}})
	var held []net.Conn
	defer func() {
		for _, c := range held {
			c.Close()
		}
	}()
	for range maxRuns + 4 {
		c, err := net.Dial("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		var out outcome
		if _, err := readMessage(c.(*net.UnixConn), &out, 0); err != nil || out.Error != "not allowed" {
			t.Fatalf("silent caller: %+v %v", out, err)
		}
	}
}
