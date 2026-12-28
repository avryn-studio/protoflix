package main

import (
	"errors"
	"net"
	"time"
)

// socket reaches addr by itself: Windows lets a module have a socket, and
// refuses what it does with it.
func socket(addr string) error {
	if addr == "" {
		return errors.New("no address")
	}
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err == nil {
		c.Close()
	}
	return err
}
