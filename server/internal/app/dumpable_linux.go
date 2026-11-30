package app

import (
	"log/slog"

	"golang.org/x/sys/unix"
)

// keepMemoryPrivate makes the server not "dumpable": its /proc files (mem, environ, maps) then belong
// to root, and another process of the same account cannot read nor write them. Without Landlock (the
// Pixel 6), a module runs as the server's own user: this keeps it from writing into the server's
// memory, though not from the files the account owns (audit V1, 5.2). No core dump either: it would
// hold the keys.
func keepMemoryPrivate(log *slog.Logger) {
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		log.Warn("server memory left open to processes of its account", slog.Any("error", err))
	}
}
