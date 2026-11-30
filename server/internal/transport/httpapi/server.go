package httpapi

import (
	"log/slog"
	"net/http"
	"time"
)

// NewServer wraps h with conservative timeouts. WriteTimeout is left at
// zero on purpose: media responses (Range, HLS segments) can legitimately
// stream for a long time; per-route deadlines will use http.ResponseController.
func NewServer(addr string, h http.Handler, log *slog.Logger) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
}
