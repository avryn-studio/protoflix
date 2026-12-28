//go:build !windows

package protocol

import (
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
