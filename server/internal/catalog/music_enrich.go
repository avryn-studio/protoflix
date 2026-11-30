package catalog

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

const (
	// enrichAgain: an album not found is asked again after this.
	enrichAgain = 30 * 24 * time.Hour
	enrichBatch = 200
	// minReleaseScore: MusicBrainz's own confidence, of 100.
	minReleaseScore = 90
)

// EnrichRef is an album to look up.
type EnrichRef struct {
	AlbumID     id.ID
	Title       string
	Artist      string
	MBRelease   string // from the tags
	Year        *int
	Tracks      int
	Compilation bool
}

// EnrichStore persists what was found.
type EnrichStore interface {
	AlbumsToEnrich(ctx context.Context, libraryID id.ID, before time.Time, limit int) ([]EnrichRef, error)
	RecordEnrichment(ctx context.Context, albumID id.ID, release, group string, now time.Time) error
	ApplyMatch(ctx context.Context, u MatchUpdate) error
}

// EnrichMusic asks about the albums of a library not asked recently. It stops
// when the service is busy, which it often is: what is done stays done, the
// rest waits for the next pass. Nothing of a private library comes here.
func (s *Service) EnrichMusic(ctx context.Context, src metadata.MusicSource, libraryID id.ID) (int, error) {
	if s.music == nil {
		return 0, ErrNotFound
	}
	n := 0
	for {
		now := time.Now().UTC().Truncate(time.Millisecond)
		refs, err := s.music.Store.AlbumsToEnrich(ctx, libraryID, now.Add(-enrichAgain), enrichBatch)
		if err != nil || len(refs) == 0 {
			return n, err
		}
		for _, r := range refs {
			if err := s.enrichAlbum(ctx, src, r, now); err != nil {
				return n, err
			}
			n++
		}
	}
}

func (s *Service) enrichAlbum(ctx context.Context, src metadata.MusicSource, r EnrichRef, now time.Time) error {
	release, group, date := r.MBRelease, "", ""
	// A compilation's artist says nothing to search with: only its tags count.
	if release == "" && !r.Compilation {
		found, err := src.Search(ctx, r.Title, r.Artist)
		if err != nil && !errors.Is(err, metadata.ErrNotFound) {
			return err
		}
		if best, ok := bestRelease(found, r); ok {
			release, group, date = best.ID, best.GroupID, best.Date
		}
	}
	if r.Year == nil {
		if y := yearOf(date); y > 0 {
			err := s.music.Store.ApplyMatch(ctx, MatchUpdate{ItemID: r.AlbumID, Source: "provider:" + src.Name(), Now: now,
				Values: compact(V(FieldYear, "provider:"+src.Name(), y))})
			if err != nil {
				return err
			}
		}
	}
	if err := s.fetchCover(ctx, src, r.AlbumID, release, group); err != nil {
		return err
	}
	return s.music.Store.RecordEnrichment(ctx, r.AlbumID, release, group, now)
}

// bestRelease only takes a release whose names are those of the album: a wrong
// picture is worse than none. Among them, the same number of tracks, then the
// earliest, which is the album's own year.
func bestRelease(found []metadata.MusicRelease, r EnrichRef) (metadata.MusicRelease, bool) {
	var best metadata.MusicRelease
	ok := false
	key := func(s string) string { return artistKey(s) }
	for _, c := range found {
		if c.Score < minReleaseScore || key(c.Title) != key(r.Title) || key(c.Artist) != key(r.Artist) {
			continue
		}
		switch {
		case !ok:
		case (c.Tracks == r.Tracks) != (best.Tracks == r.Tracks):
			if best.Tracks == r.Tracks {
				continue
			}
		case c.Date == "" || (best.Date != "" && c.Date >= best.Date):
			continue
		}
		best, ok = c, true
	}
	return best, ok
}

func yearOf(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, err := strconv.Atoi(date[:4])
	if err != nil || y < 1000 {
		return 0
	}
	return y
}

func (s *Service) fetchedCoverBase(albumID id.ID) string {
	return filepath.Join(s.music.CoverDir, "mb-"+hex.EncodeToString(albumID.Bytes()))
}

// fetchedCover returns the picture MusicBrainz gave for an album, if any.
func (s *Service) fetchedCover(albumID id.ID) (Image, bool) {
	base := s.fetchedCoverBase(albumID)
	for ct, ext := range coverExts {
		if _, err := os.Stat(base + ext); err == nil {
			return Image{Path: base + ext, ContentType: ct}, true
		}
	}
	return Image{}, false
}

// fetchCover fetches a picture only for an album without one of its own.
func (s *Service) fetchCover(ctx context.Context, src metadata.MusicSource, albumID id.ID, release, group string) error {
	if release == "" && group == "" {
		return nil
	}
	if _, ok := s.fetchedCover(albumID); ok {
		return nil
	}
	if own, err := s.music.Store.AlbumCoverSource(ctx, albumID); err != nil {
		return err
	} else if _, known := coverExts[http.DetectContentType(s.readCover(ctx, own))]; known {
		return nil
	}
	kind, mb := "release-group", group
	if group == "" {
		kind, mb = "release", release
	}
	b, err := src.Cover(ctx, kind, mb)
	if errors.Is(err, metadata.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	ext, known := coverExts[http.DetectContentType(b)]
	if !known {
		return nil // not a picture, whatever it says
	}
	if err := os.MkdirAll(s.music.CoverDir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.music.CoverDir, "cover-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.fetchedCoverBase(albumID)+ext)
}
