package downloads

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// A passing song listened to again and again is one the listener likes: at
// its keepAfter-th listen within a month, the server downloads it into the
// library for them, as « Add to my music » would (ADR 0051). The others stay
// passing, and go with the month.
const keepAfter = 3

// playsFile keeps the counts across restarts, next to the passing songs.
const playsFile = "plays.json"

// passagePlay is one account's listens of one song.
type passagePlay struct {
	N    int       `json:"n"`
	Last time.Time `json:"last"`
	Kept bool      `json:"kept,omitempty"`
}

type passagePlays struct {
	mu     sync.Mutex
	loaded bool
	by     map[string]map[string]*passagePlay // video → account → plays
}

// PassagePlayed counts a new listen of a passing song by p, and once it is
// the keepAfter-th within a month, asks for it in the library. kept tells
// that it was asked now.
func (s *Service) PassagePlayed(ctx context.Context, p identity.Principal, videoID string) (kept bool) {
	if !rePassage.MatchString(videoID) || p.AccountID == (id.ID{}) || p.Peer != "" {
		return false
	}
	now := time.Now()
	acct := id.Encode(id.Account, p.AccountID)
	s.plays.mu.Lock()
	s.loadPlays()
	for v, accounts := range s.plays.by { // a month without a listen: forgotten
		for a, pl := range accounts {
			if now.Sub(pl.Last) > passageLife {
				delete(accounts, a)
			}
		}
		if len(accounts) == 0 {
			delete(s.plays.by, v)
		}
	}
	if s.plays.by[videoID] == nil {
		s.plays.by[videoID] = map[string]*passagePlay{}
	}
	pl := s.plays.by[videoID][acct]
	if pl == nil {
		pl = &passagePlay{}
		s.plays.by[videoID][acct] = pl
	}
	pl.N++
	pl.Last = now
	keep := pl.N >= keepAfter && !pl.Kept
	if keep {
		pl.Kept = true
	}
	s.savePlays()
	s.plays.mu.Unlock()
	if !keep {
		return false
	}
	_, err := s.Add(context.WithoutCancel(ctx), p, Request{Kind: "url", Source: "https://music.youtube.com/watch?v=" + videoID, Auto: true})
	if err != nil {
		s.log.WarnContext(ctx, "download: a song listened to often not kept", "video", videoID, "error", err)
		s.plays.mu.Lock()
		pl.Kept = false // asked again at the next listen
		s.savePlays()
		s.plays.mu.Unlock()
		return false
	}
	s.log.InfoContext(ctx, "download: a song listened to often goes to the library", "video", videoID, "listens", pl.N)
	return true
}

// loadPlays reads the counts once; s.plays.mu is held.
func (s *Service) loadPlays() {
	if s.plays.loaded {
		return
	}
	s.plays.loaded = true
	s.plays.by = map[string]map[string]*passagePlay{}
	if b, err := os.ReadFile(filepath.Join(s.passageDir(), playsFile)); err == nil {
		_ = json.Unmarshal(b, &s.plays.by)
		if s.plays.by == nil {
			s.plays.by = map[string]map[string]*passagePlay{}
		}
	}
}

// savePlays writes the counts, whole, by a rename; s.plays.mu is held.
func (s *Service) savePlays() {
	dir := s.passageDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	b, err := json.Marshal(s.plays.by)
	if err != nil {
		return
	}
	tmp := filepath.Join(dir, playsFile+".part")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, filepath.Join(dir, playsFile))
}
