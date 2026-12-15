package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/subtitles/ai"
)

// The steps of a subtitle translation (ADR 0069): the lines are looked for on
// this machine, then sent to the model once the administrator agreed.
const (
	jobSubtitleLines     = "subtitles.lines"
	jobSubtitleTranslate = "subtitles.translate"
)

// translationQueue runs the steps among the server's jobs.
type translationQueue struct{ q *jobs.Queue }

func (t translationQueue) Enqueue(ctx context.Context, step ai.Step, w ai.Work) (string, error) {
	kind, label := jobSubtitleLines, "Répliques à traduire de "
	if step == ai.Translate {
		kind, label = jobSubtitleTranslate, "Traduction des sous-titres de "
	}
	j, _, err := t.q.Enqueue(ctx, jobs.EnqueueRequest{Type: kind, Label: label + w.Title, LabelKey: kind, LabelParams: map[string]string{"name": w.Title},
		Priority: 40, MaxAttempts: 4, IdempotencyKey: w.Run, Payload: w,
		Subject: &jobs.Subject{Kind: "item", ID: id.Encode(id.Item, w.ItemID), LibraryID: id.Encode(id.Library, w.LibraryID)}})
	if err != nil {
		return "", err
	}
	return id.Encode(id.Job, j.ID), nil
}

func (t translationQueue) Live(ctx context.Context, job string) bool {
	jid, err := id.Decode(id.Job, job)
	if err != nil {
		return false
	}
	j, err := t.q.Get(ctx, jid)
	return err == nil && !j.State.Terminal()
}

// translationHandlers run the steps here: they read the libraries' files.
func translationHandlers(s *ai.Service) []jobs.HandlerSpec {
	if s == nil {
		return nil
	}
	run := func(step ai.Step) jobs.Handler {
		return func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
			var w ai.Work
			if err := json.Unmarshal(l.Payload, &w); err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			out, err := s.Run(ctx, step, w, l.Attempt >= l.MaxAttempts, p)
			var ended ai.Failed
			var fault *ai.Fault
			switch {
			case errors.As(err, &ended):
				return nil, jobs.Permanent(string(ended), err)
			case errors.As(err, &fault):
				return nil, jobs.Retryable(fault.Code, err)
			case err != nil:
				return nil, err
			}
			return json.Marshal(out)
		}
	}
	return []jobs.HandlerSpec{
		{Type: jobSubtitleLines, LocalOnly: true, Timeout: 12 * time.Hour, Handler: run(ai.Prepare)},
		{Type: jobSubtitleTranslate, LocalOnly: true, Timeout: 12 * time.Hour, Handler: run(ai.Translate)},
	}
}
