package app

import (
	"context"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/downloads"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/surfaces"
)

// newSurfaces adds the built-in surfaces (ADR 0030) to the registry the
// modules outside the core already joined: the downloads page.
func newSurfaces(meta *metadataParts, ids *identity.Service, cat *catalog.Service) *surfaces.Registry {
	// A work a module names shows with its image, if the account may see it.
	meta.surfaces.SetItemImage(func(ctx context.Context, p identity.Principal, itemID, kind string) string {
		iid, err := id.Decode(id.Item, itemID)
		if err != nil {
			return ""
		}
		d, err := cat.Get(ctx, p, iid)
		if err != nil {
			return ""
		}
		for _, a := range d.Artwork {
			if a.Kind == kind {
				if kind == "backdrop" {
					return a.URL + "?w=1440"
				}
				return a.URL + "?w=360"
			}
		}
		return ""
	})
	if meta.downloads != nil {
		meta.surfaces.Add(&downloads.QueueSurface{S: meta.downloads,
			Accounts: func(ctx context.Context, p identity.Principal) map[id.ID]string {
				list, err := ids.ListAccounts(ctx, p)
				if err != nil {
					return nil
				}
				names := make(map[id.ID]string, len(list))
				for _, a := range list {
					names[a.ID] = a.DisplayName
				}
				return names
			}})
	}
	return meta.surfaces
}
