package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

// Configuration, by environment:
//
//	PROTOFLIX_RELAY_ADDR      where to listen (default 127.0.0.1:8099: a reverse proxy adds TLS in front)
//	PROTOFLIX_RELAY_DATA      folder of the handles file (default the current one)
//	PROTOFLIX_RELAY_FCM_KEY   Firebase service account key (JSON), kept outside any repository
//	PROTOFLIX_RELAY_FCM_URL   FCM's address, for a trial against a fake one (default https://fcm.googleapis.com)
//
// Without an FCM key the relay still starts and answers, and refuses every
// registration: there is nowhere to deliver.
func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("relay stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	addr := envOr("PROTOFLIX_RELAY_ADDR", "127.0.0.1:8099")
	data := envOr("PROTOFLIX_RELAY_DATA", ".")
	store, err := OpenStore(filepath.Join(data, "handles.json"))
	if err != nil {
		return err
	}
	platforms := map[string]Platform{}
	if path := os.Getenv("PROTOFLIX_RELAY_FCM_KEY"); path != "" {
		fcm, err := NewFCM(path, nil)
		if err != nil {
			return err
		}
		if u := os.Getenv("PROTOFLIX_RELAY_FCM_URL"); u != "" {
			fcm.Endpoint = u
		}
		platforms["fcm"] = fcm
	} else {
		log.Warn("relay: no FCM key: registrations are refused")
	}
	srv := &http.Server{Addr: addr, Handler: NewRelay(store, platforms, log).Handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errs := make(chan error, 1)
	go func() { errs <- srv.ListenAndServe() }()
	// Handles unused for too long go, and the last writes are saved, every hour (audit V1, 6.4).
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				if err := store.Prune(now); err != nil {
					log.Warn("relay: prune", slog.Any("error", err))
				}
			}
		}
	}()
	log.Info("relay listening", slog.String("addr", addr), slog.Int("handles", store.Len()))
	select {
	case err := <-errs:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	_ = store.Prune(time.Now())
	shut, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shut)
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
