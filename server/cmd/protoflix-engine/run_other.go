//go:build !linux

package main

import (
	"fmt"
	"os"
)

func mediaRun([]string) int {
	fmt.Fprintln(os.Stderr, "the media service needs Linux")
	return 2
}
