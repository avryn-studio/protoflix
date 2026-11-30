// Command testmod is a module for the tests, confined like any other. What it
// does depends on its file name, and on its settings: copies of one binary stand
// for several modules.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"protoflix/server/internal/modules/protocol"
)

type module struct {
	mu       sync.Mutex
	settings map[string]any
	peer     *protocol.Peer
	forgot   []string
}

func (m *module) Configure(_ context.Context, c protocol.Configure) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings = c.Settings
	return nil
}

func (m *module) text(key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, _ := m.settings[key].(string)
	return s
}

// Check reports, as an error text, what the tests look for.
func (m *module) Check(ctx context.Context) protocol.CheckResult {
	if m.text("key") == "" {
		return protocol.CheckResult{State: protocol.CheckSetup, Message: "no key"}
	}
	if m.text("report") == "" {
		return protocol.CheckResult{State: protocol.CheckOK}
	}
	out := map[string]string{"key": m.text("key"), "pid": strconv.Itoa(os.Getpid())}
	if u := m.text("fetch"); u != "" {
		var r protocol.FetchResponse
		err := m.peer.Call(ctx, protocol.MethodFetch, protocol.FetchRequest{Method: "GET", URL: u}, &r)
		out["fetch"] = fmt.Sprintf("%d %s %v", r.Status, r.Body, err)
	}
	if f := m.text("read"); f != "" {
		_, err := os.ReadFile(f)
		out["read"] = fmt.Sprint(err)
	}
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM, 0)
	if err == nil {
		unix.Close(fd)
	}
	out["socket"] = fmt.Sprint(err)
	out["write"] = fmt.Sprint(os.WriteFile("note", []byte("x"), 0o600))
	b, _ := json.Marshal(out)
	return protocol.CheckResult{State: protocol.CheckError, Message: string(b)}
}

// HandleCall answers surfaces: what it was asked, so the tests see what reached it.
func (m *module) HandleCall(ctx context.Context, method string, params json.RawMessage) (any, error) {
	switch method {
	case protocol.MethodSubjectForget:
		var f protocol.SubjectForget
		if err := json.Unmarshal(params, &f); err != nil {
			return nil, err
		}
		m.mu.Lock()
		m.forgot = append(m.forgot, f.Subject)
		m.mu.Unlock()
		return nil, nil
	case protocol.MethodSurfaceRender, protocol.MethodSurfaceAction:
		var r map[string]any
		if err := json.Unmarshal(params, &r); err != nil {
			return nil, err
		}
		switch r["surface"] {
		case "slow":
			select {
			case <-time.After(10 * time.Second):
			case <-ctx.Done():
			}
		case "big":
			return map[string]any{"blocks": []any{map[string]any{"type": "text", "text": string(make([]byte, 300<<10))}}}, nil
		}
		m.mu.Lock()
		r["forgot"] = m.forgot
		m.mu.Unlock()
		asked, _ := json.Marshal(r)
		return map[string]any{"blocks": []any{map[string]any{"type": "text", "text": string(asked)}}}, nil
	}
	return nil, protocol.Errorf(protocol.CodeUnknown, "%s", method)
}

func main() {
	name := filepath.Base(os.Args[0])
	switch name {
	case "silent": // says nothing, and waits
		time.Sleep(time.Hour)
		return
	case "crash":
		os.Exit(3)
	}
	conn, err := protocol.Channel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(4)
	}
	id := "test.good"
	switch name {
	case "wrongid":
		id = "metadata.tmdb"
	}
	m := &module{}
	if name == "oldproto" {
		// A protocol this server does not speak, sent by hand.
		p := protocol.NewPeer(conn, func(context.Context, string, json.RawMessage) (any, error) { return nil, nil })
		go p.Run(context.Background())
		_ = p.Call(context.Background(), protocol.MethodHello, protocol.Hello{Protocol: 99, Module: "test.good"}, nil)
		time.Sleep(time.Hour)
		return
	}
	p, _, wait, err := protocol.Serve(context.Background(), conn, protocol.Hello{Module: id, Version: "1"}, m)
	if err != nil {
		time.Sleep(time.Hour) // refused: the server ends this process
		return
	}
	m.mu.Lock()
	m.peer = p
	m.mu.Unlock()
	_ = p.Notify(protocol.MethodLog, protocol.LogEntry{Level: "info", Message: "started"})
	_ = wait()
}
