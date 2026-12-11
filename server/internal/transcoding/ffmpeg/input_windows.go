//go:build windows

package ffmpeg

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
)

// command passes a checked path on Windows (Go cannot hand extra
// descriptors to a child there): the real location must stay inside the
// source. Windows is a development platform; Linux is the target.
func command(ctx context.Context, path string, spec transcoding.Spec, before, after []string) (*exec.Cmd, func(), error) {
	if spec.Follow != nil {
		// Still downloading: a pipe the server fills (follow.go), as stdin.
		pr, done, err := followInput(ctx, spec)
		if err != nil {
			return nil, nil, err
		}
		args := append(append([]string{}, before...), "-protocol_whitelist", "pipe", "-i", "pipe:0")
		cmd := exec.CommandContext(ctx, path, append(args, after...)...)
		cmd.Stdin = pr
		return cmd, done, nil
	}
	real, err := checkedPath(spec)
	if err != nil {
		return nil, nil, err
	}
	args := append(append([]string{}, before...), "-protocol_whitelist", "file", "-i", "file:"+real)
	return exec.CommandContext(ctx, path, append(args, after...)...), func() {}, nil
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
	base, err := filepath.EvalSymlinks(root.Path())
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(filepath.Join(root.Path(), filepath.FromSlash(spec.RelPath)))
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(strings.ToLower(real), strings.ToLower(base)+string(filepath.Separator)) {
		return "", fmt.Errorf("%s resolves outside its source", spec.RelPath)
	}
	return real, nil
}
