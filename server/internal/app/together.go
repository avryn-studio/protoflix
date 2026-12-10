package app

import (
	"context"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/together"
)

// togetherTitles lets synced playback (ADR 0064) check a title against what an account sees, and place it.
type togetherTitles struct{ cat *catalog.Service }

func (t togetherTitles) Visible(ctx context.Context, p identity.Principal, item id.ID) (together.Title, error) {
	pl, err := t.cat.PlaceOf(ctx, p, item)
	if err != nil {
		return together.Title{}, err
	}
	return together.Title{Name: pl.Title, RootID: pl.RootID, Season: pl.Season, Episode: pl.Episode}, nil
}
