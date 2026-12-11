//go:build !windows

package ffmpeg

import (
	"net"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"

	"protoflix/server/internal/platform/mediaexec"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
)

// reserveControl: a pair of stream sockets, the reserve's standard input. The
// file to read goes with the command (SCM_RIGHTS): the reserve could not open
// it, confined or not.
type reserveControl struct {
	conn  *net.UnixConn
	child *os.File
}

func newReserveControl(cmd *exec.Cmd) (reserveControl, error) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return reserveControl{}, err
	}
	child := os.NewFile(uintptr(fds[1]), "reserve-stdin")
	ours := os.NewFile(uintptr(fds[0]), "reserve-control")
	c, err := net.FileConn(ours)
	ours.Close()
	if err != nil {
		child.Close()
		return reserveControl{}, err
	}
	cmd.Stdin = child
	return reserveControl{conn: c.(*net.UnixConn), child: child}, nil
}

// started: the child has its end.
func (c reserveControl) started() { c.child.Close() }

func (c reserveControl) close() { c.conn.Close() }

// needsFolder: no, the reserve's folder becomes the run's (moveInto).
func (reserveControl) needsFolder() bool { return false }

func (c reserveControl) send(data []byte, f *os.File) error {
	defer c.conn.Close()
	var oob []byte
	if f != nil {
		oob = unix.UnixRights(int(f.Fd()))
	}
	n, _, err := c.conn.WriteMsgUnix(data, oob, nil)
	if err != nil {
		return err
	}
	if _, err := c.conn.Write(data[n:]); err != nil {
		return err
	}
	return c.conn.CloseWrite()
}

// moveInto makes the reserve's folder the run's: dir, made empty by the
// manager, is replaced by it. The process stays in it (its working folder is
// the folder itself, not its name), and so do the rules of its confinement.
func (r *reserve) moveInto(dir string) error {
	if err := os.Remove(dir); err != nil {
		return err
	}
	if err := os.Rename(r.dir, dir); err != nil {
		_ = os.Mkdir(dir, 0o700)
		return err
	}
	r.dir, r.cd = dir, dir
	return nil
}

// reserveInput: what command passes as descriptor 3, sent instead.
func reserveInput(path string, spec transcoding.Spec) ([]string, *os.File, error) {
	root, err := storage.OpenRoot(spec.Root)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	f, err := root.Open(spec.RelPath)
	if err != nil {
		return nil, nil, err
	}
	args := mediaexec.InputArgs(path)
	for i, a := range args {
		switch {
		case a == "3" && i > 0 && args[i-1] == "-fd":
			args[i] = "@IN@"
		case a == "file:/dev/fd/3":
			args[i] = "file:/dev/fd/@IN@"
		}
	}
	return args, f, nil
}

func terminate(cmd *exec.Cmd) error { return cmd.Process.Signal(syscall.SIGTERM) }
