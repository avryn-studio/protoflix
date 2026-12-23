package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/quality"
	qstore "protoflix/server/internal/quality/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/transcoding"
	"protoflix/server/internal/transcoding/ffmpeg"
)

// Quality control (ADR 0072): an hourly pass over what is new or changed, that
// does nothing while the module is off, and whole files read when asked.
const (
	jobQualityCheck   = "quality.check"
	jobQualityRead    = "quality.read"
	qualityCheckLabel = "Contrôle qualité de la bibliothèque"
	qualityReadLabel  = "Lecture complète d’un fichier"
	qualityCheckEvery = time.Hour
	// qualityReadTime bounds the reading of one file; the engine has its own
	// bound, from the length of the film.
	qualityReadTime = 24 * time.Hour
)

func newQuality(cfg config.Config, db *sqlitedb.DB, q *jobs.Queue, bus *events.Bus, log *slog.Logger) *quality.Service {
	o := quality.Options{
		Store: qstore.New(db),
		Start: func(ctx context.Context) (string, error) {
			return enqueued(q.Enqueue(ctx, jobs.EnqueueRequest{Type: jobQualityCheck, Label: qualityCheckLabel, Priority: 10, MaxAttempts: 1, IdempotencyKey: "quality:now"}))
		},
		Read: func(ctx context.Context, file id.ID) (string, error) {
			f := id.Encode(id.File, file)
			return enqueued(q.Enqueue(ctx, jobs.EnqueueRequest{Type: jobQualityRead, Label: qualityReadLabel, Priority: 20, MaxAttempts: 4,
				IdempotencyKey: f, Payload: qualityRead{FileID: f}}))
		},
		Live: translationQueue{q}.Live,
		Publish: func() {
			bus.Publish("quality", "updated", map[string]string{}, events.Audience{Admins: true})
		},
		Logger: log.With(slog.String("component", "quality")),
	}
	if cfg.FFmpegPath != "" {
		o.Inspector = qualityEngine{ffmpeg.Engine{Path: cfg.FFmpegPath}}
		o.Broken = func(err error) bool { return errors.Is(err, transcoding.ErrStart) }
	}
	return quality.New(o)
}

type qualityRead struct {
	FileID string `json:"file_id"`
}

func enqueued(j jobs.Job, _ bool, err error) (string, error) {
	if err != nil {
		return "", err
	}
	return id.Encode(id.Job, j.ID), nil
}

func ensureQualityJob(ctx context.Context, q *jobs.Queue) error {
	return q.EnsureRecurring(ctx, jobQualityCheck, qualityCheckLabel, qualityCheckEvery)
}

// qualityHandlers are local: they read the libraries' files.
func qualityHandlers(s *quality.Service) []jobs.HandlerSpec {
	if s == nil {
		return nil
	}
	return []jobs.HandlerSpec{
		{Type: jobQualityCheck, LocalOnly: true, Timeout: quality.PassBudget + 40*time.Minute,
			Handler: func(ctx context.Context, _ jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
				r, err := s.RunPass(ctx, quality.PassBudget, p)
				if err != nil {
					return nil, err
				}
				return json.Marshal(r)
			}},
		{Type: jobQualityRead, LocalOnly: true, Timeout: qualityReadTime,
			Handler: func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
				var w qualityRead
				if err := json.Unmarshal(l.Payload, &w); err != nil {
					return nil, jobs.Permanent("bad_payload", err)
				}
				file, err := id.Decode(id.File, w.FileID)
				if err != nil {
					return nil, jobs.Permanent("bad_payload", err)
				}
				r, err := s.ReadWhole(ctx, file, p)
				var refused *quality.Error
				switch {
				case errors.As(err, &refused):
					return nil, jobs.Permanent(refused.Code, err)
				case errors.Is(err, transcoding.ErrFailed):
					return nil, jobs.Permanent("engine_failed", err)
				case err != nil:
					return nil, err
				}
				return json.Marshal(r)
			}},
	}
}

// qualityEngine reads the files with the server's FFmpeg.
type qualityEngine struct{ e ffmpeg.Engine }

func (q qualityEngine) KeyPicture(ctx context.Context, f quality.File, stream, width, height int, at time.Duration) ([]uint16, error) {
	return q.e.KeyPicture(ctx, f.Root, f.RelPath, stream, width, height, at)
}

func (q qualityEngine) TwoSoundtracks(ctx context.Context, f quality.File, a, b, rate int, at, length time.Duration) (first, second []float64, err error) {
	return q.e.TwoSoundtracks(ctx, f.Root, f.RelPath, a, b, rate, at, length)
}

func (q qualityEngine) Tail(ctx context.Context, f quality.File, streams []int, from time.Duration) (quality.Tail, error) {
	t, err := q.e.Tail(ctx, f.Root, f.RelPath, streams, from)
	return quality.Tail{Ends: t.Ends, Heard: quality.Heard(t.Heard)}, err
}

func (q qualityEngine) Decode(ctx context.Context, f quality.File, streams []int, at, length time.Duration, progress func(time.Duration)) (quality.Decoded, error) {
	d, err := q.e.DecodePart(ctx, f.Root, f.RelPath, streams, at, length, f.Duration, progress)
	return quality.Decoded{Heard: quality.Heard(d.Heard), End: d.End, FirstAt: d.FirstAt}, err
}
