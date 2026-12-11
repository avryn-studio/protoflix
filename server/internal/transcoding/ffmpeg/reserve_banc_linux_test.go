package ffmpeg

import (
	"context"
	"path/filepath"
	"testing"

	"protoflix/server/internal/platform/mediaexec"
)

// reserveTestService runs a media service here, for TestReserveSeeks, and has
// the engines start through it.
func reserveTestService(t *testing.T, engines ...string) {
	sock := filepath.Join(t.TempDir(), "media.sock")
	ln, err := mediaexec.Listen(sock, -1)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	programs := map[string]string{}
	for _, p := range engines {
		real, _ := filepath.EvalSymlinks(p)
		programs[filepath.Base(real)] = real
	}
	go mediaexec.Serve(ctx, ln, mediaexec.ServiceOptions{Programs: programs, Confine: true}) //nolint:errcheck
	mediaexec.UseService(sock)
}
