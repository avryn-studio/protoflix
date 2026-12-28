//go:build windows

package mediaexec

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/platform/appbox"
)

// On Windows the launcher holds the engine in an AppContainer and a job
// (ADR 0075, §6; modules/sandbox/enter_windows.go). It stays while the engine
// runs, and takes it along when it is killed.

// EngineContainer is the container every engine runs in. What keeps two of them
// apart is the key of the folder each works in (appbox.FolderKey).
const EngineContainer = "ProtoFlix.engine"

// confineContainer rewrites a command for Windows. The files of
// AdditionalInheritedHandles reach the engine as descriptors 3, 4…
func (c *config) confineContainer(cmd *exec.Cmd, network bool) (here, confined bool) {
	real, err := filepath.EvalSymlinks(cmd.Path)
	if err != nil {
		return true, false // the start then fails plainly: the engine is not there
	}
	if cmd.Dir == "" {
		cmd.Dir = c.scratch
	}
	if abs, err := filepath.Abs(cmd.Dir); err == nil {
		cmd.Dir = abs
	}
	// Refused, the engine says so itself at its start. The programs of the
	// configuration were tried beforehand (Check).
	_ = appbox.GrantProgram(filepath.Dir(real), EngineContainer, false)
	if cmd.Env == nil { // never the server's own, which holds its settings
		cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot"), "PATH=" + os.Getenv("PATH")}
	}
	args := []string{c.launcher, "module-exec", "--engine", "--exec-dir", filepath.Dir(real), "--data", cmd.Dir}
	if network {
		args = append(args, "--net")
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	for _, h := range cmd.SysProcAttr.AdditionalInheritedHandles {
		args = append(args, "--handle", strconv.FormatUint(uint64(h), 10))
	}
	args = append(args, engineLimits(cmd.Dir, hasNVIDIA())...)
	// No console, and no program of Windows' to hold one.
	cmd.SysProcAttr.CreationFlags |= windows.DETACHED_PROCESS
	cmd.Args = append(append(args, "--", real), cmd.Args[1:]...)
	cmd.Path = c.launcher
	if cmd.Cancel != nil {
		cmd.Cancel = func() error { return Kill(cmd) }
	}
	return true, true
}

// Give hands an open file to an engine, as its next descriptor from 3. Before
// Confine. The engine shares the file's position, as with ExtraFiles elsewhere.
func Give(cmd *exec.Cmd, f *os.File) error {
	h := windows.Handle(f.Fd())
	if err := windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		return fmt.Errorf("hand over the file: %w", err)
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.AdditionalInheritedHandles = append(cmd.SysProcAttr.AdditionalInheritedHandles, syscall.Handle(h))
	return nil
}

// LetInto opens dir to the engine that works in its own folder home.
func LetInto(dir, home string) error { return appbox.GrantKey(dir, appbox.FolderKey(home), true) }

// Swap replaces, in the running engine of a command, the file Give handed over
// by another. An engine made ready ahead of time gets its film so: nothing else
// can be opened by it. The engine is held meanwhile, so that it opens nothing:
// once the first file is closed, its number is free, and copies of the new one
// are handed over until one takes it.
func Swap(cmd *exec.Cmd, f *os.File) error {
	if cmd.SysProcAttr == nil || len(cmd.SysProcAttr.AdditionalInheritedHandles) != 1 {
		return errors.New("no file to replace")
	}
	place := windows.Handle(cmd.SysProcAttr.AdditionalInheritedHandles[0])
	pid, err := childOf(uint32(cmd.Process.Pid))
	if err != nil {
		return err
	}
	engine, err := windows.OpenProcess(windows.PROCESS_DUP_HANDLE|windows.PROCESS_SUSPEND_RESUME, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(engine)
	if r, _, _ := suspendProcess.Call(uintptr(engine)); r != 0 {
		return fmt.Errorf("hold the engine: 0x%x", uint32(r))
	}
	defer func() { _, _, _ = resumeProcess.Call(uintptr(engine)) }()

	me := windows.CurrentProcess()
	take := func(h windows.Handle) error { // closes h in the engine
		var old windows.Handle
		err := windows.DuplicateHandle(engine, h, me, &old, 0, false, windows.DUPLICATE_SAME_ACCESS|windows.DUPLICATE_CLOSE_SOURCE)
		if err == nil {
			_ = windows.CloseHandle(old)
		}
		return err
	}
	if err := take(place); err != nil {
		return err
	}
	var others []windows.Handle
	defer func() {
		for _, h := range others {
			_ = take(h)
		}
	}()
	for range 4096 {
		var got windows.Handle
		if err := windows.DuplicateHandle(me, windows.Handle(f.Fd()), engine, &got, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
			return err
		}
		if got == place {
			return nil
		}
		others = append(others, got)
	}
	return errors.New("the file's place was not found again")
}

var (
	ntdll          = windows.NewLazySystemDLL("ntdll.dll")
	suspendProcess = ntdll.NewProc("NtSuspendProcess")
	resumeProcess  = ntdll.NewProc("NtResumeProcess")
)

// keepScratch holds a server's folder for as long as it runs, and deletes those
// of servers that are gone: Windows never empties a service's temporary folder.
// A folder held so cannot be deleted by another server.
func keepScratch(dir string) {
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return
	}
	_, _ = windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0) // closed with this process
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), scratchPrefix+"*"))
	for _, p := range old {
		// A recent one may be of a server that is just starting.
		if info, err := os.Lstat(p); err == nil && info.IsDir() && time.Since(info.ModTime()) > time.Hour {
			_ = os.RemoveAll(p)
		}
	}
}

// Kill ends an engine. The launcher then ends by itself, so that once Wait has
// returned the engine is gone and its folder can be deleted: killed first, the
// launcher would leave before it.
func Kill(cmd *exec.Cmd) error {
	if pid, err := childOf(uint32(cmd.Process.Pid)); err == nil {
		if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid); err == nil {
			err = windows.TerminateProcess(h, 1)
			_ = windows.CloseHandle(h)
			if err == nil {
				return nil
			}
		}
	}
	return cmd.Process.Kill()
}

// childOf is the engine a launcher started.
func childOf(launcher uint32) (uint32, error) {
	since, err := startOf(launcher)
	if err != nil {
		return 0, err
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(snap)
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ParentProcessID != launcher {
			continue
		}
		// Older than the launcher: the child of another process, which had the
		// same number before it.
		if at, err := startOf(e.ProcessID); err == nil && at >= since {
			return e.ProcessID, nil
		}
	}
	return 0, errors.New("the engine is not running")
}

func startOf(pid uint32) (int64, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return 0, err
	}
	return created.Nanoseconds(), nil
}

// Check runs each program once in the container. When one does not answer
// there, engines go back to running plainly, and the reason is returned.
func Check(programs ...string) error {
	for _, p := range programs {
		if p == "" {
			continue
		}
		if err := checkOne(p); err != nil {
			current.Store(nil)
			return err
		}
	}
	return nil
}

func checkOne(program string) error {
	real, err := filepath.EvalSymlinks(program)
	if err != nil {
		return nil // no engine there: nothing to confine
	}
	if err := appbox.GrantProgram(filepath.Dir(real), EngineContainer, false); err != nil {
		return fmt.Errorf("the folder of %s cannot be opened to the container: %w", program, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "-hide_banner", "-version")
	Confine(cmd, false)
	out, err := cmd.CombinedOutput()
	if err != nil {
		first, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
		return fmt.Errorf("%s does not run in its container: %w: %s", filepath.Base(program), err, first)
	}
	return nil
}

func hasNVIDIA() bool {
	_, err := os.Stat(filepath.Join(os.Getenv("SystemRoot"), "System32", "nvcuda.dll"))
	return err == nil
}

// launcherName is EngineLauncher's on this system.
const launcherName = EngineLauncher + ".exe"

// registerEngines prepares the container, once a start.
func (c *config) registerEngines() error {
	if err := appbox.Register(EngineContainer); err != nil {
		return err
	}
	return nil
}
