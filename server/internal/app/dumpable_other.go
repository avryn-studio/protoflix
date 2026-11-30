//go:build !linux

package app

import "log/slog"

// keepMemoryPrivate has nothing to do where modules do not run (they need Linux).
func keepMemoryPrivate(*slog.Logger) {}
