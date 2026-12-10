package catalog

import (
	"context"
	"time"

	"protoflix/server/internal/identity"
)

// The mixes of the day (lot 6 of the player, ADR 0057), drawn by the server so
// that every client shows the same: the radio of an artist listened to lately,
// one artist a mix, never twice, taken from the six latest artists and
// turning each day, so that the mixes change from a day to the next while
// staying close to what is listened to. A mix plays as the radio of its
// artist (POST /music/queue, context radio).
const (
	mixPool  = 6
	mixCount = 3
)

// DailyMix is one mix: its number, its artist, and the album that shows it.
type DailyMix struct {
	N      int          `json:"n"`
	Artist ArtistRef    `json:"artist"`
	Album  AlbumSummary `json:"album"`
}

// Day counts the days since 1970 at a moment, in the listener's own time
// (offset east of UTC): the mixes change at their midnight.
func Day(at time.Time, offset time.Duration) int64 {
	return (at.Unix() + int64(offset/time.Second)) / 86400
}

// DailyMixes draws the mixes of day from the albums played lately, the
// latest first. Compilations and albums without an artist page do not seed
// any.
func DailyMixes(recent []AlbumSummary, day int64) []DailyMix {
	seen := map[string]bool{}
	var pool []AlbumSummary
	for _, a := range recent {
		if a.Artist.ID == "" || a.Artist.Various || seen[a.Artist.ID] {
			continue
		}
		seen[a.Artist.ID] = true
		pool = append(pool, a)
		if len(pool) == mixPool {
			break
		}
	}
	n := min(mixCount, len(pool))
	out := make([]DailyMix, n)
	if n == 0 {
		return out
	}
	shift := int(((day % int64(len(pool))) + int64(len(pool))) % int64(len(pool)))
	for i := range out {
		a := pool[(shift+i)%len(pool)]
		out[i] = DailyMix{N: i + 1, Artist: a.Artist, Album: a}
	}
	return out
}

// Mixes are p's mixes of day.
func (s *Service) Mixes(ctx context.Context, p identity.Principal, day int64) ([]DailyMix, error) {
	recent, err := s.RecentlyPlayed(ctx, p, 40)
	if err != nil {
		return nil, err
	}
	return DailyMixes(recent, day), nil
}
