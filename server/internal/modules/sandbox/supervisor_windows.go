//go:build windows && amd64

package sandbox

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/appbox"
)

// recheckEvery is how often a running module's confinement is looked at again:
// a library added since may lie on a disk without access rights (exFAT).
var recheckEvery = 30 * time.Second

// container names a module's own container. Modules do not share one: Windows
// lets the programs of a container open one another.
func container(dataDir string) string {
	h := sha256.Sum256([]byte(appbox.FolderKey(dataDir)))
	return "ProtoFlix.module." + hex.EncodeToString(h[:12])
}

// once runs one process, and returns its exit code. The server starts it
// itself: the job that holds it closes with the server, however that ends.
func (s *Supervisor) once(ctx context.Context) (int, string, error) {
	refuse := func(err error) (int, string, error) { return ExitUnavailable, err.Error(), nil }
	if s.BeforeStart != nil {
		if err := s.BeforeStart(); err != nil {
			return refuse(err)
		}
	}
	// Unlike Linux without Landlock, nothing starts here on a doubt.
	if err := s.checkConfinement(ctx); err != nil {
		return refuse(err)
	}
	name := container(s.Policy.DataDir)
	if err := openContainer(name, s.Policy.ExecDir, s.Policy.DataDir); err != nil {
		return refuse(err)
	}
	parent, child, err := channel()
	if err != nil {
		return -1, "", err
	}
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		parent.Close()
		_ = windows.CloseHandle(child)
		return -1, "", err
	}
	defer windows.CloseHandle(stop)
	p, err := appbox.Start(appbox.Spec{Name: name, Strict: true, Network: s.Policy.Network,
		Program: s.Program, Args: s.Args, Dir: s.Policy.DataDir, MemoryMiB: s.Policy.MemoryMiB, CPUs: s.Policy.CPUs,
		Handles: []windows.Handle{child},
		Env:     append(moduleEnv(s.Policy.DataDir), fmt.Sprintf("PROTOFLIX_MODULE_HANDLE=%d", child))})
	_ = windows.CloseHandle(child)
	if err != nil {
		parent.Close()
		return -1, "", err
	}
	s.mu.Lock()
	s.starts++
	s.state = StateRunning
	s.pid = int(p.PID)
	s.mu.Unlock()

	// Stopped at once when ctx ends, or when the confinement no longer holds. A
	// check may take long on a share that does not answer: nothing waits for it.
	running, end := context.WithCancelCause(ctx)
	signalled := make(chan struct{})
	quiet := context.AfterFunc(running, func() {
		_ = windows.SetEvent(stop)
		close(signalled)
	})
	defer func() { // before the event closes
		if !quiet() {
			<-signalled
		}
		end(nil)
	}()
	go func() {
		t := time.NewTicker(recheckEvery)
		defer t.Stop()
		for {
			select {
			case <-running.Done():
				return
			case <-t.C:
				if err := s.checkConfinement(running); err != nil && running.Err() == nil {
					end(err)
					return
				}
			}
		}
	}()
	if s.OnStart != nil {
		s.OnStart(parent)
	} else {
		defer parent.Close()
	}
	code, err := p.Wait(stop)
	if running.Err() != nil && ctx.Err() == nil {
		return refuse(context.Cause(running))
	}
	return code, "", err
}

// openContainer makes a strict container ready to run what is in execDir, and
// to write in dataDir only.
func openContainer(name, execDir, dataDir string) error {
	if err := appbox.Register(name); err != nil {
		return err
	}
	if err := appbox.CloseProfile(name); err != nil {
		return fmt.Errorf("close the container's own folder: %w", err)
	}
	if err := appbox.GrantProgram(execDir, name, true); err != nil {
		return err
	}
	if err := appbox.Grant(dataDir, name, true); err != nil {
		return err
	}
	// Windows puts its folder for temporary files there, whatever it is told.
	return os.MkdirAll(filepath.Join(dataDir, "Packages", strings.ToLower(name), "AC", "Temp"), 0o700)
}

// moduleEnv is all a module knows of its machine.
func moduleEnv(dir string) []string {
	dir = filepath.Clean(dir)
	return []string{"SystemRoot=" + os.Getenv("SystemRoot"), "HOME=" + dir, "USERPROFILE=" + dir, "LOCALAPPDATA=" + dir}
}

// channel makes the pipe between the server and a module: the server's end, and
// the one to hand over. Its name is random and serves once, for this process.
func channel() (net.Conn, windows.Handle, error) {
	fail := func(err error) (net.Conn, windows.Handle, error) {
		return nil, 0, fmt.Errorf("create the module's channel: %w", err)
	}
	var id [16]byte
	_, _ = rand.Read(id[:])
	name, err := windows.UTF16PtrFromString(`\\.\pipe\protoflix-module-` + hex.EncodeToString(id[:]))
	if err != nil {
		return fail(err)
	}
	const size = 64 << 10
	here, err := windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_TYPE_BYTE|windows.PIPE_REJECT_REMOTE_CLIENTS, 1, size, size, 0, nil)
	if err != nil {
		return fail(err)
	}
	there, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		_ = windows.CloseHandle(here)
		return fail(err)
	}
	return protocol.PipeConn(os.NewFile(uintptr(here), "module-channel")), there, nil
}

// Forget removes the container of the module whose data folder this is.
func Forget(dataDir string) error { return appbox.Unregister(container(dataDir)) }

// ForgetAll removes every container of ProtoFlix from this account, engines'
// and modules', for an uninstallation.
func ForgetAll() error { return appbox.UnregisterAll("ProtoFlix.") }
