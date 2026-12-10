package sandbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeCgroup lays out a cgroup v2 mount with the server's unit in it.
func fakeCgroup(t *testing.T, controllers string) (mount, self string) {
	t.Helper()
	mount = t.TempDir()
	unit := filepath.Join(mount, "system.slice", "protoflix.service")
	if err := os.MkdirAll(unit, 0o755); err != nil {
		t.Fatal(err)
	}
	for f, v := range map[string]string{"cgroup.controllers": controllers, "cgroup.subtree_control": "", "cgroup.procs": ""} {
		if err := os.WriteFile(filepath.Join(unit, f), []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	self = filepath.Join(t.TempDir(), "cgroup")
	if err := os.WriteFile(self, []byte("0::/system.slice/protoflix.service\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return mount, self
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Audit V1, 5.2: with a delegated cgroup, the server moves into a leaf and
// each module gets its own, with its processor, memory and task limits.
func TestModuleCgroupsBoundEachModule(t *testing.T) {
	mount, self := fakeCgroup(t, "cpuset cpu io memory pids")
	base, err := setupCgroups(mount, self, 4242)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(base, "server", "cgroup.procs")); got != "4242" {
		t.Errorf("server leaf holds %q", got)
	}
	if got := read(t, filepath.Join(base, "cgroup.subtree_control")); got != "+cpu +memory +pids" {
		t.Errorf("subtree_control %q", got)
	}
	dir, err := moduleCgroup(base, "torrent", CgroupLimits{CPUs: 1, Weight: 20, MemoryMiB: 1536, Tasks: 512})
	if err != nil {
		t.Fatal(err)
	}
	for f, want := range map[string]string{
		"cpu.max": "100000 100000", "cpu.weight": "20", "memory.max": "1610612736",
		"memory.oom.group": "1", "pids.max": "512",
	} {
		if got := read(t, filepath.Join(dir, f)); got != want {
			t.Errorf("%s = %q, want %q", f, got, want)
		}
	}
	if filepath.Dir(dir) != filepath.Join(base, "modules") {
		t.Errorf("module cgroup at %s", dir)
	}
	// Restarted, the server finds itself in its leaf: same base.
	if err := os.WriteFile(self, []byte("0::/system.slice/protoflix.service/server\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if again, err := setupCgroups(mount, self, 4243); err != nil || again != base {
		t.Errorf("after restart: %q, %v", again, err)
	}
	for _, bad := range []string{"", ".", "..", "a/b"} {
		if _, err := moduleCgroup(base, bad, CgroupLimits{}); err == nil {
			t.Errorf("id %q accepted", bad)
		}
	}
}

// Without delegation, or a controller, modules keep the launcher's limits.
func TestNoCgroupsWithoutDelegation(t *testing.T) {
	mount, self := fakeCgroup(t, "cpu pids")
	if _, err := setupCgroups(mount, self, 1); err == nil || !strings.Contains(err.Error(), "controllers") {
		t.Errorf("missing memory controller: %v", err)
	}
	root := filepath.Join(t.TempDir(), "cgroup")
	os.WriteFile(root, []byte("0::/\n"), 0o644)
	if _, err := setupCgroups(mount, root, 1); err == nil {
		t.Error("root cgroup accepted")
	}
	v1 := filepath.Join(t.TempDir(), "cgroup")
	os.WriteFile(v1, []byte("12:pids:/x\n"), 0o644)
	if _, err := setupCgroups(mount, v1, 1); err == nil {
		t.Error("cgroup v1 accepted")
	}
	mount2, self2 := fakeCgroup(t, "cpu memory pids")
	os.Remove(filepath.Join(mount2, "system.slice", "protoflix.service", "cgroup.subtree_control"))
	if _, err := setupCgroups(mount2, self2, 1); err == nil || !strings.Contains(err.Error(), "Delegate") {
		t.Errorf("not delegated: %v", err)
	}
	if dir, err := ModuleCgroup("x", CgroupLimits{}); dir != "" || err != nil {
		t.Errorf("without setup: %q, %v", dir, err)
	}
}
