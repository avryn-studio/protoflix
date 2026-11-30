package sqlstore

import (
	"context"
	"database/sql"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb/dbgen"
)

var _ catalog.CurateStore = (*Store)(nil)

// ExternalIDs returns an item's identifiers at providers.
func (s *Store) ExternalIDs(ctx context.Context, itemID id.ID) (map[string]string, error) {
	rows, err := s.q.ItemExternalIDs(ctx, s.db.Reader(), itemID.Bytes())
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Provider] = r.ExternalID
	}
	return out, nil
}

// ManualFields lists the fields an administrator set by hand.
func (s *Store) ManualFields(ctx context.Context, itemID id.ID) ([]string, error) {
	return s.q.ItemManualFields(ctx, s.db.Reader(), itemID.Bytes())
}

// SetArtworkChoice replaces an image, under a new id (images are immutable
// for clients), and locks it.
func (s *Store) SetArtworkChoice(ctx context.Context, itemID id.ID, kind, source string, im metadata.Image, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.SetArtworkChoice(ctx, tx, dbgen.SetArtworkChoiceParams{ID: id.New().Bytes(), ItemID: itemID.Bytes(), Kind: kind, Source: source,
			RemotePath: im.Path, Language: im.Language, Width: int64(im.Width), Height: int64(im.Height), CreatedAt: now.UnixMilli()})
	})
}

// UnlockArtwork lets matching choose this image again.
func (s *Store) UnlockArtwork(ctx context.Context, itemID id.ID, kind string) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.UnlockArtwork(ctx, tx, dbgen.UnlockArtworkParams{ItemID: itemID.Bytes(), Kind: kind})
	})
}

// DismissReview leaves a work as named, out of the queue.
func (s *Store) DismissReview(ctx context.Context, itemID id.ID, now time.Time) (bool, error) {
	done := false
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		n, err := s.q.DismissReview(ctx, tx, dbgen.DismissReviewParams{Now: now.UnixMilli(), ID: itemID.Bytes()})
		if err != nil || n == 0 {
			return err
		}
		done = true
		return s.q.DeleteCandidates(ctx, tx, itemID.Bytes())
	})
	return done, err
}
