//go:build linux && (amd64 || arm64)

package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/sys/unix"

	"protoflix/server/internal/platform/mediaexec"
)

// enter confines this thread, then replaces the process with the module.
//
// Landlock and seccomp apply to the calling thread. Exec keeps only that
// thread, so it must be the one that made the calls.
// Supported says this build can confine at all.
const Supported = true

func enter(p Policy, argv []string) error {
	runtime.LockOSThread()

	if err := p.Validate(); err != nil {
		return err
	}
	// First: what follows, and the module, run within its limits (audit V1, 5.2).
	if err := joinCgroup(p.Cgroup); err != nil {
		return err
	}
	home, err := enterData(&p)
	if err != nil {
		return err
	}
	program, err := resolveProgram(p.ExecDir, argv[0])
	if err != nil {
		return err
	}
	abi, landlockErr := landlockABI()
	if p.LandlockABI > 0 && abi > p.LandlockABI {
		abi = p.LandlockABI // a test of what an older kernel gets
	}
	if err := limitResources(p.Engine, p.MemoryMiB, p.FileMiB); err != nil {
		return err
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("set no_new_privs: %w", err)
	}
	if landlockErr == nil {
		if err := restrictFiles(p, abi); err != nil {
			return err
		}
	} else {
		abi = 0 // the filter then also stops signals to other processes
		if !p.Engine {
			fmt.Fprintf(os.Stderr, "sandbox warning: the module can reach the account's files: %v\n", landlockErr)
		}
	}
	if err := installFilter(p, abi, os.Getpid()); err != nil {
		return err
	}
	// A descriptor already open gets past Landlock, so only stdio and the channel
	// cross the exec, whatever the caller left open.
	if _, _, errno := unix.Syscall(unix.SYS_CLOSE_RANGE, ChannelFD+1, ^uintptr(0), unix.CLOSE_RANGE_CLOEXEC); errno != 0 {
		return fmt.Errorf("close inherited descriptors: %w", errno)
	}
	env := []string{
		"HOME=" + home,
		"TMPDIR=" + home,
		fmt.Sprintf("PROTOFLIX_MODULE_FD=%d", ChannelFD),
	}
	if p.Engine {
		// An engine keeps its VA drivers and QSV's runtime (ADR 0054), checked as
		// the media service checks them: without them libva took the system's
		// driver and QSV found no runtime, so the server fell back on h264_vaapi,
		// 9 % slower than h264_qsv (Intel N100, 2026-11-29).
		// The program is resolved (resolveProgram): a release reached through a
		// link names its drivers through the link, which is taken when it leads
		// to the folder beside the program.
		ours := filepath.Join(filepath.Dir(filepath.Dir(program)), "lib", "dri")
		var dirs []string
		for _, d := range filepath.SplitList(os.Getenv("LIBVA_DRIVERS_PATH")) {
			if r, err := filepath.EvalSymlinks(d); err == nil && r == ours {
				d = r
			}
			dirs = append(dirs, d)
		}
		env = append(env, mediaexec.VADriversEnv(program, strings.Join(dirs, ":"))...)
		// CUDA's cache in the engine's folder, as under HOME, but named from the
		// folder itself: a reserve's folder becomes a run's by a rename
		// (transcoding/ffmpeg/reserve.go), and HOME's path would then lead to
		// nothing, every filter's kernels compiled again (600 ms a seek on a
		// laptop's RTX 3050).
		env = append(env, "CUDA_CACHE_PATH=.nv/ComputeCache")
	}
	return fmt.Errorf("start the module: %w", unix.Exec(program, argv, env))
}

// enterData makes the data folder the current one and returns the path that
// names it for the module (HOME, TMPDIR). A folder given by descriptor is
// entered with fchdir, then the descriptor is closed: the module gets the
// folder as its own, not as an open file. Its rule is then taken on ".", as
// the folders above it may be closed to this account or out of its mounts.
func enterData(p *Policy) (string, error) {
	if p.DataFD <= 0 {
		if err := os.Chdir(p.DataDir); err != nil {
			return "", fmt.Errorf("enter the data folder: %w", err)
		}
		return p.DataDir, nil
	}
	if p.DataFD <= 2 {
		return "", fmt.Errorf("data folder descriptor %d is a standard stream", p.DataFD)
	}
	if err := unix.Fchdir(p.DataFD); err != nil {
		return "", fmt.Errorf("enter the data folder: %w", err)
	}
	if err := unix.Close(p.DataFD); err != nil {
		return "", fmt.Errorf("close the data folder's descriptor: %w", err)
	}
	// The exec folder must not lie in the data folder, nor the reverse: the
	// module could write what it then runs. Compared by inode, as the data
	// folder may have no path from here.
	var data unix.Stat_t
	if err := unix.Stat(".", &data); err != nil {
		return "", fmt.Errorf("inspect the data folder: %w", err)
	}
	for d := filepath.Clean(p.ExecDir); ; d = filepath.Dir(d) {
		var st unix.Stat_t
		if unix.Stat(d, &st) == nil && st.Dev == data.Dev && st.Ino == data.Ino {
			return "", errors.New("exec and data folders must not overlap: a module could write what it then runs")
		}
		if d == "/" {
			break
		}
	}
	home := "/proc/self/cwd" // the module's own folder, whatever its path
	if wd, err := unix.Getwd(); err == nil && filepath.IsAbs(wd) {
		if within(wd, p.ExecDir) {
			return "", errors.New("exec and data folders must not overlap: a module could write what it then runs")
		}
		home = wd
	}
	p.DataDir = "." // for its Landlock rule
	return home, nil
}

// Current reports the confinement a module would get here. The server asks it
// directly, not through the module's output, which the module could flood.
func Current() Confinement {
	if _, err := landlockABI(); err != nil {
		return Confinement{Reason: err.Error()}
	}
	return Confinement{Files: true}
}

// maxAccountTasks stops a module from creating tasks once the whole account has
// this many: half the service's TasksMax (4096), so a fork bomb leaves the server
// room for its threads and FFmpeg. The limit counts every task of the account.
const maxAccountTasks = 2048

// limitResources keeps a runaway module from taking the server down with it.
func limitResources(engine bool, memoryMiB, fileMiB uint64) error {
	for _, l := range []struct {
		name  string
		res   int
		value uint64
	}{
		{"core dumps", unix.RLIMIT_CORE, 0},
		{"tasks", unix.RLIMIT_NPROC, maxAccountTasks},
		{"open files", unix.RLIMIT_NOFILE, 4096},
	} {
		if err := unix.Setrlimit(l.res, &unix.Rlimit{Cur: l.value, Max: l.value}); err != nil {
			return fmt.Errorf("limit %s: %w", l.name, err)
		}
	}
	// What it may write to: past it, an allocation fails in the module alone.
	if memoryMiB > 0 {
		v := memoryMiB << 20
		if err := unix.Setrlimit(unix.RLIMIT_DATA, &unix.Rlimit{Cur: v, Max: v}); err != nil {
			return fmt.Errorf("limit memory: %w", err)
		}
	}
	// What one file may grow to: a crafted input cannot fill the disk through
	// a single output (audit V1, zone 12.1).
	if fileMiB > 0 {
		v := fileMiB << 20
		if err := unix.Setrlimit(unix.RLIMIT_FSIZE, &unix.Rlimit{Cur: v, Max: v}); err != nil {
			return fmt.Errorf("limit file size: %w", err)
		}
	}
	// Short of memory, the kernel kills the module first. It cannot lower this.
	if err := os.WriteFile("/proc/self/oom_score_adj", []byte("1000"), 0); err != nil {
		return fmt.Errorf("mark as first to go when memory runs out: %w", err)
	}
	if engine {
		return nil
	}
	// Nice 10, unless the server already runs lower (a unit with Nice=15, say):
	// going back up to 10 would be raising it, which the kernel refuses.
	prio, err := unix.Getpriority(unix.PRIO_PROCESS, 0) // the kernel's 20 - nice
	if err != nil {
		return fmt.Errorf("read the priority: %w", err)
	}
	if 20-prio >= 10 {
		return nil
	}
	if err := unix.Setpriority(unix.PRIO_PROCESS, 0, 10); err != nil {
		return fmt.Errorf("lower the priority: %w", err)
	}
	return nil
}

// resolveProgram refuses a program outside ExecDir, links included.
func resolveProgram(execDir, program string) (string, error) {
	real, err := filepath.EvalSymlinks(program)
	if err != nil {
		return "", fmt.Errorf("find the program: %w", err)
	}
	dir, err := filepath.EvalSymlinks(execDir)
	if err != nil {
		return "", fmt.Errorf("find the exec folder: %w", err)
	}
	if !within(real, dir) {
		return "", fmt.Errorf("program %s is outside %s", real, dir)
	}
	return real, nil
}
