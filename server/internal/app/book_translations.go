package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"time"

	bookstore "protoflix/server/internal/books/sqlstore"
	"protoflix/server/internal/books/translate"
	trstore "protoflix/server/internal/books/translate/sqlstore"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/llm"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/subtitles/ai"
)

// jobBookTranslate sends a book to the model an administrator agreed to (ADR 0076).
const jobBookTranslate = "books.translate"

func bookTranslationsDir(cfg config.Config) string {
	return filepath.Join(cfg.DataDir, "books", "translations")
}

func newBookTranslations(cfg config.Config, db *sqlitedb.DB, q *jobs.Queue, libs *library.Service, subs *ai.Service, log *slog.Logger) *translate.Service {
	return translate.New(translate.Options{Dir: bookTranslationsDir(cfg), Store: trstore.New(db), Books: bookstore.New(db), Queue: bookTranslationQueue{q},
		Providers: func() llm.Settings { return subs.Providers() }, Changed: libs.CatalogChanged, Log: log.With(slog.String("component", "books"))})
}

type bookTranslationQueue struct{ q *jobs.Queue }

func (t bookTranslationQueue) Enqueue(ctx context.Context, w translate.Work) (string, error) {
	// The title of a book in someone's own space is told to nobody: the list of jobs is
	// already closed to others, its backup and its logs are not.
	label, params := "Traduction d'un livre", map[string]string{"name": ""}
	if w.Title != "" {
		label, params["name"] = "Traduction du livre "+w.Title, w.Title
	}
	j, _, err := t.q.Enqueue(ctx, jobs.EnqueueRequest{Type: jobBookTranslate, Label: label, LabelKey: jobBookTranslate, LabelParams: params,
		Priority: 40, MaxAttempts: 6, IdempotencyKey: w.Run, Payload: w,
		Subject: &jobs.Subject{Kind: "book", ID: id.Encode(id.Book, w.Book), LibraryID: id.Encode(id.Library, w.Library)}})
	if err != nil {
		return "", err
	}
	return id.Encode(id.Job, j.ID), nil
}

func (t bookTranslationQueue) Live(ctx context.Context, job string) bool {
	return translationQueue(t).Live(ctx, job)
}

// bookTranslationHandlers run here: they read the libraries' files.
func bookTranslationHandlers(s *translate.Service) []jobs.HandlerSpec {
	if s == nil {
		return nil
	}
	return []jobs.HandlerSpec{{Type: jobBookTranslate, LocalOnly: true, Timeout: 48 * time.Hour,
		Handler: func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
			var w translate.Work
			if err := json.Unmarshal(l.Payload, &w); err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			out, err := s.Run(ctx, w, l.Attempt >= l.MaxAttempts, p)
			var ended translate.Ended
			var fault *llm.Fault
			switch {
			case errors.As(err, &ended):
				return nil, jobs.Permanent(string(ended), err)
			case errors.As(err, &fault):
				return nil, jobs.Retryable(fault.Code, err)
			case err != nil:
				return nil, err
			}
			return json.Marshal(out)
		}}}
}

// sweepBookTranslations removes what books that are gone left behind.
func sweepBookTranslations(ctx context.Context, s *translate.Service, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
			log.WarnContext(ctx, "translated books not swept", slog.Any("error", err))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
