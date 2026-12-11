package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

const (
	maxCoverBytes = 16 << 20
	// A folder may get its picture later.
	noCoverMemo = 24 * time.Hour
)

var coverExts = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp"}

var coverNames = []string{"cover", "folder", "front", "album", "albumart", "Cover", "Folder", "Front", "Album", "AlbumArt"}

// AlbumCover returns the picture of an album, after a rights check: from its
// folder, else from inside a file. Its type comes from the bytes. Read once,
// then kept.
func (s *Service) AlbumCover(ctx context.Context, p identity.Principal, albumID id.ID) (Image, error) {
	if err := s.visibleAlbum(ctx, p, albumID); err != nil {
		return Image{}, err
	}
	return s.albumCover(ctx, albumID)
}

// HasAlbumCover says whether an album has a picture now: its own, or the one
// MusicBrainz gave. No rights check: for a caller that already made one (a
// download's card links its album's cover only when there is one).
func (s *Service) HasAlbumCover(ctx context.Context, albumID id.ID) bool {
	if s.music == nil {
		return false
	}
	_, err := s.albumCover(ctx, albumID)
	return err == nil
}

func (s *Service) albumCover(ctx context.Context, albumID id.ID) (Image, error) {
	src, err := s.music.Store.AlbumCoverSource(ctx, albumID)
	if err != nil {
		return Image{}, err
	}
	h := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%d\x00%d", albumID, src.RelPath, src.Size, src.MTime))
	base := filepath.Join(s.music.CoverDir, hex.EncodeToString(h[:12]))
	for ct, ext := range coverExts {
		if _, err := os.Stat(base + ext); err == nil {
			return Image{Path: base + ext, ContentType: ct}, nil
		}
	}
	none := base + ".none"
	if st, err := os.Stat(none); err == nil && time.Since(st.ModTime()) < noCoverMemo {
		if img, ok := s.fetchedCover(albumID); ok {
			return img, nil
		}
		return Image{}, ErrNotFound
	}
	b := s.readCover(ctx, src)
	ct := http.DetectContentType(b)
	ext, ok := coverExts[ct]
	if !ok {
		if ctx.Err() == nil {
			_ = os.MkdirAll(s.music.CoverDir, 0o700)
			_ = os.WriteFile(none, nil, 0o600)
		}
		if img, ok := s.fetchedCover(albumID); ok {
			return img, nil
		}
		return Image{}, ErrNotFound
	}
	if err := os.MkdirAll(s.music.CoverDir, 0o700); err != nil {
		return Image{}, err
	}
	tmp, err := os.CreateTemp(s.music.CoverDir, "cover-*.part")
	if err != nil {
		return Image{}, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return Image{}, err
	}
	if err := tmp.Close(); err != nil {
		return Image{}, err
	}
	if err := os.Rename(tmp.Name(), base+ext); err != nil {
		return Image{}, err
	}
	return Image{Path: base + ext, ContentType: ct}, nil
}

func (s *Service) readCover(ctx context.Context, src CoverSource) []byte {
	if root, err := storage.OpenRoot(src.Root); err == nil {
		defer root.Close()
		dir, _ := path.Split(src.RelPath)
		for _, name := range coverNames {
			for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp"} {
				f, err := root.Open(dir + name + ext)
				if err != nil {
					continue
				}
				b, err := io.ReadAll(io.LimitReader(f, maxCoverBytes+1))
				f.Close()
				if err == nil && len(b) > 0 && len(b) <= maxCoverBytes {
					return b
				}
			}
		}
	}
	if src.Stream != nil && s.music.ExtractCover != nil {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if b, err := s.music.ExtractCover(ctx, src.Root, src.RelPath, *src.Stream); err == nil && len(b) <= maxCoverBytes {
			return b
		}
	}
	return nil
}
