package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/guardian"
	gstore "protoflix/server/internal/guardian/sqlstore"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/storage"
)

// The library guardian's jobs (ADR 0032).
const (
	jobGuardianChecksum = "guardian.checksum"
	jobGuardianDisks    = "guardian.disks"
	// guardianChecksumEvery: one pass an hour, each at most guardian.PassBudget.
	guardianChecksumEvery = time.Hour
	guardianDisksEvery    = 10 * time.Minute
)

// newGuardian wires the guardian to the libraries and the event bus.
func newGuardian(cfg config.Config, db *sqlitedb.DB, libs *library.Service, bus *events.Bus, log *slog.Logger) *guardian.Service {
	return guardian.New(guardian.Options{
		Store: gstore.New(db),
		Sources: func(ctx context.Context) ([]guardian.SourceRef, error) {
			all, err := libs.Sources(ctx)
			out := make([]guardian.SourceRef, 0, len(all))
			for _, s := range all {
				out = append(out, guardian.SourceRef{ID: s.ID, Root: s.Root, Online: s.State == storage.Online})
			}
			return out, err
		},
		DataDir:     cfg.DataDir,
		RateMiB:     cfg.GuardianRateMiB,
		VerifyEvery: time.Duration(cfg.GuardianVerifyDays) * 24 * time.Hour,
		SmartDir:    cfg.SmartDir,
		Publish: func() {
			bus.Publish("guardian", "updated", map[string]string{}, events.Audience{Admins: true})
		},
		Logger: log.With(slog.String("component", "guardian")),
	})
}

// ensureGuardianJobs schedules the hourly pass and the disk probe.
func ensureGuardianJobs(ctx context.Context, q *jobs.Queue, g *guardian.Service) error {
	if err := q.EnsureRecurring(ctx, jobGuardianDisks, "Santé des disques des bibliothèques", guardianDisksEvery); err != nil {
		return err
	}
	if !g.Enabled() {
		return nil
	}
	return q.EnsureRecurring(ctx, jobGuardianChecksum, "Sommes de contrôle des fichiers", guardianChecksumEvery)
}

// guardianRequester runs a pass now (admin's « Lancer une passe »), with a
// fresh look at the disks.
func guardianRequester(q *jobs.Queue) func(ctx context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		if _, _, err := q.Enqueue(ctx, jobs.EnqueueRequest{Type: jobGuardianDisks, Label: "Santé des disques des bibliothèques",
			Priority: 10, MaxAttempts: 1, IdempotencyKey: "guardian:now"}); err != nil {
			return "", err
		}
		j, _, err := q.Enqueue(ctx, jobs.EnqueueRequest{Type: jobGuardianChecksum, Label: "Sommes de contrôle des fichiers",
			Priority: 10, MaxAttempts: 1, IdempotencyKey: "guardian:now"})
		if err != nil {
			return "", err
		}
		return id.Encode(id.Job, j.ID), nil
	}
}

// guardianHandlers are local: they read the disks.
func guardianHandlers(g *guardian.Service) []jobs.HandlerSpec {
	if g == nil {
		return nil
	}
	return []jobs.HandlerSpec{
		{Type: jobGuardianChecksum, LocalOnly: true, Timeout: guardian.PassBudget + 10*time.Minute,
			Handler: func(ctx context.Context, _ jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
				r, err := g.RunPass(ctx, guardian.PassBudget, p)
				if err != nil {
					return nil, err
				}
				return json.Marshal(r)
			}},
		{Type: jobGuardianDisks, LocalOnly: true, Timeout: 2 * time.Minute,
			Handler: func(ctx context.Context, _ jobs.Lease, _ jobs.Progress) (json.RawMessage, error) {
				r, err := g.ProbeDisks(ctx)
				if err != nil {
					return nil, err
				}
				return json.Marshal(r)
			}},
	}
}
