//go:build linux

package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// State of a supervised module.
type State string

// States, named like those of the module catalogue (ADR 0022).
const (
	StateStarting    State = "starting"
	StateRunning     State = "running"
	StateRestarting  State = "restarting"
	StateError       State = "error"       // kept crashing: left stopped
	StateUnavailable State = "unavailable" // could not be confined: never restarted
	StateStopped     State = "stopped"
)

// Supervisor keeps one module running.
type Supervisor struct {
	Launcher string // the protoflix binary
	Prefix   []string
	Program  string
	Args     []string
	Policy   Policy
	// Cgroup is the module's own (ModuleCgroup), "" for none: each process
	// starts in it, and what is left there goes with it.
	Cgroup string

	// OnStart receives the channel to each new process. It owns the connection.
	OnStart func(net.Conn)
	// BeforeStart runs before each process. Its error means the program must not
	// run: the module becomes unavailable, with this reason.
	BeforeStart func() error

	MinBackoff  time.Duration // default 1 s
	MaxBackoff  time.Duration // default 1 min
	StableAfter time.Duration // a run this long clears the crash count; default 5 min
	MaxCrashes  int           // in a row before StateError; default 5

	mu     sync.Mutex
	state  State
	reason string
	starts int
	pid    int
}

// PID is the process of the latest start.
func (s *Supervisor) PID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pid
}

// Status reports the state, why it is so, and how many processes were started.
func (s *Supervisor) Status() (State, string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state, s.reason, s.starts
}

func (s *Supervisor) set(st State, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state, s.reason = st, reason
}

// Run supervises until ctx ends, or until the module is given up on.
func (s *Supervisor) Run(ctx context.Context) {
	minB, maxB, stable, maxC := s.MinBackoff, s.MaxBackoff, s.StableAfter, s.MaxCrashes
	if minB == 0 {
		minB = time.Second
	}
	if maxB == 0 {
		maxB = time.Minute
	}
	if stable == 0 {
		stable = 5 * time.Minute
	}
	if maxC == 0 {
		maxC = 5
	}
	if err := s.Policy.Validate(); err != nil {
		s.set(StateUnavailable, err.Error())
		return
	}
	crashes, backoff := 0, minB
	for {
		s.set(StateStarting, "")
		began := time.Now()
		code, reason, err := s.once(ctx)
		switch {
		case ctx.Err() != nil:
			s.set(StateStopped, "")
			return
		case code == ExitUnavailable:
			s.set(StateUnavailable, reason)
			return
		case err != nil && code < 0 && !isSignal(err):
			s.set(StateUnavailable, "cannot start: "+err.Error())
			return
		}
		if time.Since(began) >= stable {
			crashes, backoff = 0, minB
		}
		crashes++
		if crashes >= maxC {
			s.set(StateError, fmt.Sprintf("stopped after %d failures in a row", crashes))
			return
		}
		s.set(StateRestarting, fmt.Sprintf("failure %d: exit %d", crashes, code))
		select {
		case <-ctx.Done():
			s.set(StateStopped, "")
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, maxB)
	}
}

func isSignal(err error) bool {
	var ee *exec.ExitError
	return errors.As(err, &ee)
}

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

// launcherReason finds the launcher's explanation. The module can write the
// same words, which only lets it describe its own failure.
func launcherReason(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if r, ok := strings.CutPrefix(lines[i], "sandbox: "); ok {
			return r
		}
	}
	return ""
}

// tailBuffer keeps the end of what is written to it.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	b   bytes.Buffer
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b.Write(p)
	if over := t.b.Len() - t.max; over > 0 {
		t.b.Next(over)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.b.String()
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
