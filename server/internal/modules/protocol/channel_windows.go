package protocol

import (
	"fmt"
	"net"
	"os"
	"strconv"
)

// Channel opens the pipe a module inherits, whose Windows handle
// PROTOFLIX_MODULE_HANDLE gives, in decimal. It is a duplex pipe of bytes opened
// for overlapped calls, and carries the same frames as the socket under Linux.
func Channel() (net.Conn, error) {
	h, err := strconv.ParseUint(os.Getenv("PROTOFLIX_MODULE_HANDLE"), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("protocol: PROTOFLIX_MODULE_HANDLE: %w", err)
	}
	f := os.NewFile(uintptr(h), "channel")
	if f == nil {
		return nil, fmt.Errorf("protocol: no handle %d", h)
	}
	return PipeConn(f), nil
}

// PipeConn is a pipe opened for overlapped calls, as a connection.
func PipeConn(f *os.File) net.Conn { return pipeConn{f} }

type pipeConn struct{ *os.File }

func (pipeConn) LocalAddr() net.Addr  { return pipeAddr{} }
func (pipeConn) RemoteAddr() net.Addr { return pipeAddr{} }

type pipeAddr struct{}

func (pipeAddr) Network() string { return "pipe" }
func (pipeAddr) String() string  { return "module" }
