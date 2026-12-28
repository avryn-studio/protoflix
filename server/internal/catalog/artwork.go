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
	"sync"
	"sync/atomic"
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

	mu sync.Mutex // one image put in its place at a time

	renewing sync.Map      // base → time.Time: old images asked again lately
	turn     chan struct{} // two renewals at once, the rest wait for another request
	turnOnce sync.Once
	refused  sync.Map     // path → time.Time: images a source did not have (KeepAhead)
	reached  atomic.Int64 // when a provider last gave an image, in Unix milliseconds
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
	var prov metadata.Provider
	if cache.Provider != nil {
		prov = cache.Provider(a.Source)
	}
	if img, ok := cachedImage(base); ok {
		cache.renew(ctx, prov, a.Path, size, base, img)
		s.noteTone(ctx, a, img.Path)
		return img, nil
	}
	if prov == nil {
		return Image{}, ErrNotFound
	}
	img, err := cache.fetch(ctx, prov, a.Path, size, base)
	if def := artworkSize[a.Kind]; err != nil && size != def && !errors.Is(err, ErrNotFound) && ctx.Err() == nil {
		// An original can pass the size allowed: the usual size will do.
		img, err = cache.fetch(ctx, prov, a.Path, def, base)
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		// Out of reach: the same image at another size, if it is here.
		if kept, ok := cache.anySize(artID); ok {
			return kept, nil
		}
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
		cache.renew(ctx, prov, path, size, base, img)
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
	cache.reached.Store(time.Now().UnixMilli())
	return cache.put(data, ct, base)
}

// renewAgain: an old image a provider did not give again is asked for after this.
const renewAgain = time.Hour

func tooOld(path string, limit time.Duration) bool {
	st, err := os.Stat(path)
	return err == nil && time.Since(st.ModTime()) > limit
}

// renew asks again, behind the page that shows it, for an image kept for
// RefreshAfter. The one in the cache is served meanwhile, and stays when the
// provider is away.
func (cache *ArtworkCache) renew(ctx context.Context, prov metadata.Provider, path, size, base string, img Image) {
	if prov == nil || !tooOld(img.Path, RefreshAfter) {
		return
	}
	if at, ok := cache.renewing.Load(base); ok && time.Since(at.(time.Time)) < renewAgain {
		return
	}
	cache.turnOnce.Do(func() { cache.turn = make(chan struct{}, 2) })
	select {
	case cache.turn <- struct{}{}:
	default:
		return
	}
	cache.renewing.Store(base, time.Now())
	go func() {
		defer func() { <-cache.turn }()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if _, err := cache.fetch(ctx, prov, path, size, base); err == nil {
			cache.renewing.Delete(base)
		}
	}()
}

// ForgetOld removes the images kept for KeptAtMost: nobody asked for them, or
// they would have been renewed. Not while the providers are out of reach, when
// a library would lose its images for nothing.
func (cache *ArtworkCache) ForgetOld() int {
	if cache == nil || time.Since(time.UnixMilli(cache.reached.Load())) > 48*time.Hour {
		return 0
	}
	entries, err := os.ReadDir(cache.Dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if p := filepath.Join(cache.Dir, e.Name()); !e.IsDir() && tooOld(p, KeptAtMost) && os.Remove(p) == nil {
			n++
		}
	}
	return n
}

// put writes an image into the cache. A recent one already there is kept: two pages
// asking for it together both fetch it, and Windows refuses to open the first
// one's file while the second's replaces it.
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
	cache.mu.Lock()
	defer cache.mu.Unlock()
	old, had := cachedImage(base)
	if had && !tooOld(old.Path, RefreshAfter) {
		os.Remove(tmp.Name())
		return old, nil
	}
	if err := os.Rename(tmp.Name(), base+ext); err != nil {
		os.Remove(tmp.Name())
		if had { // being read, on Windows: next time
			return old, nil
		}
		return Image{}, fmt.Errorf("artwork cache: %w", err)
	}
	if had && old.Path != base+ext {
		os.Remove(old.Path)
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
