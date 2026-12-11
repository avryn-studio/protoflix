package app

import (
	"context"
	"strings"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/catalog/naming"
	catsqlstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/downloads"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// recognizer lets downloads say what they are from the moment they are added
// (V2): TMDB searched and ranked as the catalogue does, the music libraries'
// own albums, pictures through the image cache.
func (m *metadataParts) recognizer(cat *catsqlstore.Store) downloads.Recognizer {
	return downloads.Recognizer{
		Work: func(ctx context.Context, kind metadata.Kind, title string, year int) (downloads.Found, bool, error) {
			p := m.provider("provider:tmdb")
			if p == nil {
				return downloads.Found{}, false, metadata.ErrUnavailable // not on yet: asked again later
			}
			cands, err := p.Search(ctx, kind, title, year)
			if err == nil && len(cands) == 0 && year > 0 {
				cands, err = p.Search(ctx, kind, title, 0)
			}
			if err != nil {
				return downloads.Found{}, false, err
			}
			c, ok := catalog.Best(title, year, cands)
			if !ok {
				return downloads.Found{}, false, nil
			}
			f := downloads.Found{Title: c.Title, Year: c.Year}
			if c.PosterPath != "" {
				f.Poster = "tmdb:" + c.PosterPath
			}
			// The card is wide: a backdrop without words when there is one.
			if imgs, err := p.Images(ctx, kind, c.ID); err == nil {
				for _, im := range imgs {
					if im.Kind == "backdrop" && (f.Backdrop == "" || im.Language == "") {
						f.Backdrop = "tmdb:" + im.Path
						if im.Language == "" {
							break
						}
					}
				}
			}
			return f, true, nil
		},
		LibraryAlbum: func(ctx context.Context, lib id.ID, artist, album string) (downloads.Found, bool, error) {
			if cat == nil {
				return downloads.Found{}, false, nil
			}
			rows, _, err := cat.MusicAlbums(ctx, catalog.MusicQuery{Libs: []id.ID{lib}, AgeLimit: 99, Text: album,
				Sort: "title", Limit: 20, NoTotal: true})
			if err != nil {
				return downloads.Found{}, false, err
			}
			for _, r := range rows {
				if naming.Key(r.Title) != naming.Key(album) || (artist != "" && naming.Key(r.ArtistName) != naming.Key(artist)) {
					continue
				}
				f := downloads.Found{Title: r.Title, Artist: r.ArtistName,
					Poster: "/api/v1/music/albums/" + id.Encode(id.Item, r.ID) + "/cover"}
				if r.Year != nil {
					f.Year = *r.Year
				}
				return f, true, nil
			}
			return downloads.Found{}, false, nil
		},
		Picture: func(ctx context.Context, ref, kind string, width int) (string, string, error) {
			var img catalog.Image
			var err error
			switch {
			case strings.HasPrefix(ref, "tmdb:"):
				img, err = m.cache.Preview(ctx, "tmdb", strings.TrimPrefix(ref, "tmdb:"), kind, width)
			case strings.HasPrefix(ref, "mb:"):
				what, mbid, _ := strings.Cut(strings.TrimPrefix(ref, "mb:"), ":")
				img, err = m.cache.Keep(ref, func() ([]byte, error) {
					src := m.brainz.Source()
					if src == nil {
						src = m.graph.albums()
					}
					if src == nil {
						return nil, metadata.ErrNotFound
					}
					return src.Cover(ctx, what, mbid)
				})
			default:
				return "", "", metadata.ErrNotFound
			}
			return img.Path, img.ContentType, err
		},
	}
}
