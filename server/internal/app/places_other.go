//go:build !windows

package app

import (
	"log/slog"

	"protoflix/server/internal/library"
)

// openedPlaces are for an installation on Windows; elsewhere the disks say it all.
func openedPlaces(*slog.Logger) func() []library.Place { return nil }
