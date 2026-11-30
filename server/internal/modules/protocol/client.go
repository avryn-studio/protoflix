package protocol

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strconv"
)

// Channel opens the socket a module inherits, named by PROTOFLIX_MODULE_FD. For
// modules written in Go; any language can do the same.
func Channel() (net.Conn, error) {
	fd, err := strconv.Atoi(os.Getenv("PROTOFLIX_MODULE_FD"))
	if err != nil {
		return nil, fmt.Errorf("protocol: PROTOFLIX_MODULE_FD: %w", err)
	}
	f := os.NewFile(uintptr(fd), "channel")
	if f == nil {
		return nil, fmt.Errorf("protocol: no descriptor %d", fd)
	}
	defer f.Close()
	return net.FileConn(f)
}

// ModuleHandler answers the server's calls in a module.
type ModuleHandler interface {
	Configure(ctx context.Context, c Configure) error
	Check(ctx context.Context) CheckResult
}

// CallHandler is what a module adds when it answers more than the common calls.
type CallHandler interface {
	HandleCall(ctx context.Context, method string, params json.RawMessage) (any, error)
}

// Serve runs a module's side: it starts reading, says hello, and returns the
// peer with what was granted. wait blocks until the conversation ends.
func Serve(ctx context.Context, conn net.Conn, hello Hello, h ModuleHandler) (p *Peer, granted Welcome, wait func() error, err error) {
	hello.Protocol = Version
	hello.Binary = true
	p = NewPeer(conn, func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		switch method {
		case MethodConfigure:
			var c Configure
			if err := json.Unmarshal(params, &c); err != nil {
				return nil, Errorf(CodeBadRequest, "settings")
			}
			return struct{}{}, h.Configure(ctx, c)
		case MethodCheck:
			return h.Check(ctx), nil
		}
		if more, ok := h.(CallHandler); ok {
			return more.HandleCall(ctx, method, params)
		}
		return nil, Errorf(CodeUnknown, "no method %s", method)
	})
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	if err := p.Call(ctx, MethodHello, hello, &granted); err != nil {
		p.Close()
		<-done
		return nil, Welcome{}, nil, err
	}
	if granted.Binary {
		p.AllowBinary()
	}
	return p, granted, func() error { return <-done }, nil
}
