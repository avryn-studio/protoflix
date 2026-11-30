//go:build !windows

package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"syscall"

	"protoflix/server/internal/platform/mediaexec"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
)

// command hands the confined file to ffmpeg as descriptor 3.
func command(ctx context.Context, path string, spec transcoding.Spec, before, after []string) (*exec.Cmd, func(), error) {
	if spec.Follow != nil {
		// Still downloading: a pipe the server fills (follow.go).
		pr, done, err := followInput(ctx, spec)
		if err != nil {
			return nil, nil, err
		}
		args := append(append([]string{}, before...), mediaexec.InputArgs(path)...)
		cmd := exec.CommandContext(ctx, path, append(args, after...)...)
		cmd.ExtraFiles = []*os.File{pr}
		cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
		return cmd, done, nil
	}
	root, err := storage.OpenRoot(spec.Root)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	f, err := root.Open(spec.RelPath)
	if err != nil {
		return nil, nil, err
	}
	args := append(append([]string{}, before...), mediaexec.InputArgs(path)...)
	cmd := exec.CommandContext(ctx, path, append(args, after...)...)
	cmd.ExtraFiles = []*os.File{f}
	// SIGTERM first: ffmpeg finalises its output; WaitDelay then kills.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	return cmd, func() { f.Close() }, nil
}

func environment() []string { return append([]string{}, driversEnv()...) }
