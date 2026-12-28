package catalog

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"time"

	"protoflix/server/internal/platform/id"
)

const (
	// aheadPause between two images fetched ahead: beside a film being played.
	aheadPause = 100 * time.Millisecond
	// refusedAgain: an image its source did not have is asked again after this.
	refusedAgain = 24 * time.Hour
)

// anySize returns an image of the cache at whatever size it was kept, the usual
// one first.
func (cache *ArtworkCache) anySize(artID id.ID) (Image, bool) {
	base := filepath.Join(cache.Dir, hex.EncodeToString(artID.Bytes()))
	if img, ok := cachedImage(base); ok {
		return img, true
	}
	// The widest first.
	for _, size := range []string{"original", "w1280", "w780", "h632", "w500", "w342", "w300", "w185"} {
		if img, ok := cachedImage(base + "-" + size); ok {
			return img, true
		}
	}
	return Image{}, false
}

func (cache *ArtworkCache) size() (total int64) {
	entries, err := os.ReadDir(cache.Dir)
	if err != nil {
		return 0
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !info.IsDir() {
			total += info.Size()
		}
	}
	return total
}

// KeepAhead fetches the images not in the cache yet, one after the other: those of
// a linked server, which may be off when someone looks at them. It stops at the
// first the source cannot give now, and once the cache is half full: the rest is
// for the images people look at. It returns how many it brought.
func (s *Service) KeepAhead(ctx context.Context, cache *ArtworkCache, arts []ArtworkRef) (int, error) {
	if cache == nil || cache.Provider == nil {
		return 0, nil
	}
	limit := cache.MaxBytes
	if limit <= 0 {
		limit = defaultArtworkBudget
	}
	n, total := 0, int64(-1)
	for _, a := range arts {
		if _, ok := cache.anySize(a.ID); ok {
			continue
		}
		if at, ok := cache.refused.Load(a.Path); ok && time.Since(at.(time.Time)) < refusedAgain {
			continue
		}
		prov := cache.Provider(a.Source)
		if prov == nil {
			continue
		}
		if total < 0 {
			total = cache.size()
		}
		if total >= limit/2 {
			return n, nil
		}
		img, err := cache.fetch(ctx, prov, a.Path, artworkSize[a.Kind], filepath.Join(cache.Dir, hex.EncodeToString(a.ID.Bytes())))
		switch {
		case errors.Is(err, ErrNotFound):
			cache.refused.Store(a.Path, time.Now())
		case err != nil:
			return n, err
		default:
			n++
			if st, err := os.Stat(img.Path); err == nil {
				total += st.Size()
			}
			s.noteTone(ctx, a, img.Path)
		}
		select {
		case <-ctx.Done():
			return n, ctx.Err()
		case <-time.After(aheadPause):
		}
	}
	return n, nil
}
