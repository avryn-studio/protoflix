//go:build windows

package ffprobe

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"protoflix/server/internal/storage"
)

// command passes a path on Windows (Go cannot hand extra descriptors to a
// child there). The real location is checked to stay inside the source
// first, so a link cannot lead ffprobe elsewhere; only the "file" protocol
// is allowed. Windows is a development platform; Linux is the target.
func (p *Prober) command(ctx context.Context, root *storage.Root, rel string, args []string) (*exec.Cmd, func(), error) {
	f, err := openInput(root, rel) // validates rel and confinement of every component
	if err != nil {
		return nil, nil, err
	}
	f.Close()
	base, err := filepath.EvalSymlinks(root.Path())
	if err != nil {
		return nil, nil, err
	}
	real, err := filepath.EvalSymlinks(filepath.Join(root.Path(), filepath.FromSlash(rel)))
	if err != nil {
		return nil, nil, err
	}
	if !strings.HasPrefix(strings.ToLower(real), strings.ToLower(base)+string(filepath.Separator)) {
		return nil, nil, fmt.Errorf("ffprobe: %s resolves outside its source", rel)
	}
	args = append(args, "-protocol_whitelist", "file", "-i", "file:"+real)
	return exec.CommandContext(ctx, p.path, args...), func() {}, nil
}
