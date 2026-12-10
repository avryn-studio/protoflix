package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

// jobBench: the quick bench of the conversions (ADR 0062 § 4).
const jobBench = "transcoding.bench"

// benchJob runs the quick bench in the coordinator's worker. The playback
// service it needs is made by the API (runAPI), after the worker's handlers
// are set: it is given here once known.
type benchJob struct {
	play atomic.Pointer[playback.Service]
}

// handlers: local, it times this machine's own chains. A bench waits while
// someone watches, hence the long timeout.
func (b *benchJob) handlers() []jobs.HandlerSpec {
	return []jobs.HandlerSpec{{Type: jobBench, LocalOnly: true, Timeout: 24 * time.Hour,
		Handler: func(ctx context.Context, _ jobs.Lease, _ jobs.Progress) (json.RawMessage, error) {
			play := b.play.Load()
			if play == nil {
				return nil, errors.New("transcoding.bench: the conversions are not ready yet")
			}
			return nil, play.RunBench(ctx)
		}}}
}

// enqueueBench queues the bench, one at a time, and returns the job's id.
func enqueueBench(ctx context.Context, q *jobs.Queue) (string, error) {
	j, _, err := q.Enqueue(ctx, jobs.EnqueueRequest{Type: jobBench, Label: "Banc rapide des conversions",
		Priority: 30, MaxAttempts: 3, IdempotencyKey: jobBench})
	if err != nil {
		return "", err
	}
	return id.Encode(id.Job, j.ID), nil
}

// benchIfDue queues the bench after startup when this machine is not the
// one last measured; never on every start.
func benchIfDue(ctx context.Context, play *playback.Service, q *jobs.Queue, log *slog.Logger) {
	due, err := play.BenchDue(ctx)
	if err != nil {
		log.WarnContext(ctx, "transcoding: quick bench state unreadable", slog.Any("error", err))
		return
	}
	if !due {
		return
	}
	if _, err := enqueueBench(ctx, q); err != nil && ctx.Err() == nil {
		log.WarnContext(ctx, "transcoding: quick bench not queued", slog.Any("error", err))
	}
}
