package downloads

import (
	"context"
	"errors"
	"strings"
	"time"

	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/guard"
	"protoflix/server/internal/platform/id"
)

// A followed playlist of YouTube Music stays in the library: the server reads
// it again every followEvery and downloads its new songs, at most followDaily
// a day for an account, the rest the days after (V2 plan, ADR 0051).
const (
	// JobFollows is the hourly look at the follows due.
	JobFollows   = "downloads.follows"
	FollowsEvery = time.Hour

	followDaily = 50
	followEvery = 6 * time.Hour
	followMax   = 20 // playlists an account follows
)

// Follow is a followed playlist and where its sync stands.
type Follow struct {
	PageID   string     `json:"page_id"`
	Title    string     `json:"title"`
	Image    string     `json:"image,omitempty"`
	Since    time.Time  `json:"since"`
	SyncedAt *time.Time `json:"synced_at,omitempty"`
	// Added: songs asked for since it is followed; Waiting: songs of the
	// list not asked for yet, past the day's limit.
	Added   int    `json:"added"`
	Waiting int    `json:"waiting"`
	Error   string `json:"error,omitempty"`
}

// FollowRow is a follow with its account, for the periodic sync.
type FollowRow struct {
	Account id.ID
	Follow
}

// FollowStore keeps the follows and the songs already asked for.
type FollowStore interface {
	// Follows lists an account's follows, or everyone's with nil.
	Follows(ctx context.Context, account *id.ID) ([]FollowRow, error)
	PutFollow(ctx context.Context, r FollowRow) error
	DeleteFollow(ctx context.Context, account id.ID, page string) error
	SeenVideos(ctx context.Context, account id.ID, page string) (map[string]bool, error)
	MarkSeen(ctx context.Context, account id.ID, page, video string, at time.Time) error
	// AskedSince counts the songs asked for an account's follows since then.
	AskedSince(ctx context.Context, account id.ID, since time.Time) (int, error)
}

// FollowAccounts finds the account a follow belongs to, false once it is
// gone or disabled.
type FollowAccounts func(ctx context.Context, account id.ID) (identity.Principal, bool, error)

// SetFollows opens the follows of playlists.
func (s *Service) SetFollows(st FollowStore, accounts FollowAccounts) {
	s.follows, s.followAccounts = st, accounts
	s.followPage, s.followUp = s.followedPage, s.YouTubeMusicRunning
	s.followAsk = func(ctx context.Context, p identity.Principal, video string) error {
		_, err := s.Add(ctx, p, Request{Kind: "url", Source: "https://music.youtube.com/watch?v=" + video, Auto: true})
		return err
	}
}

// Errors of the follows.
var (
	errFollowOff   = &Error{"ytmusic_follow_unavailable", 503, "following playlists is not available on this server"}
	errFollowPage  = &Error{"ytmusic_bad_request", 400, "page_id: a YouTube Music playlist (VL…), not a Mix"}
	errFollowLimit = &Error{"ytmusic_follow_limit", 409, "an account follows 20 playlists at most"}
	errFollowRight = &Error{"forbidden", 403, "accounts that may download only"}
)

// mayFollow: the module runs and p may download.
func (s *Service) mayFollow(p identity.Principal) error {
	if s.follows == nil {
		return errFollowOff
	}
	if !p.IsAdmin() && (!p.Policy.DownloadsAllowed || p.Role == identity.RoleChild) {
		return errFollowRight
	}
	return nil
}

// Follows lists p's followed playlists.
func (s *Service) Follows(ctx context.Context, p identity.Principal) ([]Follow, error) {
	if err := s.mayFollow(p); err != nil {
		return nil, err
	}
	rows, err := s.follows.Follows(ctx, &p.AccountID)
	if err != nil {
		return nil, err
	}
	out := make([]Follow, len(rows))
	for i, r := range rows {
		out[i] = r.Follow
	}
	return out, nil
}

// FollowPlaylist follows a playlist and starts its first sync, behind the
// answer.
func (s *Service) FollowPlaylist(ctx context.Context, p identity.Principal, page string) (Follow, error) {
	if err := s.mayFollow(p); err != nil {
		return Follow{}, err
	}
	if !strings.HasPrefix(page, "VL") || len(page) > 64 || ytmusicwire.IsMix(page) {
		return Follow{}, errFollowPage
	}
	mine, err := s.follows.Follows(ctx, &p.AccountID)
	if err != nil {
		return Follow{}, err
	}
	for _, r := range mine {
		if r.PageID == page {
			return r.Follow, nil
		}
	}
	if len(mine) >= followMax {
		return Follow{}, errFollowLimit
	}
	pg, err := s.followPage(ctx, p, page)
	if err != nil {
		return Follow{}, err
	}
	r := FollowRow{Account: p.AccountID, Follow: Follow{PageID: page, Title: pg.Title, Image: pg.Image, Since: s.now().UTC()}}
	if err := s.follows.PutFollow(ctx, r); err != nil {
		return Follow{}, err
	}
	go guard.Do(s.log, "first sync of a followed playlist", func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
		defer cancel()
		if _, err := s.syncFollow(ctx, p, r, &pg); err != nil {
			s.log.WarnContext(ctx, "ytmusic: first sync of a followed playlist", "error", err)
		}
	})
	return r.Follow, nil
}

// Unfollow stops following; what was downloaded stays.
func (s *Service) Unfollow(ctx context.Context, p identity.Principal, page string) error {
	if err := s.mayFollow(p); err != nil {
		return err
	}
	return s.follows.DeleteFollow(ctx, p.AccountID, page)
}

// SyncFollows reads again the follows not read for followEvery, and asks for
// their new songs; it answers how many were asked for.
func (s *Service) SyncFollows(ctx context.Context) (int, error) {
	if s.follows == nil || s.followAccounts == nil || !s.followUp() {
		return 0, nil
	}
	rows, err := s.follows.Follows(ctx, nil)
	if err != nil {
		return 0, err
	}
	asked := 0
	for _, r := range rows {
		if ctx.Err() != nil {
			return asked, ctx.Err()
		}
		if r.SyncedAt != nil && s.now().Sub(*r.SyncedAt) < followEvery {
			continue
		}
		p, ok, err := s.followAccounts(ctx, r.Account)
		if err != nil {
			return asked, err
		}
		if !ok || s.mayFollow(p) != nil {
			continue // a disabled account, or one that may no longer download
		}
		n, err := s.syncFollow(ctx, p, r, nil)
		asked += n
		if err != nil && ctx.Err() != nil {
			return asked, err
		}
	}
	return asked, nil
}

// followedPage reads a playlist as p would see it.
func (s *Service) followedPage(ctx context.Context, p identity.Principal, page string) (ytmusicwire.Page, error) {
	var pg ytmusicwire.Page
	err := s.YouTubeMusic(ctx, ytmusicwire.MethodPage, ytmusicwire.PageRequest{ID: page, Guest: !p.IsAdmin(),
		Viewer: s.YouTubeViewer(ctx, p.AccountID)}, &pg)
	return pg, err
}

// syncFollow asks for the songs of a follow not asked for yet, within the
// account's day; the page read already, when there is one.
func (s *Service) syncFollow(ctx context.Context, p identity.Principal, r FollowRow, pg *ytmusicwire.Page) (int, error) {
	s.followMu.Lock()
	defer s.followMu.Unlock()
	fresh, err := s.follows.Follows(ctx, &r.Account) // as it is now: another sync may have run
	if err != nil {
		return 0, err
	}
	found := false
	for _, f := range fresh {
		if f.PageID == r.PageID {
			r, found = f, true
		}
	}
	if !found {
		return 0, nil // unfollowed meanwhile
	}
	now := s.now().UTC()
	r.SyncedAt = &now
	if pg == nil {
		read, err := s.followPage(ctx, p, r.PageID)
		if err != nil {
			r.Error = err.Error()
			var e *Error
			if errors.As(err, &e) && e.Msg != "" {
				r.Error = e.Msg
			}
			return 0, errors.Join(err, s.follows.PutFollow(ctx, r))
		}
		pg = &read
		if read.Title != "" {
			r.Title = read.Title
		}
		if read.Image != "" {
			r.Image = read.Image
		}
	}
	r.Error = ""
	seen, err := s.follows.SeenVideos(ctx, r.Account, r.PageID)
	if err != nil {
		return 0, err
	}
	done, err := s.follows.AskedSince(ctx, r.Account, now.Add(-24*time.Hour))
	if err != nil {
		return 0, err
	}
	left := max(followDaily-done, 0)
	asked, waiting := 0, 0
	for _, t := range pg.Tracks {
		if t.Kind != ytmusicwire.KindTrack || !rePassage.MatchString(t.ID) || seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		if asked >= left {
			waiting++
			continue
		}
		if err := s.followAsk(ctx, p, t.ID); err != nil {
			r.Error = err.Error()
			if ctx.Err() != nil {
				break
			}
			continue
		}
		if err := s.follows.MarkSeen(ctx, r.Account, r.PageID, t.ID, now); err != nil {
			return asked, err
		}
		asked++
	}
	r.Added += asked
	r.Waiting = waiting
	return asked, s.follows.PutFollow(ctx, r)
}
