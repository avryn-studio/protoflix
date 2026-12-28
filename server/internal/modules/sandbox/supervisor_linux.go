package sandbox

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// once runs one process, and returns its exit code (-1 if killed or not run).
func (s *Supervisor) once(ctx context.Context) (int, string, error) {
	if s.BeforeStart != nil {
		if err := s.BeforeStart(); err != nil {
			return ExitUnavailable, err.Error(), nil
		}
	}
	parent, child, err := channel()
	if err != nil {
		return -1, "", err
	}
	defer child.Close()

	// The launcher joins it before running the module. Not clone3's cgroup
	// descriptor: systemd's RestrictNamespaces= makes clone3 fail (ENOSYS).
	pol := s.Policy
	pol.Cgroup = s.Cgroup
	args := append(append([]string{}, s.Prefix...), pol.args()...)
	args = append(args, "--", s.Program)
	args = append(args, s.Args...)
	cmd := exec.CommandContext(ctx, s.Launcher, args...)
	cmd.Env = []string{}
	cmd.ExtraFiles = []*os.File{child}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	tail := &tailBuffer{max: 4096}
	cmd.Stderr = tail
	setProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		parent.Close()
		return -1, "", err
	}
	s.mu.Lock()
	s.starts++
	s.state = StateRunning
	s.pid = cmd.Process.Pid
	s.mu.Unlock()
	child.Close()
	if s.OnStart != nil {
		s.OnStart(parent)
	} else {
		defer parent.Close()
	}
	err = cmd.Wait()
	// Whatever it left behind goes with it. The filter stops a module from
	// leaving its process group, so nothing it started can stay.
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	killCgroup(s.Cgroup)
	return cmd.ProcessState.ExitCode(), launcherReason(tail.String()), err
}

// channel makes the socket pair between the server and a module.
func channel() (net.Conn, *os.File, error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("create the module's channel: %w", err)
	}
	here := os.NewFile(uintptr(fds[0]), "module-channel")
	defer here.Close()
	conn, err := net.FileConn(here)
	if err != nil {
		syscall.Close(fds[1])
		return nil, nil, fmt.Errorf("create the module's channel: %w", err)
	}
	return conn, os.NewFile(uintptr(fds[1]), "module-channel-child"), nil
}

// args encodes the policy for the launcher's command line.
func (p Policy) args() []string {
	out := []string{"-exec-dir", p.ExecDir, "-data", p.DataDir}
	for _, path := range p.ReadOnly {
		out = append(out, "-ro", path)
	}
	if p.Network {
		out = append(out, "-net")
	}
	if p.SignalFilter {
		out = append(out, "-signal-filter")
	}
	if p.OwnProc {
		out = append(out, "-own-proc")
	}
	if p.UnixPackets {
		out = append(out, "-unix-packets")
	}
	if p.LandlockABI > 0 {
		out = append(out, "-landlock-abi", strconv.Itoa(p.LandlockABI))
	}
	if p.MemoryMiB > 0 {
		out = append(out, "-mem", strconv.FormatUint(p.MemoryMiB, 10))
	}
	if p.FileMiB > 0 {
		out = append(out, "-fsize", strconv.FormatUint(p.FileMiB, 10))
	}
	if p.Cgroup != "" {
		out = append(out, "-cgroup", p.Cgroup)
	}
	return out
}
