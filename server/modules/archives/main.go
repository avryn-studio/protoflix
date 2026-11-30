// Command archives is the archives module (ADR 0035, §6): it opens RAR archives
// in a confined process that holds neither the database nor the keys, has no
// network and writes nothing. It reads the archive through the server and hands
// back the bytes of one file at a time; the server writes them, under its own
// bounds, and trusts none of what it is told.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	"protoflix/server/internal/downloads/archivewire"
	"protoflix/server/internal/modules/protocol"
)

// version is set at build time, from the manifest.
var version = "dev"

type module struct {
	peer atomic.Pointer[protocol.Peer]
	a    *archives
}

// Configure has nothing to apply: the module has no setting.
func (m *module) Configure(context.Context, protocol.Configure) error { return nil }

// Check has nothing to ask: there is no service behind it.
func (m *module) Check(context.Context) protocol.CheckResult {
	return protocol.CheckResult{State: protocol.CheckOK}
}

func badRequest() error {
	return &protocol.Error{Code: protocol.CodeBadRequest, Message: "paramètres illisibles"}
}

// HandleCall answers the server.
func (m *module) HandleCall(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case archivewire.MethodList:
		var in archivewire.ListRequest
		if json.Unmarshal(params, &in) != nil {
			return nil, badRequest()
		}
		return m.a.list(ctx, in)
	case archivewire.MethodRead:
		var in archivewire.ReadRequest
		if json.Unmarshal(params, &in) != nil {
			return nil, badRequest()
		}
		return m.a.read(ctx, in)
	case archivewire.MethodClose:
		var in archivewire.Archive
		if json.Unmarshal(params, &in) != nil {
			return nil, badRequest()
		}
		m.a.close(in.Ref)
		return struct{}{}, nil
	}
	return nil, &protocol.Error{Code: protocol.CodeUnknown, Message: "appel inconnu"}
}

// fetch asks the server for bytes of an archive.
func (m *module) fetch(ctx context.Context, ref string, off int64, n int) ([]byte, error) {
	p := m.peer.Load()
	if p == nil {
		return nil, &protocol.Error{Code: protocol.CodeNotReady, Message: "pas encore présenté"}
	}
	var out archivewire.SourceResult
	err := p.Call(ctx, archivewire.MethodSource, archivewire.SourceRequest{Ref: ref, Offset: off, Length: n}, &out)
	return out.Data, err
}

func main() {
	conn, err := protocol.Channel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	m := &module{}
	m.a = newArchives(m.fetch)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	p, _, wait, err := protocol.Serve(ctx, conn, protocol.Hello{Module: archivewire.ModuleID, Version: version}, m)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	m.peer.Store(p)
	if err := wait(); err != nil && ctx.Err() == nil {
		os.Exit(1)
	}
}
