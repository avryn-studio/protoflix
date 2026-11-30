package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"time"

	"protoflix/server/internal/platform/outbound"
	"protoflix/server/internal/platform/telemetry"
)

// adminHandler serves operator endpoints. They are unauthenticated, which
// is why the listener is disabled by default and must stay on loopback or
// a private network, never behind the public reverse proxy (ADR 0012).
func adminHandler(tel *telemetry.Telemetry) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", tel.MetricsHandler())
	// Registered explicitly on our own mux: importing net/http/pprof also
	// registers on http.DefaultServeMux, which this process never serves.
	mux.HandleFunc("GET /debug/pprof/", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
	return mux
}

func runAdmin(ctx context.Context, addr string, ln net.Listener, tel *telemetry.Telemetry, log *slog.Logger) error {
	if ln == nil {
		var err error
		if ln, err = net.Listen("tcp", addr); err != nil {
			return fmt.Errorf("admin listen %s: %w", addr, err)
		}
	}
	outbound.AddOwnPort(ln.Addr())
	if !isLoopback(ln.Addr()) {
		log.WarnContext(ctx, "admin endpoints (/metrics, /debug/pprof) are unauthenticated and listen beyond loopback; keep them off the public network",
			slog.String("addr", ln.Addr().String()))
	}
	srv := &http.Server{
		Handler:           adminHandler(tel),
		ReadHeaderTimeout: 5 * time.Second,
		// No WriteTimeout: CPU profiles and traces stream for their duration.
		IdleTimeout: time.Minute,
	}
	log.InfoContext(ctx, "admin listening", slog.String("addr", ln.Addr().String()))
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	select {
	case err := <-serveErr:
		return fmt.Errorf("admin serve: %w", err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := srv.Shutdown(shutdownCtx)
	if err != nil {
		_ = srv.Close()
	}
	if serr := <-serveErr; serr != nil && !errors.Is(serr, http.ErrServerClosed) {
		return serr
	}
	return err
}

func isLoopback(a net.Addr) bool {
	tcp, ok := a.(*net.TCPAddr)
	return ok && tcp.IP.IsLoopback()
}
