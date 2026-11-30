package main

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/blueprint/examples"
	"protoflix/server/internal/modules/protocol"
)

// fakeServer plays the server's side of the protocol for one engine.
type fakeServer struct {
	described *protocol.Described
	mu        sync.Mutex
	hello     protocol.Hello
	logs      []string
	greeted   chan struct{}
}

func (f *fakeServer) handle(_ context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case protocol.MethodHello:
		f.mu.Lock()
		_ = json.Unmarshal(params, &f.hello)
		f.mu.Unlock()
		close(f.greeted)
		return protocol.Welcome{Protocol: protocol.Version, Capabilities: []string{}, Described: f.described}, nil
	case protocol.MethodLog:
		var e protocol.LogEntry
		_ = json.Unmarshal(params, &e)
		f.mu.Lock()
		f.logs = append(f.logs, e.Level+": "+e.Message)
		f.mu.Unlock()
		return struct{}{}, nil
	}
	return nil, protocol.Errorf(protocol.CodeUnknown, "%s", method)
}

func described(t *testing.T) *protocol.Described {
	t.Helper()
	manifest, err := os.ReadFile("../../../api/blueprints/examples/exemple-surfaces/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	env, err := examples.Env(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return &protocol.Described{Module: "exemple.decrit", Version: "1.0.0", Graph: examples.Surfaces().JSON(), Settings: env.Settings, Surfaces: env.Surfaces}
}

func start(t *testing.T, d *protocol.Described) (*protocol.Peer, *fakeServer, chan error) {
	t.Helper()
	a, b := net.Pipe()
	f := &fakeServer{described: d, greeted: make(chan struct{})}
	srv := protocol.NewServerPeer(a, f.handle)
	go func() { _ = srv.Run(context.Background()) }()
	done := make(chan error, 1)
	go func() { done <- serve(context.Background(), b, t.TempDir()) }()
	t.Cleanup(func() { srv.Close() })
	return srv, f, done
}

// The engine says it is an engine, takes the module from the welcome, and serves
// its surfaces: calls made before the graph is loaded wait for it.
func TestEngineServesTheModule(t *testing.T) {
	srv, f, _ := start(t, described(t))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Call(ctx, protocol.MethodConfigure, protocol.Configure{Settings: map[string]any{}}, nil); err != nil {
		t.Fatal(err)
	}
	<-f.greeted
	if f.hello.Engine != "engine.blueprint" || f.hello.Module != "" {
		t.Fatalf("hello %+v", f.hello)
	}
	who := "Zm9vYmFyYmF6cXV4"
	var res map[string]any
	if err := srv.Call(ctx, protocol.MethodSurfaceAction, protocol.SurfaceActionRequest{
		SurfaceRequest: protocol.SurfaceRequest{Surface: "page", Subject: who, Locale: "fr"}, Action: "count"}, &res); err != nil {
		t.Fatal(err)
	}
	if res["text"] != "Compteur : 1" {
		t.Fatalf("count %v", res)
	}
	var page map[string]any
	if err := srv.Call(ctx, protocol.MethodSurfaceRender, protocol.SurfaceRequest{Surface: "page", Subject: who, Locale: "en"}, &page); err != nil {
		t.Fatal(err)
	}
	if page["title"] != "Demo" {
		t.Fatalf("page %v", page)
	}
	var check protocol.CheckResult
	if err := srv.Call(ctx, protocol.MethodCheck, struct{}{}, &check); err != nil || check.State != protocol.CheckOK {
		t.Fatalf("check %+v %v", check, err)
	}
	err := srv.Call(ctx, protocol.MethodSurfaceRender, protocol.SurfaceRequest{Surface: "nope", Subject: who}, &page)
	if !protocol.IsCode(err, protocol.CodeBadRequest) {
		t.Errorf("unknown surface: %v", err)
	}
	// An account gone: what was kept under its pseudonym is erased, and the
	// counter starts again.
	if err := srv.Call(ctx, protocol.MethodSubjectForget, protocol.SubjectForget{Subject: who}, nil); err != nil {
		t.Fatal(err)
	}
	if err := srv.Call(ctx, protocol.MethodSurfaceAction, protocol.SurfaceActionRequest{
		SurfaceRequest: protocol.SurfaceRequest{Surface: "page", Subject: who, Locale: "fr"}, Action: "count"}, &res); err != nil || res["text"] != "Compteur : 1" {
		t.Errorf("after forget: %v %v", res, err)
	}
	if err := srv.Call(ctx, protocol.MethodSubjectForget, protocol.SubjectForget{Subject: "../x"}, nil); err == nil {
		t.Error("a bad pseudonym was taken")
	}
}

// A graph that does not pass the checks is not run: the engine says why and ends.
func TestEngineRefusesABadGraph(t *testing.T) {
	d := described(t)
	d.Surfaces = map[string]string{"page": "nav"} // the graph fills surfaces this manifest lacks
	_, f, done := start(t, d)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("ran")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still running")
	}
	// The log line is handled by the server on its own time.
	for i := 0; i < 100; i++ {
		f.mu.Lock()
		n := len(f.logs)
		f.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.logs) == 0 || !strings.Contains(f.logs[0], "surface") {
		t.Errorf("logs %v", f.logs)
	}
}
