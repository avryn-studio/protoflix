// Package kit is what the official modules share: the channel, their settings, and
// the way out to the network through the server (docs/api/module-protocol.md).
package kit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"protoflix/server/internal/modules/protocol"
)

// Response is what a host answered.
type Response struct {
	Status  int
	Headers map[string][]string
	Body    []byte
}

// Fetcher calls the network. Errors carry no address: a URL may hold a secret.
type Fetcher func(ctx context.Context, method, url string, headers map[string][]string, body []byte) (Response, error)

// Base holds what every module needs. A module embeds it.
type Base struct {
	mu       sync.Mutex
	settings map[string]any
	peer     *protocol.Peer
	ready    chan struct{}
	once     sync.Once
}

func (b *Base) readyChan() chan struct{} {
	b.once.Do(func() { b.ready = make(chan struct{}) })
	return b.ready
}

// Configure keeps the settings. A module that must react has its own.
func (b *Base) Configure(_ context.Context, c protocol.Configure) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.settings = c.Settings
	return nil
}

// Text reads a setting.
func (b *Base) Text(key string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s, _ := b.settings[key].(string)
	return s
}

// Fetch goes through the server. Nothing in a module can open a socket. It waits
// for the conversation: calls can arrive before Run has it, several at once.
func (b *Base) Fetch(ctx context.Context, method, url string, headers map[string][]string, body []byte) (Response, error) {
	select {
	case <-b.readyChan():
	case <-ctx.Done():
		return Response{}, ctx.Err()
	}
	b.mu.Lock()
	p := b.peer
	b.mu.Unlock()
	var r protocol.FetchResponse
	if err := p.Call(ctx, protocol.MethodFetch, protocol.FetchRequest{Method: method, URL: url, Headers: headers, Body: body}, &r); err != nil {
		var e *protocol.Error
		if errors.As(err, &e) {
			return Response{}, errors.New(e.Message)
		}
		return Response{}, errors.New("le serveur ne répond pas")
	}
	return Response{Status: r.Status, Headers: r.Headers, Body: r.Body}, nil
}

// Module is what Run serves.
type Module interface {
	protocol.ModuleHandler
	Kit() *Base
}

// Kit gives Run the shared part of a module.
func (b *Base) Kit() *Base { return b }

// Handler answers the module's own calls.
type Handler func(ctx context.Context, method string, params json.RawMessage) (any, error)

type served struct {
	Module
	handle Handler
}

func (s served) HandleCall(ctx context.Context, method string, params json.RawMessage) (any, error) {
	return s.handle(ctx, method, params)
}

// Run serves the module until the server ends the conversation, then exits.
func Run(id, version string, m Module, handle Handler) {
	conn, err := protocol.Channel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	b := m.Kit()
	p, _, wait, err := protocol.Serve(context.Background(), conn, protocol.Hello{Module: id, Version: version}, served{m, handle})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	b.mu.Lock()
	b.peer = p
	b.mu.Unlock()
	close(b.readyChan())
	if err := wait(); err != nil {
		os.Exit(1)
	}
}
