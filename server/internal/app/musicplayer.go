package app

import (
	"context"
	"errors"
	"log/slog"

	"protoflix/server/internal/downloads"
	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/musicplayer"
)

// playerYouTube is what the music player asks of the YouTube Music module,
// through the downloads (ADR 0057).
type playerYouTube struct {
	dl  *downloads.Service
	log *slog.Logger
}

var _ musicplayer.YouTube = playerYouTube{}

// Allowed: as the YouTube part of the music page (ADR 0051): administrators,
// and the adults who may download.
func (y playerYouTube) Allowed(p identity.Principal) bool {
	if !y.dl.YouTubeMusicRunning() {
		return false
	}
	return p.IsAdmin() || p.Policy.DownloadsAllowed && p.Role != identity.RoleChild
}

func (y playerYouTube) Radio(ctx context.Context, r ytmusicwire.RadioRequest) (ytmusicwire.Radio, error) {
	var out ytmusicwire.Radio
	err := y.dl.YouTubeMusic(ctx, ytmusicwire.MethodRadio, r, &out)
	return out, err
}

func (y playerYouTube) Page(ctx context.Context, p identity.Principal, pageID string) (ytmusicwire.Page, error) {
	var out ytmusicwire.Page
	err := y.dl.YouTubeMusic(ctx, ytmusicwire.MethodPage, ytmusicwire.PageRequest{ID: pageID, Guest: !p.IsAdmin(),
		Viewer: y.dl.YouTubeViewer(ctx, p.AccountID)}, &out)
	return out, err
}

func (y playerYouTube) Prepare(video string) {
	if _, err := y.dl.Passage(video); err != nil && !errors.Is(err, context.Canceled) {
		y.log.Debug("music queue: passing song not prepared", slog.String("video", video), slog.Any("err", err))
	}
}

func (y playerYouTube) State(video string) (ready, failed bool) { return y.dl.PassageStatus(video) }

func (y playerYouTube) Liked(ctx context.Context, p identity.Principal, video string) {
	y.dl.PassagePlayed(ctx, p, video)
}
