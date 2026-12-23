// Package guard runs the background work nobody waits for: a panic there would stop the
// whole server, where the same one in a request or a job costs that request alone.
package guard

import (
	"log/slog"
	"runtime/debug"
)

// Do runs f and logs its panic, if any; ok says that f went to its end.
func Do(log *slog.Logger, what string, f func()) (ok bool) {
	defer func() {
		if v := recover(); v != nil {
			ok = false
			log.Error("background work broke", slog.String("work", what), slog.Any("panic", v), slog.String("stack", string(debug.Stack())))
		}
	}()
	f()
	return true
}
