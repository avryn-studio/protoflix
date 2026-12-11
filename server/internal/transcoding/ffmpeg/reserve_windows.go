//go:build windows

package ffmpeg

import (
	"io"
	"os"
	"os/exec"

	"protoflix/server/internal/transcoding"
)

// reserveControl: the reserve's standard input, a pipe. The file is read by
// its path (command, Windows): nothing goes with the command.
type reserveControl struct{ w io.WriteCloser }

func newReserveControl(cmd *exec.Cmd) (reserveControl, error) {
	w, err := cmd.StdinPipe()
	return reserveControl{w: w}, err
}

func (reserveControl) started() {}

func (c reserveControl) close() { c.w.Close() }

// needsFolder: yes, a folder a process works in cannot be renamed on Windows.
func (reserveControl) needsFolder() bool { return true }

func (c reserveControl) send(data []byte, _ *os.File) error {
	_, err := c.w.Write(data)
	if cerr := c.w.Close(); err == nil {
		err = cerr
	}
	return err
}

func (r *reserve) moveInto(dir string) error {
	r.cd = dir
	return nil
}

func reserveInput(_ string, spec transcoding.Spec) ([]string, *os.File, error) {
	real, err := checkedPath(spec)
	if err != nil {
		return nil, nil, err
	}
	return []string{"-protocol_whitelist", "file", "-i", "file:" + real}, nil, nil
}

func terminate(cmd *exec.Cmd) error { return cmd.Process.Kill() }
