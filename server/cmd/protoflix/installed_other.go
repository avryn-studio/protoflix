//go:build !windows

package main

import "io"

// packageEnvFile holds the service's settings in the Debian package and install.sh: an administrator in
// a shell does not have them in their environment.
var packageEnvFile = "/etc/protoflix/protoflix.env"

func asService([]string, io.Writer) (int, bool) { return 0, false }

func updateService(stderr io.Writer) int { return windowsOnly("update-service", stderr) }

func shareCmd(_ []string, _, stderr io.Writer) int { return windowsOnly("share", stderr) }

func windowsOnly(name string, stderr io.Writer) int {
	_, _ = io.WriteString(stderr, name+": Windows only\n")
	return exitUsage
}
