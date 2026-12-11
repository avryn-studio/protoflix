package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

// artworkLadders: the provider's sizes per kind, smallest first (0: as is).
// A width asked gets the first at least as wide.
var artworkLadders = map[string][]struct {
	Width int
	Size  string
}{
	"poster":   {{342, "w342"}, {500, "w500"}, {780, "w780"}, {0, "original"}},
	"backdrop": {{780, "w780"}, {1280, "w1280"}, {0, "original"}},
	"logo":     {{185, "w185"}, {300, "w300"}, {500, "w500"}, {0, "original"}},
	"still":    {{185, "w185"}, {300, "w300"}, {0, "original"}},
	"profile":  {{185, "w185"}, {421, "h632"}, {0, "original"}},
}

// providerSize is the size for a kind at a width; 0: the default size.
func providerSize(kind string, width int) string {
	if width > 0 {
		for _, s := range artworkLadders[kind] {
			if s.Width == 0 || s.Width >= width {
				return s.Size
			}
		}
	}
	return artworkSize[kind]
}

// sizes fetched per kind: large enough for a TV, small enough to cache.
var artworkSize = map[string]string{"poster": "w780", "backdrop": "w1280", "logo": "w500", "still": "w300", "thumb": "w300", "profile": "h632"}

var artworkExt = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp"}

// ArtworkCache keeps provider images on disk (regenerable).
type ArtworkCache struct {
	Dir string
	// Provider returns the provider of a source tag ("provider:tmdb"),
	// nil while its module is disabled: cached images stay served, nothing
	// new is fetched.
	Provider func(source string) metadata.Provider
	// MaxBytes bounds the folder, the least recently written going first;
	// default 2 GiB. A server may be a phone with little room.
	MaxBytes int64
}

const defaultArtworkBudget = 2 << 30

// Image is an image ready to serve.
type Image struct {
	Path        string // file in the cache
	ContentType string
}

// Artwork returns the image file of an artwork visible to p, fetching it
// into the cache on first use.
func (s *Service) Artwork(ctx context.Context, p identity.Principal, cache *ArtworkCache, artID id.ID) (Image, error) {
	return s.ArtworkAt(ctx, p, cache, artID, 0)
}

// ArtworkAt is Artwork at about a width (ParseWidth); 0: the default size.
func (s *Service) ArtworkAt(ctx context.Context, p identity.Principal, cache *ArtworkCache, artID id.ID, width int) (Image, error) {
	a, err := s.store.ArtworkByID(ctx, artID)
	if err != nil {
		return Image{}, err
	}
	if _, _, err := s.visibleRoot(ctx, p, a.ItemID); err != nil {
		return Image{}, err
	}
	if cache == nil {
		return Image{}, ErrNotFound
	}
	if strings.HasPrefix(a.Source, LocalArtworkSource) {
		img, err := s.localArtwork(ctx, cache, a)
		if err == nil {
			s.noteTone(ctx, a, img.Path)
		}
		return img, err
	}
	base := filepath.Join(cache.Dir, hex.EncodeToString(artID.Bytes()))
	size := artworkSize[a.Kind]
	if width > 0 {
		size = providerSize(a.Kind, width)
		base += "-" + size
	}
	if img, ok := cachedImage(base); ok {
		s.noteTone(ctx, a, img.Path)
		return img, nil
	}
	var prov metadata.Provider
	if cache.Provider != nil {
		prov = cache.Provider(a.Source)
	}
	if prov == nil {
		return Image{}, ErrNotFound
	}
	img, err := cache.fetch(ctx, prov, a.Path, size, base)
	if def := artworkSize[a.Kind]; err != nil && size != def && !errors.Is(err, ErrNotFound) && ctx.Err() == nil {
		// An original can pass the size allowed: the usual size will do.
		img, err = cache.fetch(ctx, prov, a.Path, def, base)
	}
	if err == nil {
		s.noteTone(ctx, a, img.Path)
	}
	return img, err
}

// ProviderImage serves an image not attached to a work yet, for choosing
// (admin). The path goes to the provider's client, which refuses any other
// shape than its own image paths: no address can be built from it.
func (s *Service) ProviderImage(ctx context.Context, p identity.Principal, cache *ArtworkCache, provider, path, kind string, width int) (Image, error) {
	if !p.IsAdmin() {
		return Image{}, errForbidden
	}
	return cache.Preview(ctx, provider, path, kind, width)
}

// Preview is ProviderImage without the rights: the caller has checked them
// (a download's picture, for whoever may see the download).
func (cache *ArtworkCache) Preview(ctx context.Context, provider, path, kind string, width int) (Image, error) {
	if cache == nil || cache.Provider == nil {
		return Image{}, errNoProvider
	}
	prov := cache.Provider("provider:" + provider)
	if prov == nil {
		return Image{}, errNoProvider
	}
	if _, ok := artworkLadders[kind]; !ok {
		kind = "poster"
	}
	size := providerSize(kind, max(width, 360))
	sum := sha256.Sum256([]byte(provider + "|" + path + "|" + size))
	base := filepath.Join(cache.Dir, "preview-"+hex.EncodeToString(sum[:16]))
	if img, ok := cachedImage(base); ok {
		return img, nil
	}
	return cache.fetch(ctx, prov, path, size, base)
}

// Keep serves an image that is not a provider's path (an album's cover at
// MusicBrainz, for a download): from the cache when it is there, else from
// fetch, kept under key.
func (cache *ArtworkCache) Keep(key string, fetch func() ([]byte, error)) (Image, error) {
	if cache == nil {
		return Image{}, ErrNotFound
	}
	sum := sha256.Sum256([]byte(key))
	base := filepath.Join(cache.Dir, "preview-"+hex.EncodeToString(sum[:16]))
	if img, ok := cachedImage(base); ok {
		return img, nil
	}
	data, err := fetch()
	if errors.Is(err, metadata.ErrNotFound) {
		return Image{}, ErrNotFound
	}
	if err != nil {
		return Image{}, err
	}
	return cache.put(data, http.DetectContentType(data), base)
}

func cachedImage(base string) (Image, bool) {
	for ct, ext := range artworkExt {
		if st, err := os.Stat(base + ext); err == nil && st.Size() > 0 {
			return Image{Path: base + ext, ContentType: ct}, true
		}
	}
	return Image{}, false
}

// fetch brings an image into the cache.
func (cache *ArtworkCache) fetch(ctx context.Context, prov metadata.Provider, path, size, base string) (Image, error) {
	data, ct, err := prov.Image(ctx, path, size)
	if errors.Is(err, metadata.ErrNotFound) {
		return Image{}, ErrNotFound
	}
	if err != nil {
		return Image{}, err
	}
	return cache.put(data, ct, base)
}

// put writes an image into the cache.
func (cache *ArtworkCache) put(data []byte, ct, base string) (Image, error) {
	ext, ok := artworkExt[strings.ToLower(ct)]
	if !ok {
		return Image{}, ErrNotFound
	}
	if err := os.MkdirAll(cache.Dir, 0o750); err != nil {
		return Image{}, fmt.Errorf("artwork cache: %w", err)
	}
	tmp, err := os.CreateTemp(cache.Dir, ".tmp-*")
	if err != nil {
		return Image{}, fmt.Errorf("artwork cache: %w", err)
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		return Image{}, fmt.Errorf("artwork cache: %w", errors.Join(werr, cerr))
	}
	if err := os.Rename(tmp.Name(), base+ext); err != nil {
		os.Remove(tmp.Name())
		return Image{}, fmt.Errorf("artwork cache: %w", err)
	}
	cache.evict(base + ext)
	return Image{Path: base + ext, ContentType: ct}, nil
}

// evict removes the oldest files past the budget, never the one just written.
func (cache *ArtworkCache) evict(keep string) {
	limit := cache.MaxBytes
	if limit <= 0 {
		limit = defaultArtworkBudget
	}
	entries, err := os.ReadDir(cache.Dir)
	if err != nil {
		return
	}
	type file struct {
		path string
		size int64
		at   time.Time
	}
	var files []file
	var total int64
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.IsDir() || strings.HasPrefix(e.Name(), ".tmp-") {
			continue
		}
		files = append(files, file{filepath.Join(cache.Dir, e.Name()), info.Size(), info.ModTime()})
		total += info.Size()
	}
	sort.Slice(files, func(i, j int) bool { return files[i].at.Before(files[j].at) })
	for _, f := range files {
		if total <= limit {
			return
		}
		if f.path != keep && os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}
