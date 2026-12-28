package federation

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

// ArtworkSource tags the images of received works: their path is
// /<link hex>/<image over there, hex>.
const ArtworkSource = "federation"

// SetPlayback gives the playback service, made after this one (it needs the
// runner of Runner).
func (s *Service) SetPlayback(p *playback.Service) { s.o.Playback = p }

// SetLinkDead gives who tells an account its link's other server is silent.
func (s *Service) SetLinkDead(f func(ctx context.Context, l Link)) { s.o.LinkDead = f }

// SetCopyDone gives who tells an account its copy is over.
func (s *Service) SetCopyDone(f func(ctx context.Context, c Copy, code string)) { s.o.CopyDone = f }

// SetArtworkFetch gives how this server's images are read for a link.
func (s *Service) SetArtworkFetch(f func(ctx context.Context, p identity.Principal, artID id.ID, width int) (string, string, error)) {
	s.o.ArtworkFetch = f
}

// ArtworkProvider fetches the images of received works from their server, for
// the artwork cache (catalog.ArtworkCache.Provider).
func (s *Service) ArtworkProvider() metadata.Provider { return artworkProvider{s} }

type artworkProvider struct{ s *Service }

var errNotAProvider = errors.New("federation: images only")

func (artworkProvider) Name() string { return ArtworkSource }
func (artworkProvider) Search(context.Context, metadata.Kind, string, int) ([]metadata.Candidate, error) {
	return nil, errNotAProvider
}
func (artworkProvider) Details(context.Context, metadata.Kind, string) (metadata.Details, error) {
	return metadata.Details{}, errNotAProvider
}
func (artworkProvider) Season(context.Context, string, int) (metadata.SeasonDetails, error) {
	return metadata.SeasonDetails{}, errNotAProvider
}
func (artworkProvider) FindByExternal(context.Context, metadata.Kind, string, string) (string, error) {
	return "", errNotAProvider
}
func (artworkProvider) Images(context.Context, metadata.Kind, string) ([]metadata.Image, error) {
	return nil, errNotAProvider
}

// Image asks the other server for an image; size is the cache's ("w780"),
// passed on as a width the other server rounds to its own.
func (a artworkProvider) Image(ctx context.Context, path, size string) ([]byte, string, error) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) != 2 {
		return nil, "", metadata.ErrNotFound
	}
	lb, err1 := hex.DecodeString(parts[0])
	ab, err2 := hex.DecodeString(parts[1])
	if err1 != nil || err2 != nil {
		return nil, "", metadata.ErrNotFound
	}
	linkID, err1 := id.FromBytes(lb)
	artID, err2 := id.FromBytes(ab)
	if err1 != nil || err2 != nil {
		return nil, "", metadata.ErrNotFound
	}
	l, err := a.s.store.Link(ctx, linkID)
	if err != nil || l.State != StateActive {
		return nil, "", metadata.ErrNotFound
	}
	// Known to be silent: said at once. Every image of a page would else wait
	// for the same addresses in vain, before the one kept here is shown.
	if l.Offline() {
		return nil, "", ErrUnreachable
	}
	width := ""
	if n, err := strconv.Atoi(strings.TrimPrefix(size, "w")); err == nil {
		switch {
		case n <= 360:
			width = "360"
		case n <= 780: // the other server's own step for 720
			width = "720"
		case n == 1280: // its usual size for a backdrop; 1440 would be the original
		case n <= 1440:
			width = "1440"
		default:
			width = "2880"
		}
	}
	p := "/api/v1/federation/peer/artwork/" + id.Encode(id.Artwork, artID)
	if width != "" {
		p += "?w=" + width
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := a.s.stream(cctx, l, http.MethodGet, p, nil)
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNotShared) {
			return nil, "", metadata.ErrNotFound
		}
		return nil, "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, "", err
	}
	// The type of the bytes, not the one the peer says (audit V1, 3.6).
	return b, http.DetectContentType(b), nil
}
