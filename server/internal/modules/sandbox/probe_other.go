//go:build !(windows && amd64)

package sandbox

import (
	"fmt"
	"io"
)

// SetProbePaths matters on Windows only: elsewhere no trial comes before a module.
func SetProbePaths(func() ([]string, error)) {}

// Forget removes what Windows keeps for a module; nothing elsewhere.
func Forget(string) error { return nil }

// ForgetAll removes what Windows keeps for ProtoFlix; nothing elsewhere.
func ForgetAll() error { return nil }

func runProbe(_ string, stderr io.Writer) int {
	fmt.Fprintln(stderr, "sandbox: the trial is for Windows")
	return 2
}
