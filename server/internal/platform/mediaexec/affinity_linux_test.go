//go:build linux

package mediaexec

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// allowed runs a shell under StartOn and gives the processors it may use.
func allowed(t *testing.T, cpus []int) string {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", "grep Cpus_allowed_list /proc/self/status")
	var out strings.Builder
	cmd.Stdout = &out
	// As the engines: Pdeathsig ties the child to the thread that starts it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := StartOn(cmd, cpus); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(out.String()), "Cpus_allowed_list:"))
}

func TestStartOn(t *testing.T) {
	var mine unix.CPUSet
	if err := unix.SchedGetaffinity(0, &mine); err != nil || mine.Count() < 2 {
		t.Skip("needs two processors")
	}
	var first []int
	for c := 0; c < 1024 && len(first) < 1; c++ {
		if mine.IsSet(c) {
			first = append(first, c)
		}
	}
	all := allowed(t, nil)
	if got, want := allowed(t, first), strconv.Itoa(first[0]); got != want {
		t.Errorf("on %v: %q, want %q", first, got, want)
	}
	// This thread, and the next start, are given everything back.
	if got := allowed(t, nil); got != all {
		t.Errorf("after: %q, want %q", got, all)
	}
	var now unix.CPUSet
	if err := unix.SchedGetaffinity(0, &now); err != nil || now != mine {
		t.Errorf("this thread kept %d processors, had %d", now.Count(), mine.Count())
	}
	// A processor this process may not use is ignored: no narrowing to nothing.
	if got := allowed(t, []int{1023}); got != all {
		t.Errorf("unusable processor: %q, want %q", got, all)
	}
}

func TestCallerCPUs(t *testing.T) {
	var mine unix.CPUSet
	if err := unix.SchedGetaffinity(0, &mine); err != nil || mine.Count() < 2 {
		t.Skip("needs two processors")
	}
	var one int
	for one = 0; !mine.IsSet(one); one++ {
	}
	cmd := exec.Command("/bin/sleep", "5")
	if err := StartOn(cmd, []int{one}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	if got := callerCPUs(cmd.Process.Pid); len(got) != 1 || got[0] != one {
		t.Errorf("caller kept on %d: %v", one, got)
	}
	free := exec.Command("/bin/sleep", "5")
	if err := free.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = free.Process.Kill(); _ = free.Wait() }()
	if got := callerCPUs(free.Process.Pid); got != nil {
		t.Errorf("caller with every processor: %v", got)
	}
}

// Through the media service, the engine runs where its caller was started.
func TestServiceEngineFollowsTheCallersCPUs(t *testing.T) {
	var mine unix.CPUSet
	if err := unix.SchedGetaffinity(0, &mine); err != nil || mine.Count() < 2 {
		t.Skip("needs two processors")
	}
	var one int
	for one = 0; !mine.IsSet(one); one++ {
	}
	sock := startService(t, ServiceOptions{Programs: map[string]string{"sh": "/bin/sh"}})
	run := func(cpus []int) string {
		dir := t.TempDir()
		c := client(sock, "sh", "-c", `grep Cpus_allowed_list /proc/self/status > cpus`)
		c.Dir = dir
		if err := StartOn(c, cpus); err != nil {
			t.Fatal(err)
		}
		if err := c.Wait(); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(filepath.Join(dir, "cpus"))
		return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(b)), "Cpus_allowed_list:"))
	}
	if got := run([]int{one}); got != strconv.Itoa(one) {
		t.Errorf("caller on %d: engine on %q", one, got)
	}
	if got := run(nil); got == strconv.Itoa(one) {
		t.Errorf("caller anywhere: engine on %q", got)
	}
}
