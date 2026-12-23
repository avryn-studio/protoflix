package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/sqlitedb/dbgen"
)

var _ catalog.MatchStore = (*Store)(nil)

// ToMatch lists top-level films and series to ask a provider about.
func (s *Store) ToMatch(ctx context.Context, libraryID id.ID, now, retryBefore time.Time, limit int) ([]catalog.MatchItem, error) {
	db := s.db.Reader()
	rows, err := s.q.ItemsToMatch(ctx, db, dbgen.ItemsToMatchParams{LibraryID: libraryID.Bytes(),
		RetryBefore:   sql.NullInt64{Int64: retryBefore.UnixMilli(), Valid: true},
		RefreshBefore: sql.NullInt64{Int64: now.Add(-catalog.RefreshAfter).UnixMilli(), Valid: true}, Now: now.UnixMilli(), Lim: int64(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]catalog.MatchItem, 0, len(rows))
	for _, r := range rows {
		iid, err := id.FromBytes(r.ID)
		if err != nil {
			return nil, err
		}
		it := catalog.MatchItem{ID: iid, Kind: catalog.Kind(r.Kind), Title: r.Title, Year: int(r.Year.Int64), IDs: map[string]string{}}
		ids, err := s.q.ItemExternalIDs(ctx, db, r.ID)
		if err != nil {
			return nil, err
		}
		for _, x := range ids {
			it.IDs[x.Provider] = x.ExternalID
		}
		out = append(out, it)
	}
	return out, nil
}

// ApplyMatch stores what a provider said about an item.
func (s *Store) ApplyMatch(ctx context.Context, u catalog.MatchUpdate) error {
	now := u.Now.UnixMilli()
	iid := u.ItemID.Bytes()
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		item, err := s.q.GetItem(ctx, tx, iid)
		if err != nil {
			return wrap("item", err)
		}
		if len(u.Values) > 0 || u.State == catalog.Auto {
			if err := s.q.DeleteProviderValues(ctx, tx, dbgen.DeleteProviderValuesParams{ItemID: iid, Source: u.Source}); err != nil {
				return wrap("values", err)
			}
			for _, v := range u.Values {
				if err := s.q.UpsertMetadataValue(ctx, tx, dbgen.UpsertMetadataValueParams{ItemID: iid, Field: v.Field,
					Source: v.Source, Value: string(v.Value), CollectedAt: now}); err != nil {
					return wrap("value "+v.Field, err)
				}
			}
		}
		for prov, ext := range u.IDs {
			if prov != "tmdb" && prov != "imdb" && prov != "tvdb" {
				continue
			}
			err := s.q.ReplaceExternalID(ctx, tx, dbgen.ReplaceExternalIDParams{ItemID: iid, LibraryID: item.LibraryID,
				Provider: prov, ExternalID: ext})
			if sqlitedb.IsUniqueViolation(err) {
				continue // another item of the library has it: corrected by hand, or films of different lengths
			}
			if err != nil {
				return wrap("external id", err)
			}
		}
		for _, a := range u.Artwork {
			if err := s.q.UpsertArtwork(ctx, tx, dbgen.UpsertArtworkParams{ID: id.New().Bytes(), ItemID: iid, Kind: a.Kind,
				Source: u.Source, RemotePath: a.Path, Language: a.Language, Width: int64(a.Width), Height: int64(a.Height),
				CreatedAt: now}); err != nil {
				return wrap("artwork", err)
			}
		}
		if u.Replace {
			if err := s.replaceCredits(ctx, tx, iid, u.Source, u.Credits, u.Collection); err != nil {
				return wrap("credits", err)
			}
		}
		if u.State != "" {
			if err := s.q.DeleteCandidates(ctx, tx, iid); err != nil {
				return wrap("candidates", err)
			}
			for i, c := range u.Candidates {
				year := sql.NullInt64{Int64: int64(c.Year), Valid: c.Year > 0}
				if err := s.q.InsertCandidate(ctx, tx, dbgen.InsertCandidateParams{ItemID: iid, Provider: u.Source[len("provider:"):],
					ExternalID: c.ID, Title: c.Title, Year: year, Score: u.Scores[i], PosterPath: c.PosterPath, Overview: boundedOverview(c.Overview), CreatedAt: now}); err != nil {
					return wrap("candidate", err)
				}
			}
			if err := s.q.SetProviderChecked(ctx, tx, dbgen.SetProviderCheckedParams{Now: sql.NullInt64{Int64: now, Valid: true}, ID: iid}); err != nil {
				return wrap("checked", err)
			}
			if err := s.noteUnfinished(ctx, tx, iid, u); err != nil {
				return wrap("unfinished", err)
			}
		}
		if err := s.resolve(ctx, tx, iid, item.Title, now); err != nil {
			return wrap("resolve", err)
		}
		switch u.State {
		case catalog.PendingReview:
			return wrap("state", s.q.SetMatchState(ctx, tx, dbgen.SetMatchStateParams{State: string(u.State), Now: now, ID: iid}))
		case catalog.Auto, catalog.Unmatched:
			// Settled by the provider (or no longer found): out of review.
			return wrap("state", s.q.LeaveReview(ctx, tx, dbgen.LeaveReviewParams{State: string(u.State), Now: now, ID: iid}))
		}
		return nil
	})
}

// unfinishedRetry: when a series whose seasons did not all come is asked again,
// after the first failure, the second, and each one from the third.
var unfinishedRetry = []time.Duration{time.Hour, 24 * time.Hour, 7 * 24 * time.Hour}

// noteUnfinished records, before the seasons are asked for, when to ask again if
// they do not all come; any other answer leaves nothing to finish.
func (s *Store) noteUnfinished(ctx context.Context, tx *sql.Tx, iid []byte, u catalog.MatchUpdate) error {
	if !u.Unfinished {
		return s.q.ClearMatchUnfinished(ctx, tx, iid)
	}
	n, err := s.q.MatchFailures(ctx, tx, iid)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	wait := unfinishedRetry[min(int(n), len(unfinishedRetry)-1)]
	return s.q.SetMatchUnfinished(ctx, tx, dbgen.SetMatchUnfinishedParams{ItemID: iid, Failures: n + 1, RetryAt: u.Now.Add(wait).UnixMilli()})
}

// MatchFinished records that the seasons and episodes of a series came too.
func (s *Store) MatchFinished(ctx context.Context, itemID id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return wrap("finished", s.q.ClearMatchUnfinished(ctx, tx, itemID.Bytes()))
	})
}

// boundedOverview keeps what the column holds, on a character boundary.
func boundedOverview(s string) string {
	if r := []rune(s); len(r) > 2000 {
		return string(r[:2000])
	}
	return s
}

// Candidates of an item, best first.
func (s *Store) Candidates(ctx context.Context, itemID id.ID) ([]catalog.Candidate, error) {
	rows, err := s.q.ItemCandidates(ctx, s.db.Reader(), itemID.Bytes())
	if err != nil {
		return nil, err
	}
	out := make([]catalog.Candidate, len(rows))
	for i, r := range rows {
		out[i] = catalog.Candidate{Provider: r.Provider, ExternalID: r.ExternalID, Title: r.Title, Score: r.Score,
			Overview: r.Overview, PosterURL: catalog.ProviderImageURL(r.Provider, r.PosterPath)}
		if r.Year.Valid {
			y := int(r.Year.Int64)
			out[i].Year = &y
		}
	}
	return out, nil
}

// PendingReview lists ambiguous top-level items.
func (s *Store) PendingReview(ctx context.Context, limit int) ([]catalog.Item, error) {
	rows, err := s.q.PendingReview(ctx, s.db.Reader(), int64(limit))
	if err != nil {
		return nil, err
	}
	return toItems(rows)
}
