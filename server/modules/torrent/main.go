// Command torrent is the BitTorrent module (ADR 0017, 0024): a client of its own,
// in a confined process that holds neither the database nor the keys. It has
// sockets, which a client cannot do without, and nothing else of the server's.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"protoflix/server/internal/downloads/torrentwire"
	"protoflix/server/internal/modules/protocol"
)

// version is set at build time, from the manifest.
var version = "dev"

type module struct{ e *engine }

func intOf(v any) int {
	if f, ok := v.(float64); ok {
		return int(f)
	}
	return 0
}

// Configure applies the administrator's choices; a missing one stays closed.
func (m *module) Configure(_ context.Context, c protocol.Configure) error {
	on := func(key string) bool { b, _ := c.Settings[key].(bool); return b }
	m.e.configure(settings{maxMbps: intOf(c.Settings["max_mbps"]), upload: on("upload"), incoming: on("accept_incoming"), allowLAN: on("allow_lan")})
	return nil
}

// Check has nothing to ask: peers come and go, none is needed to be well.
func (m *module) Check(context.Context) protocol.CheckResult {
	return protocol.CheckResult{State: protocol.CheckOK}
}

func refusal(err error) error {
	switch {
	case errors.Is(err, errBadMagnet):
		return &protocol.Error{Code: torrentwire.CodeBadMagnet, Message: "ce torrent est illisible"}
	case errors.Is(err, errUnknown):
		return &protocol.Error{Code: torrentwire.CodeUnknown, Message: "ce torrent n'est pas en cours"}
	}
	return err
}

// HandleCall answers the server.
func (m *module) HandleCall(_ context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case torrentwire.MethodAdd:
		var in torrentwire.AddRequest
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, &protocol.Error{Code: protocol.CodeBadRequest, Message: "paramètres illisibles"}
		}
		m.e.useDNS(in.DNS)
		st, err := m.e.add(in.Magnet, in.File)
		return st, refusal(err)
	case torrentwire.MethodStatus:
		var in torrentwire.RefRequest
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, &protocol.Error{Code: protocol.CodeBadRequest, Message: "paramètres illisibles"}
		}
		st, err := m.e.status(in.Ref)
		return st, refusal(err)
	case torrentwire.MethodStop:
		var in torrentwire.RefRequest
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, &protocol.Error{Code: protocol.CodeBadRequest, Message: "paramètres illisibles"}
		}
		return struct{}{}, refusal(m.e.stop(in.Ref, in.Delete))
	case torrentwire.MethodPace:
		var in torrentwire.PaceRequest
		if err := json.Unmarshal(params, &in); err != nil || in.Down < 0 || in.Up < 0 {
			return nil, &protocol.Error{Code: protocol.CodeBadRequest, Message: "paramètres illisibles"}
		}
		m.e.setPace(in)
		return struct{}{}, nil
	}
	return nil, &protocol.Error{Code: protocol.CodeUnknown, Message: "appel inconnu"}
}

func main() {
	conn, err := protocol.Channel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	dir, err := os.Getwd() // the data folder, set by the launcher
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	m := &module{e: newEngine(dir)}
	defer m.e.close()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	_, _, wait, err := protocol.Serve(ctx, conn, protocol.Hello{Module: torrentwire.ModuleID, Version: version}, m)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := wait(); err != nil && ctx.Err() == nil {
		m.e.close()
		os.Exit(1)
	}
}
