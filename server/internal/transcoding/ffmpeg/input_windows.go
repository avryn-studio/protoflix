//go:build windows

package ffmpeg

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"protoflix/server/internal/platform/mediaexec"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
)

// command hands the confined file to ffmpeg as descriptor 3, through the
// launcher (mediaexec.Give). Without it (engines not confined), Go cannot give a
// descriptor to a program on Windows: a checked path goes instead, whose real
// location must stay inside the source.
func command(ctx context.Context, path string, spec transcoding.Spec, before, after []string) (*exec.Cmd, func(), error) {
	if spec.Follow != nil {
		// Still downloading: a pipe the server fills (follow.go), as stdin.
		pr, done, err := followInput(ctx, spec)
		if err != nil {
			return nil, nil, err
		}
		args := append(append([]string{}, before...), mediaexec.PipeInputArgs()...)
		cmd := exec.CommandContext(ctx, path, append(args, after...)...)
		cmd.Stdin = pr
		return cmd, done, nil
	}
	if mediaexec.Configured() {
		f, err := openConfined(spec)
		if err != nil {
			return nil, nil, err
		}
		args := append(append([]string{}, before...), mediaexec.InputArgs(path)...)
		cmd := exec.CommandContext(ctx, path, append(args, after...)...)
		if err := mediaexec.Give(cmd, f); err != nil {
			f.Close()
			return nil, nil, err
		}
		return cmd, func() { f.Close() }, nil
	}
	real, err := checkedPath(spec)
	if err != nil {
		return nil, nil, err
	}
	args := append(append([]string{}, before...), "-protocol_whitelist", "file", "-i", "file:"+real)
	return exec.CommandContext(ctx, path, append(args, after...)...), func() {}, nil
}

func openConfined(spec transcoding.Spec) (*os.File, error) {
	root, err := storage.OpenRoot(spec.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(spec.RelPath)
}

func environment() []string {
	return []string{"SystemRoot=" + os.Getenv("SystemRoot"), "PATH=" + os.Getenv("PATH")}
}

// checkedPath is the real location of the file spec reads, which must stay
// inside its source.
func checkedPath(spec transcoding.Spec) (string, error) {
	root, err := storage.OpenRoot(spec.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	f, err := root.Open(spec.RelPath)
	if err != nil {
		return "", err
	}
	f.Close()
	base, err := storage.RealPath(root.Path())
	if err != nil {
		return "", err
	}
	real, err := storage.RealPath(filepath.Join(root.Path(), filepath.FromSlash(spec.RelPath)))
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(strings.ToLower(real), strings.ToLower(base)+string(filepath.Separator)) {
		return "", fmt.Errorf("%s resolves outside its source", spec.RelPath)
	}
	return real, nil
}
