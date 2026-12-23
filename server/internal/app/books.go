package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"protoflix/server/internal/books"
	bookstore "protoflix/server/internal/books/sqlstore"
	"protoflix/server/internal/books/translate"
	trstore "protoflix/server/internal/books/translate/sqlstore"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/storage"
)

// jobBooks reads the new books of a source (ADR 0073).
const jobBooks = "books.index"

func newBooks(cfg config.Config, db *sqlitedb.DB, libs *library.Service, log *slog.Logger) *books.Service {
	// A translation done is one more file of its book (ADR 0076).
	store := translate.Shelve(bookstore.New(db), trstore.New(db), bookTranslationsDir(cfg))
	return books.New(store, books.Options{Visible: libs.VisibleIDs, Changed: libs.CatalogChanged, CacheDir: cfg.CacheDir,
		Private: func(ctx context.Context, p identity.Principal) (id.ID, bool) {
			l, _, ok, err := libs.PrivateOf(ctx, p.AccountID)
			return l.ID, err == nil && ok
		},
		Logger: log.With(slog.String("component", "books"))})
}

func enqueueBooks(ctx context.Context, q *jobs.Queue, src library.Source) (string, error) {
	j, _, err := q.Enqueue(ctx, jobs.EnqueueRequest{
		Type: jobBooks, Label: "Lecture des livres de " + src.Root, LabelParams: map[string]string{"path": src.Root}, Priority: 50, MaxAttempts: 3,
		IdempotencyKey: "books:" + src.ID.String(),
		Payload:        analysePayload{SourceID: id.Encode(id.Source, src.ID)},
		Subject:        sourceSubject(src),
	})
	if err != nil {
		return "", err
	}
	return id.Encode(id.Job, j.ID), nil
}

// bookHandlers read books (local: they read the disks).
func bookHandlers(libs *library.Service, shelf *books.Service) []jobs.HandlerSpec {
	if libs == nil || shelf == nil {
		return nil
	}
	return []jobs.HandlerSpec{{Type: jobBooks, LocalOnly: true, Timeout: 6 * time.Hour,
		Handler: func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
			var in analysePayload
			if err := json.Unmarshal(l.Payload, &in); err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			srcID, err := id.Decode(id.Source, in.SourceID)
			if err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			src, err := libs.Source(ctx, srcID)
			if err != nil {
				return nil, jobs.Permanent("source_gone", err)
			}
			if src.State != storage.Online {
				return nil, jobs.Permanent("source_offline", errors.New("the source is offline: read after the next scan"))
			}
			total, err := shelf.Claim(ctx, src.ID)
			if err != nil {
				return nil, err
			}
			c, err := shelf.Index(ctx, src.ID, func(done int) {
				if total > 0 && p != nil {
					p(min(float64(done)/float64(total), 1))
				}
			})
			if err != nil {
				return nil, err
			}
			libs.CatalogChanged(src.LibraryID)
			return json.Marshal(c)
		}}}
}
