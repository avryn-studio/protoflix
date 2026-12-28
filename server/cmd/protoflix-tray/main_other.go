//go:build !windows

// Command protoflix-tray is the icon of ProtoFlix beside the clock of Windows
// (ADR 0075, §9). It exists there only.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "protoflix-tray is for Windows")
	os.Exit(2)
}
