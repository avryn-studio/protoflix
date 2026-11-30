// Command blueprint is the official engine of described modules (ADR 0038): the
// same signed program for every module made without code. It introduces itself as
// an engine, receives from the server the module it runs (its graph, checked by
// the server against its manifest), checks it again, and serves the protocol for
// it: settings, check, surfaces, and the roles its graph takes (search,
// transfer, debrid). It reaches nothing but the server: requests go
// through net.fetch, lines through log.write, and what it keeps goes in its data
// folder, the module's.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime/debug"
	"sync"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/engine"
	"protoflix/server/internal/modules/protocol"
)

var version = "dev"

// host gives the engine the server, and nothing else.
type host struct{ p *protocol.Peer }

func (h host) Fetch(ctx context.Context, method, url string, headers map[string][]string, body []byte) (engine.Response, error) {
	var r protocol.FetchResponse
	if err := h.p.Call(ctx, protocol.MethodFetch, protocol.FetchRequest{Method: method, URL: url, Headers: headers, Body: body}, &r); err != nil {
		var e *protocol.Error
		if errors.As(err, &e) {
			return engine.Response{}, errors.New(e.Code)
		}
		return engine.Response{}, errors.New("the server does not answer")
	}
	return engine.Response{Status: r.Status, Headers: r.Headers, Body: r.Body}, nil
}

// Seal and Open have the server seal what the module keeps secret.
func (h host) Seal(ctx context.Context, plaintext []byte) ([]byte, error) {
	var r protocol.Sealed
	if err := h.p.Call(ctx, protocol.MethodSeal, protocol.Sealed{Data: plaintext}, &r); err != nil {
		return nil, errors.New("not sealed")
	}
	return r.Data, nil
}

func (h host) Open(ctx context.Context, sealed []byte) ([]byte, error) {
	var r protocol.Sealed
	if err := h.p.Call(ctx, protocol.MethodOpen, protocol.Sealed{Data: sealed}, &r); err != nil {
		return nil, errors.New("not opened")
	}
	return r.Data, nil
}

func (h host) Log(level, message string) {
	_ = h.p.Notify(protocol.MethodLog, protocol.LogEntry{Level: level, Message: message})
}

// served answers the server. Calls may come before the graph is ready: they wait
// for it, and the settings are kept until then.
type served struct {
	ready chan struct{}
	once  sync.Once

	mu       sync.Mutex
	eng      *engine.Engine
	settings map[string]any
}

func (s *served) engine(ctx context.Context) (*engine.Engine, error) {
	select {
	case <-s.ready:
	case <-ctx.Done():
		return nil, protocol.Errorf(protocol.CodeNotReady, "the graph is not loaded yet")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.eng, nil
}

func (s *served) start(e *engine.Engine) {
	s.mu.Lock()
	s.eng = e
	settings := s.settings
	s.mu.Unlock()
	if settings != nil {
		_ = e.Configure(context.Background(), settings)
	}
	s.once.Do(func() { close(s.ready) })
}

func (s *served) Configure(ctx context.Context, c protocol.Configure) error {
	s.mu.Lock()
	s.settings = c.Settings
	e := s.eng
	s.mu.Unlock()
	if e == nil {
		return nil
	}
	return e.Configure(ctx, c.Settings)
}

func (s *served) Check(ctx context.Context) protocol.CheckResult {
	e, err := s.engine(ctx)
	if err != nil {
		return protocol.CheckResult{State: protocol.CheckError, Message: "le graphe n'est pas chargé"}
	}
	return e.Check(ctx)
}

func (s *served) HandleCall(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case protocol.MethodSurfaceRender:
		var r protocol.SurfaceRequest
		if err := json.Unmarshal(params, &r); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		e, err := s.engine(ctx)
		if err != nil {
			return nil, err
		}
		return e.Render(ctx, r)
	case protocol.MethodSubjectForget:
		var f protocol.SubjectForget
		if err := json.Unmarshal(params, &f); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		e, err := s.engine(ctx)
		if err != nil {
			return nil, err
		}
		if err := e.Forget(f.Subject); err != nil {
			return nil, protocol.Errorf(protocol.CodeUnavailable, "the values kept could not be erased")
		}
		return struct{}{}, nil
	case protocol.MethodSurfaceAction:
		var r protocol.SurfaceActionRequest
		if err := json.Unmarshal(params, &r); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		e, err := s.engine(ctx)
		if err != nil {
			return nil, err
		}
		return e.Action(ctx, r)
	}
	// The requests of a role the graph takes: search, transfer, debrid.
	if _, ok := blueprint.EventOfMethod(method); ok {
		e, err := s.engine(ctx)
		if err != nil {
			return nil, err
		}
		return e.Call(ctx, method, params)
	}
	return nil, protocol.Errorf(protocol.CodeUnknown, "%s", method)
}

// load checks the graph the server gave, against the same manifest.
func load(d *protocol.Described) (*blueprint.Program, error) {
	if d == nil {
		return nil, errors.New("the server gave no module to run")
	}
	g, err := blueprint.ParseBytes(d.Graph)
	if err != nil {
		return nil, err
	}
	return blueprint.Check(g, blueprint.Env{Settings: d.Settings, Surfaces: d.Surfaces, Assets: d.Assets})
}

func main() {
	// The collector works hard well before the sandbox's cap (512 MiB): a graph
	// is budgeted far below, and the cap is the floor if it is not.
	debug.SetMemoryLimit(384 << 20)
	conn, err := protocol.Channel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := serve(context.Background(), conn, "."); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// serve runs the conversation until the server ends it.
func serve(ctx context.Context, conn net.Conn, dir string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := &served{ready: make(chan struct{})}
	p, welcome, wait, err := protocol.Serve(ctx, conn, protocol.Hello{Engine: blueprint.EngineID, Version: version}, s)
	if err != nil {
		return err
	}
	h := host{p}
	prog, err := load(welcome.Described)
	if err != nil {
		// The server checked it: this engine is older, or something is wrong.
		h.Log("error", "engine: "+protocol.Text(err.Error()))
		p.Close()
		_ = wait()
		return err
	}
	e := engine.New(prog, engine.Options{Host: h, Dir: dir})
	s.start(e)
	go e.RunTimers(ctx)
	return wait()
}
