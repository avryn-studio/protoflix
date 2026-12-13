package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	modstore "protoflix/server/internal/modules/store"
)

// moduleSocket is where `protoflix module update` speaks to the running server.
const moduleSocket = "modules.sock"

const onlyRoot = "only root may ask: use sudo. In a container, update the modules from the administration"

const maxModuleRequest = 64 << 10

type moduleUpdateRequest struct {
	Modules []string `json:"modules"`
}

type moduleUpdateAnswer struct {
	Updates []modstore.LocalUpdate `json:"updates"`
	Error   string                 `json:"error,omitempty"`
}

type moduleUpdater func(ctx context.Context, only []string) ([]modstore.LocalUpdate, error)

// serveModuleUpdates answers root, and nobody else: on a kernel without Landlock a
// module runs as the server's account, and must not be able to ask for updates.
// The kernel says who calls.
func serveModuleUpdates(ctx context.Context, dataDir string, log *slog.Logger, update moduleUpdater) {
	serveModuleUpdatesFor(ctx, dataDir, 0, log, update)
}

func serveModuleUpdatesFor(ctx context.Context, dataDir string, uid uint32, log *slog.Logger, update moduleUpdater) {
	path := filepath.Join(dataDir, moduleSocket)
	_ = os.Remove(path) // left by a stop
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		log.WarnContext(ctx, "modules: `protoflix module update` will not work", slog.Any("error", err))
		return
	}
	_ = os.Chmod(path, 0o600)
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	for {
		c, err := l.AcceptUnix()
		if err != nil {
			if ctx.Err() == nil {
				log.WarnContext(ctx, "modules: `protoflix module update` stopped working", slog.Any("error", err))
			}
			l.Close()
			return
		}
		// One at a time: the store does one operation at a time too.
		answerModuleUpdate(ctx, c, uid, log, update)
	}
}

func answerModuleUpdate(ctx context.Context, c *net.UnixConn, uid uint32, log *slog.Logger, update moduleUpdater) {
	defer c.Close()
	answer := func(a moduleUpdateAnswer) {
		_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_ = json.NewEncoder(c).Encode(a)
	}
	caller, err := callerOf(c)
	if err != nil || caller != uid {
		log.WarnContext(ctx, "modules: refused a local update request", slog.Int64("uid", int64(caller)))
		answer(moduleUpdateAnswer{Error: onlyRoot})
		return
	}
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	var req moduleUpdateRequest
	if err := json.NewDecoder(io.LimitReader(c, maxModuleRequest)).Decode(&req); err != nil {
		answer(moduleUpdateAnswer{Error: "bad request"})
		return
	}
	done, err := update(ctx, req.Modules)
	a := moduleUpdateAnswer{Updates: done}
	if err != nil {
		a.Error = err.Error()
	}
	answer(a)
}

func callerOf(c *net.UnixConn) (uint32, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return 0, err
	}
	var cred *unix.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return 0, err
	}
	if cerr != nil {
		return 0, cerr
	}
	return cred.Uid, nil
}

// AskModuleUpdate asks the server running on this data directory to update its
// official modules; only limits it to these.
func AskModuleUpdate(ctx context.Context, dataDir string, only []string) ([]modstore.LocalUpdate, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", filepath.Join(dataDir, moduleSocket))
	if errors.Is(err, os.ErrPermission) {
		return nil, errors.New(onlyRoot)
	}
	if err != nil {
		return nil, fmt.Errorf("is the server running? %w", err)
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	if err := json.NewEncoder(c).Encode(moduleUpdateRequest{Modules: only}); err != nil {
		// Refused before it read: its answer says why.
		if !errors.Is(err, unix.EPIPE) {
			return nil, err
		}
	}
	var a moduleUpdateAnswer
	if err := json.NewDecoder(io.LimitReader(c, 1<<20)).Decode(&a); err != nil {
		return nil, fmt.Errorf("the server did not answer: %w", err)
	}
	if a.Error != "" {
		return nil, errors.New(a.Error)
	}
	return a.Updates, nil
}
