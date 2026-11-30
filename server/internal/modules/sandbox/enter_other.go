//go:build !(linux && (amd64 || arm64))

package sandbox

import "errors"

var errUnsupported = errors.New("external modules need Linux on amd64 or arm64")

// enter has neither Landlock nor the filter here: the module does not start.
func enter(Policy, []string) error { return errUnsupported }

// Current reports that nothing confines a module here.
func Current() Confinement { return Confinement{Reason: errUnsupported.Error()} }

// Supported says this build can confine at all.
const Supported = false
