//go:build linux

package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestCgroupsUnderSystemd runs in a unit with Delegate= (see
// docs/operations: "Limites des modules"); elsewhere it is skipped:
//
//	systemd-run --wait --pipe -p Delegate="cpu memory pids" -p ProtectControlGroups=yes \
//	  -E PROTOFLIX_CGROUP_TEST=1 ./sandbox.test -test.run CgroupsUnderSystemd -test.v
func TestCgroupsUnderSystemd(t *testing.T) {
	if dir := os.Getenv("PROTOFLIX_CGROUP_CHILD"); dir != "" { // the launcher's part
		if err := joinCgroup(dir); err != nil {
			t.Fatal(err)
		}
		_ = syscall.Exec("/bin/sleep", []string{"sleep", "30"}, nil)
		t.Fatal("exec sleep")
	}
	if os.Getenv("PROTOFLIX_CGROUP_TEST") == "" {
		t.Skip("needs a systemd unit with Delegate=")
	}
	if why := SetupCgroups(); why != "" {
		t.Fatal(why)
	}
	dir, err := ModuleCgroup("probe", CgroupLimits{CPUs: 0.5, Weight: 20, MemoryMiB: 64, Tasks: 16})
	if err != nil {
		t.Fatal(err)
	}
	// What the launcher does, the way the supervisor starts it.
	cmd := exec.Command(os.Args[0], "-test.run", "^TestCgroupsUnderSystemd$")
	cmd.Env = []string{"PROTOFLIX_CGROUP_CHILD=" + dir}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	b, _ := os.ReadFile("/proc/" + strconv.Itoa(cmd.Process.Pid) + "/cgroup")
	if !strings.HasSuffix(strings.TrimSpace(string(b)), "/modules/probe") {
		t.Errorf("child in %q", b)
	}
	self, _ := os.ReadFile("/proc/self/cgroup")
	if !strings.HasSuffix(strings.TrimSpace(string(self)), "/server") {
		t.Errorf("server in %q", self)
	}
	for f, want := range map[string]string{"cpu.max": "50000 100000", "memory.max": "67108864", "pids.max": "16"} {
		got, _ := os.ReadFile(filepath.Join(dir, f))
		if strings.TrimSpace(string(got)) != want {
			t.Errorf("%s = %q", f, got)
		}
	}
	killCgroup(dir)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("cgroup.kill left the child")
	}
	t.Logf("server %s, module %s", strings.TrimSpace(string(self)), dir)
}
