package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Cgroups bound each module's processor, memory and tasks (audit V1, 5.2), when
// the service manager gave the server a cgroup of its own to divide: systemd's
// Delegate= in protoflix.service. The server then moves itself into
// <its cgroup>/server and runs each module in <its cgroup>/modules/<id>, with
// its own limits. Without one (Docker, a server started by hand), the modules
// keep what the launcher sets: a low priority, RLIMIT_DATA and RLIMIT_NPROC.

// CgroupLimits are one module's.
type CgroupLimits struct {
	// CPUs is how many processors' worth of time it may use, 0 for no cap.
	CPUs float64
	// Weight is its share against the server (100) when both want the processor.
	Weight int
	// MemoryMiB counts all it holds, the page cache of its files included.
	MemoryMiB uint64
	// Tasks bounds its processes and threads together.
	Tasks int
}

// cgroupRoot is where cgroup v2 is mounted.
const cgroupRoot = "/sys/fs/cgroup"

// cgroupControllers are those a module's limits use.
var cgroupControllers = []string{"cpu", "memory", "pids"}

var cg struct {
	once   sync.Once
	mu     sync.Mutex
	base   string // the server's cgroup, as a folder; "" without
	reason string // why there is none
}

// SetupCgroups divides the server's cgroup, once, before any module starts.
// It returns why modules have none, "" when they do.
func SetupCgroups() string {
	cg.once.Do(func() {
		base, err := setupCgroups(cgroupRoot, "/proc/self/cgroup", os.Getpid())
		cg.mu.Lock()
		defer cg.mu.Unlock()
		if err != nil {
			cg.reason = err.Error()
			return
		}
		cg.base = base
	})
	return CgroupState()
}

// CgroupState says why modules have no cgroup of their own, "" when they do.
func CgroupState() string {
	cg.mu.Lock()
	defer cg.mu.Unlock()
	if cg.base == "" && cg.reason == "" {
		return "cgroups not set up"
	}
	return cg.reason
}

// setupCgroups does SetupCgroups on a given mount and process.
func setupCgroups(mount, selfCgroup string, pid int) (string, error) {
	b, err := os.ReadFile(selfCgroup)
	if err != nil {
		return "", fmt.Errorf("no cgroup: %w", err)
	}
	rel, ok := "", false
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if p, found := strings.CutPrefix(line, "0::"); found {
			rel, ok = p, true
		}
	}
	if !ok {
		return "", errors.New("no cgroup v2")
	}
	base := filepath.Join(mount, filepath.FromSlash(rel))
	// Restarted, the server may find itself already in its leaf.
	if filepath.Base(base) == "server" {
		base = filepath.Dir(base)
	}
	// "/" is the machine's root, unless the server has a cgroup namespace of its
	// own (ProtectControlGroups=private): its root is then the unit's cgroup,
	// which, not being the machine's, has a type.
	if rel == "/" || rel == "" {
		if _, err := os.Stat(filepath.Join(base, "cgroup.type")); err != nil {
			return "", errors.New("the server is in the root cgroup: no delegation (systemd Delegate=)")
		}
	}
	for _, f := range []string{"cgroup.subtree_control", "cgroup.procs"} {
		if !writable(filepath.Join(base, f)) {
			return "", errors.New("the server's cgroup is not delegated to it (systemd Delegate=)")
		}
	}
	have, err := os.ReadFile(filepath.Join(base, "cgroup.controllers"))
	if err != nil {
		return "", err
	}
	var enable []string
	for _, c := range cgroupControllers {
		if slices.Contains(strings.Fields(string(have)), c) {
			enable = append(enable, "+"+c)
		}
	}
	if len(enable) != len(cgroupControllers) {
		return "", fmt.Errorf("controllers %q, %v needed", strings.TrimSpace(string(have)), cgroupControllers)
	}
	// A cgroup that divides holds no process: the server goes to a leaf first.
	server := filepath.Join(base, "server")
	if err := os.Mkdir(server, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(server, "cgroup.procs"), []byte(strconv.Itoa(pid)), 0o644); err != nil {
		return "", fmt.Errorf("move the server into its leaf: %w", err)
	}
	on := []byte(strings.Join(enable, " "))
	if err := os.WriteFile(filepath.Join(base, "cgroup.subtree_control"), on, 0o644); err != nil {
		return "", fmt.Errorf("divide the server's cgroup (another process left in it?): %w", err)
	}
	mods := filepath.Join(base, "modules")
	if err := os.Mkdir(mods, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(mods, "cgroup.subtree_control"), on, 0o644); err != nil {
		return "", err
	}
	return base, nil
}

func writable(path string) bool {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// ModuleCgroup makes (or finds) a module's cgroup and sets its limits. It
// returns the folder, "" when there are no cgroups here.
func ModuleCgroup(id string, l CgroupLimits) (string, error) {
	cg.mu.Lock()
	base := cg.base
	cg.mu.Unlock()
	if base == "" {
		return "", nil
	}
	return moduleCgroup(base, id, l)
}

func moduleCgroup(base, id string, l CgroupLimits) (string, error) {
	if id == "" || strings.ContainsAny(id, "/\x00") || id == "." || id == ".." {
		return "", fmt.Errorf("bad module id %q", id)
	}
	dir := filepath.Join(base, "modules", id)
	if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	const period = 100000
	quota := "max"
	if l.CPUs > 0 {
		quota = strconv.Itoa(int(l.CPUs * period))
	}
	memory, tasks := "max", "max"
	if l.MemoryMiB > 0 {
		memory = strconv.FormatUint(l.MemoryMiB<<20, 10)
	}
	if l.Tasks > 0 {
		tasks = strconv.Itoa(l.Tasks)
	}
	weight := l.Weight
	if weight <= 0 {
		weight = 100
	}
	for _, w := range []struct{ file, value string }{
		{"cpu.max", quota + " " + strconv.Itoa(period)},
		{"cpu.weight", strconv.Itoa(weight)},
		{"memory.max", memory},
		{"memory.oom.group", "1"}, // out of memory, the whole module goes, never half of it
		{"pids.max", tasks},
	} {
		if err := os.WriteFile(filepath.Join(dir, w.file), []byte(w.value), 0o644); err != nil {
			return "", fmt.Errorf("module cgroup %s: %w", w.file, err)
		}
	}
	return dir, nil
}

// joinCgroup moves the calling process into dir ("0" names the writer).
func joinCgroup(dir string) error {
	if dir == "" {
		return nil
	}
	if err := os.WriteFile(filepath.Join(dir, "cgroup.procs"), []byte("0"), 0o644); err != nil {
		return fmt.Errorf("join the module's cgroup: %w", err)
	}
	return nil
}

// killCgroup ends whatever is left in a module's cgroup (kernels from 5.14).
func killCgroup(dir string) {
	if dir != "" {
		_ = os.WriteFile(filepath.Join(dir, "cgroup.kill"), []byte("1"), 0o644)
	}
}
