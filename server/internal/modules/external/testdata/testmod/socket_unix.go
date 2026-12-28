//go:build !windows

package main

import "golang.org/x/sys/unix"

// socket says whether the module may have a socket at all.
func socket(string) error {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM, 0)
	if err == nil {
		unix.Close(fd)
	}
	return err
}
