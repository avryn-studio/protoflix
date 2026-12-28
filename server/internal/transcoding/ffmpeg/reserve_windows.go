//go:build windows

package ffmpeg

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"protoflix/server/internal/platform/mediaexec"
	"protoflix/server/internal/transcoding"
)

// reserveControl: the reserve's standard input, a pipe. Confined, the reserve
// starts with an empty file as descriptor 3, which the film replaces when the
// command is sent (mediaexec.Swap): it could open neither by a path.
type reserveControl struct {
	w     io.WriteCloser
	cmd   *exec.Cmd
	empty *os.File // nil when not confined
}

func newReserveControl(cmd *exec.Cmd) (reserveControl, error) {
	c := reserveControl{cmd: cmd}
	if mediaexec.Configured() {
		f, err := os.Create(filepath.Join(cmd.Dir, "film"))
		if err != nil {
			return c, err
		}
		c.empty = f
		if err := mediaexec.Give(cmd, f); err != nil {
			f.Close()
			return c, err
		}
	}
	w, err := cmd.StdinPipe()
	if err != nil && c.empty != nil {
		c.empty.Close()
	}
	c.w = w
	return c, err
}

func (reserveControl) started() {}

func (c reserveControl) close() {
	c.w.Close()
	if c.empty != nil {
		c.empty.Close()
	}
}

// needsFolder: yes, a folder a process works in cannot be renamed on Windows.
func (reserveControl) needsFolder() bool { return true }

func (c reserveControl) send(data []byte, f *os.File) error {
	defer c.close()
	if f != nil {
		if err := mediaexec.Swap(c.cmd, f); err != nil {
			return err
		}
	}
	_, err := c.w.Write(data)
	if cerr := c.w.Close(); err == nil {
		err = cerr
	}
	return err
}

func (r *reserve) moveInto(dir string) error {
	if r.ctl.empty != nil {
		if err := mediaexec.LetInto(dir, r.dir); err != nil {
			return err
		}
		// Tried with the empty file first: a reserve that cannot take the film
		// is given up here, where an ordinary start still follows.
		if err := mediaexec.Swap(r.cmd, r.ctl.empty); err != nil {
			return err
		}
	}
	r.cd = dir
	return nil
}

func reserveInput(path string, spec transcoding.Spec) ([]string, *os.File, error) {
	if mediaexec.Configured() {
		f, err := openConfined(spec)
		return mediaexec.InputArgs(path), f, err
	}
	real, err := checkedPath(spec)
	if err != nil {
		return nil, nil, err
	}
	return []string{"-protocol_whitelist", "file", "-i", "file:" + real}, nil, nil
}

func terminate(cmd *exec.Cmd) error { return cmd.Process.Kill() }
