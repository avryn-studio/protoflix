// Package ffprobe implements mediaanalysis.Prober with the ffprobe binary.
//
// Security (docs/security/transcoder-hardening.md):
//
//   - the file is opened by the server through the source's os.Root and
//     handed to ffprobe as file descriptor 3 ("-fd 3 -i fd:"), with
//     "-protocol_whitelist fd": ffprobe never sees a path and cannot open
//     anything else (no file:, http:, concat lists, symlinks outside the
//     source). On Windows, where Go cannot pass extra descriptors, a path is
//     used after checking that its real location stays inside the source;
//
//   - arguments are passed separately, never through a shell;
//
//   - a timeout bounds each probe, stdout and stderr are bounded, and
//     the process is killed with its context.
package ffprobe

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/storage"
)

// Prober runs ffprobe.
type Prober struct {
	path    string
	timeout time.Duration
	engine  string
}

// New returns a prober for the ffprobe binary at path (absolute). An empty
// path yields a prober that always returns ErrEngineMissing.
func New(ctx context.Context, path string) *Prober {
	p := &Prober{path: path, timeout: 60 * time.Second}
	if path != "" {
		out, err := exec.CommandContext(ctx, path, "-hide_banner", "-version").Output()
		if err == nil {
			first, _, _ := strings.Cut(string(out), "\n")
			if v := versionOf(first); v != "" {
				p.engine = "ffprobe " + v
			}
		}
	}
	return p
}

func versionOf(firstLine string) string {
	f := strings.Fields(firstLine) // "ffprobe version 7.1.5-0+deb13u1 Copyright ..."
	if len(f) >= 3 && f[1] == "version" {
		return f[2]
	}
	return ""
}

// Engine returns "ffprobe <version>", or "" when unavailable.
func (p *Prober) Engine() string { return p.engine }

var _ ma.Prober = (*Prober)(nil)

const (
	maxStdout = 16 << 20 // a pathological file with thousands of streams/chapters
	maxStderr = 8 << 10
)

// Probe analyses rel inside root.
func (p *Prober) Probe(ctx context.Context, root *storage.Root, rel string) (ma.Analysis, error) {
	if p.path == "" {
		return ma.Analysis{}, ma.ErrEngineMissing
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	args := []string{"-hide_banner", "-v", "error", "-print_format", "json", "-show_format", "-show_streams", "-show_chapters"}
	cmd, closeInput, err := p.command(ctx, root, rel, args)
	if err != nil {
		return ma.Analysis{}, err
	}
	defer closeInput()

	var stdout, stderr limitedBuffer
	stdout.max, stderr.max = maxStdout, maxStderr
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 2 * time.Second
	err = cmd.Run()
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		return ma.Analysis{}, fmt.Errorf("ffprobe: timed out after %s", p.timeout)
	case ctx.Err() != nil:
		return ma.Analysis{}, ctx.Err()
	case errors.Is(err, exec.ErrNotFound):
		return ma.Analysis{}, ma.ErrEngineMissing
	case err != nil:
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return ma.Analysis{}, fmt.Errorf("%w: %s", ma.ErrUnreadable, firstLine(stderr.String()))
		}
		return ma.Analysis{}, fmt.Errorf("ffprobe: %w", err)
	case stdout.truncated:
		return ma.Analysis{}, fmt.Errorf("%w: ffprobe output too large", ma.ErrUnreadable)
	}
	a, err := Normalize(stdout.Bytes(), p.engine)
	if err != nil {
		return ma.Analysis{}, err
	}
	if len(a.Streams) == 0 {
		return ma.Analysis{}, fmt.Errorf("%w: no stream found", ma.ErrUnreadable)
	}
	p.readFirstFrame(ctx, root, rel, &a)
	p.readWPP(ctx, root, rel, &a)
	return a, nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i > 0 {
		s = s[:i]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

// limitedBuffer keeps at most max bytes and remembers it dropped some.
type limitedBuffer struct {
	bytes.Buffer
	max       int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	room := b.max - b.Len()
	if room <= 0 {
		b.truncated = b.truncated || len(p) > 0
		return len(p), nil
	}
	if len(p) > room {
		b.truncated = true
		b.Buffer.Write(p[:room])
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

var _ io.Writer = (*limitedBuffer)(nil)

// openInput opens rel through the confined root.
func openInput(root *storage.Root, rel string) (*os.File, error) {
	f, err := root.Open(rel)
	if err != nil {
		return nil, fmt.Errorf("ffprobe: open %s: %w", rel, err)
	}
	return f, nil
}
