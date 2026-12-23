package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	catsqlstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/downloads"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
)

// arrivals connects the downloads to the catalogue for a film watched while
// it downloads (ADR 0048): the file is entered, analysed and identified as it
// arrives, and moved with its row at the end.
type arrivals struct {
	store *catsqlstore.Store
	libs  *library.Service
	q     *jobs.Queue
	now   func() time.Time
}

var _ downloads.Arrivals = (*arrivals)(nil)

// sourceOf finds the source a path lies in, and the path inside it.
func (a *arrivals) sourceOf(ctx context.Context, path string) (library.Source, string, error) {
	sources, err := a.libs.Sources(ctx)
	if err != nil {
		return library.Source{}, "", err
	}
	for _, src := range sources {
		rel, err := filepath.Rel(src.Root, path)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			continue
		}
		return src, filepath.ToSlash(rel), nil
	}
	return library.Source{}, "", errors.New("arrivals: the file is in no library source")
}

func (a *arrivals) Declare(ctx context.Context, n downloads.ArrivalNote) error {
	src, rel, err := a.sourceOf(ctx, n.Part)
	if err != nil {
		return err
	}
	lib, _, err := a.libs.LibraryOf(ctx, src.ID)
	if err != nil {
		return err
	}
	if lib.Kind == library.Music || lib.Kind == library.Books {
		return nil // used whole, and its tags are read at the end
	}
	if _, err := a.store.DeclareArrival(ctx, catalog.Arrival{DownloadID: n.DownloadID, SourceID: src.ID, RelPath: rel, Name: n.Name,
		TMDB: n.TMDB, Total: n.Total, Done: n.Done, RateBps: n.RateBps}, a.now()); err != nil {
		return err
	}
	// Analysed (duration, tracks) and identified like a scanned file.
	_, _ = enqueueAnalysis(ctx, a.q, src)
	_, _ = enqueueIdentify(ctx, a.q, src)
	a.libs.CatalogChanged(src.LibraryID)
	return nil
}

func (a *arrivals) Progress(ctx context.Context, downloadID id.ID, done, rateBps int64, paused bool) error {
	return a.store.UpdateArrival(ctx, downloadID, done, rateBps, paused, a.now())
}

func (a *arrivals) Arrived(ctx context.Context, downloadID id.ID, root, rel string) error {
	full := filepath.Join(root, filepath.FromSlash(rel))
	src, inSrc, err := a.sourceOf(ctx, full)
	if err != nil {
		return err
	}
	st, err := os.Stat(full)
	if err != nil {
		return err
	}
	_, ok, err := a.store.FinishArrival(ctx, downloadID, src.ID, inSrc, st.Size(), st.ModTime().UnixMilli(), a.now())
	if err != nil || !ok {
		return err
	}
	_, _ = enqueueAnalysis(ctx, a.q, src) // again, on the whole file
	a.libs.CatalogChanged(src.LibraryID)
	return nil
}

func (a *arrivals) Withdraw(ctx context.Context, downloadID id.ID) error {
	return a.store.WithdrawArrival(ctx, downloadID, a.now())
}
