package catalog

import (
	"context"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// youTubeSongs is what a store that keeps tags answers: the YouTube videos
// of the songs of some libraries (their "youtube" tag, ADR 0051).
type youTubeSongs interface {
	YouTubeVideos(ctx context.Context, libs []id.ID, limit int) ([]string, error)
}

// YouTubeVideosHeld lists the YouTube videos of the songs p can see, the
// newest first: what YouTube Music need not suggest again. Empty without
// music or a store that knows.
func (s *Service) YouTubeVideosHeld(ctx context.Context, p identity.Principal, limit int) ([]string, error) {
	q, err := s.musicQuery(ctx, p, MusicQuery{})
	if err != nil {
		return nil, err
	}
	st, ok := s.music.Store.(youTubeSongs)
	if !ok || len(q.Libs) == 0 {
		return nil, nil
	}
	return st.YouTubeVideos(ctx, q.Libs, limit)
}
