//go:build !windows

package ffprobe

import (
	"context"
	"os"
	"os/exec"

	"protoflix/server/internal/storage"

	"protoflix/server/internal/platform/mediaexec"
)

// command hands the confined file to ffprobe as descriptor 3.
func (p *Prober) command(ctx context.Context, root *storage.Root, rel string, args []string) (*exec.Cmd, func(), error) {
	f, err := openInput(root, rel)
	if err != nil {
		return nil, nil, err
	}
	args = append(args, mediaexec.InputArgs(p.path)...)
	cmd := exec.CommandContext(ctx, p.path, args...)
	cmd.ExtraFiles = []*os.File{f} // becomes fd 3 in the child
	cmd.Env = []string{}           // none of the server's settings
	setProcessOptions(cmd)
	mediaexec.Confine(cmd, false)
	return cmd, func() { f.Close() }, nil
}
