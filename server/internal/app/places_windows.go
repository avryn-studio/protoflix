package app

import (
	"log/slog"

	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/winapp"
)

// openedPlaces are the folders and shares the administrator opened to the
// server from the setup program's window (ADR 0075). Read each time: they change
// while the server runs. A server that is not installed has none.
func openedPlaces(log *slog.Logger) func() []library.Place {
	l, err := winapp.Installed()
	if err != nil {
		return nil
	}
	return func() []library.Place {
		var out []library.Place
		folders, err := winapp.MediaFolders(l)
		if err != nil {
			log.Warn("folders opened to the server unread", slog.Any("error", err))
		}
		for _, f := range folders {
			out = append(out, library.Place{Path: f.Path})
		}
		shares, err := winapp.Shares(l)
		if err != nil {
			log.Warn("shares unread", slog.Any("error", err))
		}
		for _, s := range shares {
			out = append(out, library.Place{Path: s.Path, Network: true})
		}
		return out
	}
}
