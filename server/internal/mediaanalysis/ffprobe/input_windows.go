//go:build windows

package ffprobe

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"protoflix/server/internal/platform/mediaexec"
	"protoflix/server/internal/storage"
)

// command hands the confined file to ffprobe as descriptor 3, through the
// launcher (mediaexec.Give). Without it (engines not confined), Go cannot give a
// descriptor to a program on Windows: a path goes instead. The real location is
// checked to stay inside the source first, so a link cannot lead ffprobe
// elsewhere; only the "file" protocol is allowed.
func (p *Prober) command(ctx context.Context, root *storage.Root, rel string, args []string) (*exec.Cmd, func(), error) {
	f, err := openInput(root, rel) // validates rel and confinement of every component
	if err != nil {
		return nil, nil, err
	}
	if mediaexec.Configured() {
		cmd := exec.CommandContext(ctx, p.path, append(args, mediaexec.InputArgs(p.path)...)...)
		if err := mediaexec.Give(cmd, f); err != nil {
			f.Close()
			return nil, nil, err
		}
		mediaexec.Confine(cmd, false)
		return cmd, func() { f.Close() }, nil
	}
	f.Close()
	base, err := storage.RealPath(root.Path())
	if err != nil {
		return nil, nil, err
	}
	real, err := storage.RealPath(filepath.Join(root.Path(), filepath.FromSlash(rel)))
	if err != nil {
		return nil, nil, err
	}
	if !strings.HasPrefix(strings.ToLower(real), strings.ToLower(base)+string(filepath.Separator)) {
		return nil, nil, fmt.Errorf("ffprobe: %s resolves outside its source", rel)
	}
	args = append(args, "-protocol_whitelist", "file", "-i", "file:"+real)
	return exec.CommandContext(ctx, p.path, args...), func() {}, nil
}
