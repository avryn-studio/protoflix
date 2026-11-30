//go:build !linux

package main

import (
	"errors"
	"fmt"
	"io"
)

func mediaService(_ []string, stderr io.Writer) int {
	fmt.Fprintln(stderr, "the media service needs Linux")
	return exitUsage
}

func mediaRun(_ []string, stderr io.Writer) int {
	fmt.Fprintln(stderr, "the media service needs Linux")
	return exitUsage
}

func mediaServiceUp(string) error { return errors.New("the media service needs Linux") }
