package app

import (
	"context"
	"log/slog"

	"protoflix/server/internal/events"
	"protoflix/server/internal/guardian"
	"protoflix/server/internal/installkey"
	"protoflix/server/internal/notify"
	nstore "protoflix/server/internal/notify/sqlstore"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/logging"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
)

// newNotify wires the notifications (ADR 0034) to what they follow: the event
// bus, the guardian's open alerts, and the updates' offer; and, with a relay
// set (PROTOFLIX_PUSH_RELAY), to the phones registered for push.
func newNotify(cfg config.Config, db *sqlitedb.DB, bus *events.Bus, guard *guardian.Service, meta *metadataParts, log *slog.Logger) (*notify.Service, error) {
	log = log.With(slog.String("component", "notify"))
	o := notify.Options{Store: nstore.New(db), Bus: bus, Logger: log}
	if cfg.PushRelay != "" {
		key, err := secretbox.LoadOrCreateKey(cfg.DataDir)
		if err != nil {
			return nil, err
		}
		box, err := secretbox.New(key)
		if err != nil {
			return nil, err
		}
		install, err := notify.LoadOrCreateInstallKey(cfg.DataDir)
		if err != nil {
			return nil, err
		}
		o.Targets = nstore.NewTargets(db, box)
		o.Pusher = notify.NewPusher(cfg.PushRelay, install, o.Targets, log)
		if acts, err := installkey.LoadHistory(cfg.DataDir); err == nil {
			o.Pusher.SetSuccession(installkey.Header(acts))
		}
		log.Info("push through the relay", slog.String("relay", cfg.PushRelay))
	}
	if guard != nil {
		o.Guardian = func(ctx context.Context) ([]notify.Alert, error) {
			ov, err := guard.Overview(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]notify.Alert, 0, len(ov.Alerts))
			for _, a := range ov.Alerts {
				out = append(out, notify.Alert{ID: a.ID, Kind: a.Kind, Severity: a.Severity})
			}
			return out, nil
		}
	}
	if meta != nil && meta.updates != nil {
		o.Update = func() (string, string) {
			st := meta.updates.Status()
			if st.Latest == nil {
				return st.State, ""
			}
			return st.State, st.Latest.Version
		}
	}
	if recent := logging.RecentOf(log); recent != nil {
		o.Errors = func() []notify.ErrorGroup {
			snap := recent.Snapshot(slog.LevelError)
			out := make([]notify.ErrorGroup, 0, len(snap.Groups))
			for _, g := range snap.Groups {
				out = append(out, notify.ErrorGroup{ID: g.ID, Level: g.Level, Component: g.Component, Message: g.Message, Counted: g.Counted, FirstSeen: g.FirstSeen})
			}
			return out
		}
	}
	return notify.New(o), nil
}
