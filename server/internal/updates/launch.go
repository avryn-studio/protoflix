package updates

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// Launcher runs the server in its container (docker.go): the newest of the
// image's release and the volume's, stopped while the updater holds it.
type Launcher struct {
	App, DataDir string
	// Image is the image's own binary, in ImageVersion.
	Image, ImageVersion string
	Args                []string
	Logf                func(format string, args ...any)
}

const stopWait = time.Minute

// Run returns the server's exit code once it ends by itself, so that the
// container's restart policy applies, or 0 when ctx ends.
func (l Launcher) Run(ctx context.Context) int {
	held := filepath.Join(l.DataDir, FolderName, heldFile)
	for {
		if l.held() {
			if err := os.MkdirAll(filepath.Dir(held), 0o700); err == nil {
				_ = os.WriteFile(held, nil, 0o600)
			}
			l.Logf("launch: held for an update")
			for l.held() {
				select {
				case <-ctx.Done():
					return 0
				case <-time.After(pollInterval):
				}
			}
		}
		_ = os.Remove(held)
		cmd := l.command()
		if err := cmd.Start(); err != nil {
			l.Logf("launch: %v", err)
			return 1
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		code, again := l.watch(ctx, cmd, done)
		if !again {
			return code
		}
	}
}

func (l Launcher) held() bool {
	_, err := os.Stat(filepath.Join(l.App, holdFile))
	return err == nil
}

// command is the newest release's server, with its own interface.
func (l Launcher) command() *exec.Cmd {
	exe, env := l.Image, os.Environ()
	if v := ReadRelease(l.App); v != "" && Newer(v, l.ImageVersion) {
		dir := filepath.Join(l.App, ReleaseDir)
		exe = filepath.Join(dir, "protoflix")
		env = append(env, "PROTOFLIX_WEB_DIR="+filepath.Join(dir, "web"))
		if _, err := os.Stat(filepath.Join(dir, "clients")); err == nil {
			env = append(env, "PROTOFLIX_CLIENTS_DIR="+filepath.Join(dir, "clients"))
		}
		l.Logf("launch: version %s, from the app volume", v)
	} else {
		l.Logf("launch: version %s, from the image", l.ImageVersion)
	}
	cmd := exec.Command(exe, l.Args...)
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = env, nil, os.Stdout, os.Stderr
	return cmd
}

// watch waits for the server to end, or ends it: on ctx, and on a hold, after
// which the loop starts it again.
func (l Launcher) watch(ctx context.Context, cmd *exec.Cmd, done <-chan error) (code int, again bool) {
	for {
		select {
		case err := <-done:
			return exitCode(err), false
		case <-ctx.Done():
			return exitCode(l.end(cmd, done)), false
		case <-time.After(pollInterval):
			if l.held() {
				l.end(cmd, done)
				return 0, true
			}
		}
	}
}

func (l Launcher) end(cmd *exec.Cmd, done <-chan error) error {
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-done:
		return err
	case <-time.After(stopWait):
		_ = cmd.Process.Kill()
		return <-done
	}
}

func exitCode(err error) int {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if c := ee.ExitCode(); c >= 0 {
			return c
		}
		return 1
	}
	if err != nil {
		return 1
	}
	return 0
}
