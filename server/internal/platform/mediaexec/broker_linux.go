//go:build linux

package mediaexec

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// The media service (ADR 0028, without Landlock): a second account starts the
// engines, so that a flaw in a decoder runs where the server's files are not.
// The server's side sends what an engine needs as descriptors: its standard
// streams, the folder of its job, the file to read. No path of the server's
// ever has to be reachable by the service.

// request opens a run. Files come with it: stdin, stdout, stderr, the folder,
// then the extra ones (the input file).
type request struct {
	Program string   `json:"program"`
	Args    []string `json:"args"`
	Extra   int      `json:"extra"`
	// VADrivers: the caller's LIBVA_DRIVERS_PATH, checked by VADriversEnv.
	VADrivers string `json:"va_drivers,omitempty"`
}

// control goes from the client to the service while an engine runs.
type control struct {
	Signal int `json:"signal"`
}

// outcome ends a run.
type outcome struct {
	Exit   int    `json:"exit"`
	Signal int    `json:"signal,omitempty"`
	Error  string `json:"error,omitempty"`
}

const (
	maxMessage    = 256 << 10
	maxRuns       = 32
	maxExtraFiles = 4
	fixedFiles    = 4 // stdin, stdout, stderr, folder
)

func writeMessage(c *net.UnixConn, v any, files []*os.File) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	head := binary.BigEndian.AppendUint32(nil, uint32(len(b)))
	var oob []byte
	if len(files) > 0 {
		fds := make([]int, len(files))
		for i, f := range files {
			fds[i] = int(f.Fd())
		}
		oob = unix.UnixRights(fds...)
	}
	if _, _, err := c.WriteMsgUnix(append(head, b...), oob, nil); err != nil {
		return err
	}
	return nil
}

// readMessage reads one message, and the descriptors that came with it.
func readMessage(c *net.UnixConn, v any, wantFiles int) ([]*os.File, error) {
	buf := make([]byte, 4+maxMessage)
	oob := make([]byte, unix.CmsgSpace(4*(fixedFiles+maxExtraFiles)))
	n, oobn, flags, _, err := c.ReadMsgUnix(buf[:4], oob)
	if err != nil {
		return nil, err
	}
	var files []*os.File
	closeAll := func() {
		for _, f := range files {
			f.Close()
		}
	}
	if oobn > 0 {
		msgs, err := unix.ParseSocketControlMessage(oob[:oobn])
		if err != nil {
			return nil, err
		}
		for _, m := range msgs {
			fds, err := unix.ParseUnixRights(&m)
			if err != nil {
				closeAll()
				return nil, err
			}
			for _, fd := range fds {
				unix.CloseOnExec(fd)
				files = append(files, os.NewFile(uintptr(fd), "received"))
			}
		}
	}
	if flags&unix.MSG_CTRUNC != 0 || len(files) > wantFiles {
		closeAll()
		return nil, errors.New("media service: too many descriptors")
	}
	if n < 4 {
		if _, err := io.ReadFull(c, buf[n:4]); err != nil {
			closeAll()
			return nil, err
		}
	}
	size := binary.BigEndian.Uint32(buf[:4])
	if size > maxMessage {
		closeAll()
		return nil, errors.New("media service: message too large")
	}
	if _, err := io.ReadFull(c, buf[4:4+size]); err != nil {
		closeAll()
		return nil, err
	}
	if err := json.Unmarshal(buf[4:4+size], v); err != nil {
		closeAll()
		return nil, err
	}
	return files, nil
}

// ServiceOptions configure the media service.
type ServiceOptions struct {
	// Programs are the engines it starts, by name: nothing else can be asked.
	Programs map[string]string
	// AllowUIDs are the accounts that may ask; empty: any local account, which
	// gains nothing it has not already.
	AllowUIDs []int
	// Confine confines each engine as Confine does (seccomp, Landlock).
	Confine bool
	Log     *slog.Logger
}

// Serve answers on l until ctx ends.
func Serve(ctx context.Context, l *net.UnixListener, o ServiceOptions) error {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	go func() {
		<-ctx.Done()
		l.Close()
	}()
	slots := make(chan struct{}, maxRuns)
	for {
		c, err := l.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		// The caller is checked before it takes a slot: another local account
		// could otherwise hold them all (audit V1, zone 12).
		cred, err := peer(c)
		if err != nil || !o.allowed(int(cred.Uid)) {
			if err == nil {
				o.Log.WarnContext(ctx, "media service: refused a caller", slog.Int("uid", int(cred.Uid)))
			}
			_ = c.SetWriteDeadline(time.Now().Add(time.Second))
			_ = writeMessage(c, outcome{Exit: 1, Error: "not allowed"}, nil)
			c.Close()
			continue
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				serveRun(c, cred, o)
			}()
		default:
			_ = writeMessage(c, outcome{Exit: 1, Error: "too many engines at once"}, nil)
			c.Close()
		}
	}
}

func peer(c *net.UnixConn) (*unix.Ucred, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return nil, err
	}
	var cred *unix.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return nil, err
	}
	return cred, cerr
}

// allowed says whether this account may ask for engines.
func (o ServiceOptions) allowed(uid int) bool {
	if len(o.AllowUIDs) == 0 {
		return true
	}
	for _, a := range o.AllowUIDs {
		if uid == a {
			return true
		}
	}
	return false
}

func serveRun(c *net.UnixConn, cred *unix.Ucred, o ServiceOptions) {
	defer c.Close()
	refuse := func(why string) { _ = writeMessage(c, outcome{Exit: 1, Error: why}, nil) }
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	var req request
	files, err := readMessage(c, &req, fixedFiles+maxExtraFiles)
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	if err != nil {
		refuse("bad request")
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	program, ok := o.Programs[req.Program]
	if !ok || len(files) != fixedFiles+req.Extra || req.Extra < 0 || req.Extra > maxExtraFiles {
		refuse("unknown program or wrong files")
		return
	}
	folder := files[3]
	if st, err := folder.Stat(); err != nil || !st.IsDir() {
		refuse("the folder is not one")
		return
	}
	cmd := exec.Command(program, req.Args...)
	cmd.Env = VADriversEnv(program, req.VADrivers)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = files[0], files[1], files[2]
	cmd.ExtraFiles = files[fixedFiles:]
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	// The folder is reached through a descriptor only: none of the server's
	// folders above it has to be open to this account. The launcher gets it as
	// a descriptor and enters it. Not through /proc/<service>/fd, which only a
	// dumpable service opens to its children (audit V1, zone 12).
	if !o.Confine || !confineIn(cmd, folder) {
		// Unconfined (tests): the child enters it between fork and exec, through
		// its own copy of the descriptor, which a process may always reach.
		cmd.Dir = fmt.Sprintf("/proc/self/fd/%d", folder.Fd())
	}
	// On the caller's processors, as with its priority (followPriority).
	if err := StartOn(cmd, callerCPUs(int(cred.Pid))); err != nil {
		refuse("start: " + err.Error())
		return
	}
	done := make(chan struct{})
	var once sync.Once
	kill := func() { once.Do(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }) }
	go followPriority(int(cred.Pid), cmd.Process.Pid, done)
	go func() {
		for {
			var ctl control
			if _, err := readMessage(c, &ctl, 0); err != nil {
				select {
				case <-done:
				default:
					kill() // the caller is gone: its engine goes too
				}
				return
			}
			sig := syscall.Signal(ctl.Signal)
			switch sig {
			case syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP, syscall.SIGCONT:
				_ = cmd.Process.Signal(sig)
			case syscall.SIGTSTP, syscall.SIGSTOP:
				_ = cmd.Process.Signal(syscall.SIGSTOP)
			}
		}
	}()
	err = cmd.Wait()
	close(done)
	var out outcome
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			out.Signal = int(ws.Signal())
		} else {
			out.Exit = exitErr.ExitCode()
		}
	default:
		out.Exit, out.Error = 1, err.Error()
	}
	_ = writeMessage(c, out, nil)
}

// followPriority gives the engine the caller's priority: the server lowers the
// priority of background work on the process it started, the client.
func followPriority(caller, engine int, done <-chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	applied := 0
	for {
		// getpriority gives 20 - nice.
		if p, err := unix.Getpriority(unix.PRIO_PROCESS, caller); err == nil {
			if nice := 20 - p; nice > applied {
				if unix.Setpriority(unix.PRIO_PROCESS, engine, nice) == nil {
					applied = nice
				}
			}
		}
		select {
		case <-done:
			return
		case <-t.C:
		}
	}
}

// inheritedInput is the input file the caller gave as descriptor 3, or nil.
// Go may hold that number itself, for its processor limit (cpu.max): what it
// opens closes on exec, which a descriptor received through exec never does.
func inheritedInput() *os.File {
	flags, err := unix.FcntlInt(3, unix.F_GETFD, 0)
	if err != nil || flags&unix.FD_CLOEXEC != 0 {
		return nil
	}
	return os.NewFile(3, "input")
}

// RunVia runs a program through the media service, as if it ran here: this
// process's standard streams, folder and descriptor 3 go to it, signals are
// passed on, and its exit becomes this process's. It returns the exit code.
func RunVia(socket, program string, args []string) int {
	// Before anything is opened here: the connection could take number 3.
	input := inheritedInput()
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		fmt.Fprintf(os.Stderr, "media service unreachable: %v\n", err)
		return 125
	}
	defer c.Close()
	folder, err := os.Open(".")
	if err != nil {
		fmt.Fprintf(os.Stderr, "media service: folder: %v\n", err)
		return 125
	}
	defer folder.Close()
	files := []*os.File{os.Stdin, os.Stdout, os.Stderr, folder}
	extra := 0
	if input != nil {
		files = append(files, input)
		extra = 1
	}
	// Signals first: a pause or a stop may come as soon as this has started.
	sigs := make(chan os.Signal, 8)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP, syscall.SIGTSTP, syscall.SIGCONT)
	if err := writeMessage(c, request{Program: program, Args: args, Extra: extra, VADrivers: os.Getenv("LIBVA_DRIVERS_PATH")}, files); err != nil {
		// A caller it refuses is answered at once, and may find it gone.
		var out outcome
		if _, rerr := readMessage(c, &out, 0); rerr == nil && out.Error != "" {
			err = errors.New(out.Error)
		}
		fmt.Fprintf(os.Stderr, "media service: %v\n", err)
		return 125
	}
	for i := 3; i < len(files); i++ {
		files[i].Close() // the service has its own copies now
	}
	go func() {
		for s := range sigs {
			_ = writeMessage(c, control{Signal: int(s.(syscall.Signal))}, nil)
		}
	}()
	var out outcome
	if _, err := readMessage(c, &out, 0); err != nil {
		fmt.Fprintf(os.Stderr, "media service: %v\n", err)
		return 125
	}
	if out.Error != "" {
		fmt.Fprintf(os.Stderr, "media service: %s\n", out.Error)
	}
	if out.Signal != 0 {
		return 128 + out.Signal
	}
	return out.Exit
}

// Listen opens the service's socket, for the given group to reach.
func Listen(path string, gid int) (*net.UnixListener, error) {
	_ = os.Remove(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	mode := os.FileMode(0o666)
	if gid >= 0 {
		if err := os.Chown(path, -1, gid); err != nil {
			l.Close()
			return nil, err
		}
		mode = 0o660
	}
	if err := os.Chmod(path, mode); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

// UIDsOf turns account names or numbers into ids. A dynamic account has no
// line in /etc/passwd: give it by number, or leave the list empty.
func UIDsOf(names []string) ([]int, error) {
	var out []int
	for _, n := range names {
		if uid, err := strconv.Atoi(n); err == nil {
			out = append(out, uid)
			continue
		}
		u, err := lookupUser(n)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}
