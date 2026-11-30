package app

import (
	"context"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/privatespace"
	"protoflix/server/internal/screensaver"
)

// screensaverSources gives the screensaver what it shows, within each
// account's rights: the catalogue's works and the account's own photos.
func screensaverSources(cat *catalog.Service, spaces *privatespace.Service) screensaver.Sources {
	src := screensaver.Sources{Library: cat.List, Continue: cat.Continue}
	if spaces != nil {
		src.Photos = func(ctx context.Context, p identity.Principal, limit int) ([]screensaver.Photo, error) {
			page, err := spaces.Photos(ctx, p, "", limit)
			if err != nil {
				return nil, err
			}
			out := make([]screensaver.Photo, len(page.Items))
			for i, ph := range page.Items {
				out[i] = screensaver.Photo{ID: ph.ID, Width: ph.Width, Height: ph.Height}
			}
			return out, nil
		}
	}
	return src
}
