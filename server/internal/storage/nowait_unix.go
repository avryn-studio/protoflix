//go:build unix

package storage

import "syscall"

// openNoWait opens a pipe or a device without waiting for the other end (Root.Open).
const openNoWait = syscall.O_NONBLOCK
