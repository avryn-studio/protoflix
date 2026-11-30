package playback

import (
	"context"
	"sync"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Listening is a song played straight from a file the server serves outside
// any session: a YouTube song played in passing (ADR 0051). It has no
// session, no item and no progress, yet it is someone playing on the server:
// the administration shows it among the sessions running now.
type Listening struct {
	Key      string // the song, as its route names it (a YouTube video id)
	Title    string
	Artist   string
	Image    string // a picture's URL, empty when none
	Duration time.Duration
	Codec    string // of the file, "opus"
	Channels int
}

// listenGrace: how long after its end a song stays shown, for a pause or a
// late start.
const listenGrace = 30 * time.Second

// listenNoLength: how long a song of unknown length stays without a new
// request.
const listenNoLength = 10 * time.Minute

type listen struct {
	id          id.ID
	account     id.ID
	accountName string
	device      id.ID
	network     identity.Network
	l           Listening
	started     time.Time
	seen        time.Time
}

// listens holds the songs being listened to, one per account and device:
// a device plays one thing at a time.
type listens struct {
	mu sync.Mutex
	by map[[2]id.ID]*listen
}

// DeviceNamer tells a device's name and client (the store does).
type DeviceNamer interface {
	DeviceOf(ctx context.Context, deviceID id.ID) (name, client string, err error)
}

// Listen notes that p listens to a song now, on its device. The same song
// asked again (the player reading further) keeps its start; another one
// replaces it. started tells a new listen.
func (s *Service) Listen(ctx context.Context, p identity.Principal, l Listening) (started bool) {
	if p.AccountID == (id.ID{}) || l.Key == "" {
		return false
	}
	now := s.now().UTC()
	key := [2]id.ID{p.AccountID, p.DeviceID}
	s.listening.mu.Lock()
	if s.listening.by == nil {
		s.listening.by = map[[2]id.ID]*listen{}
	}
	old := s.listening.by[key]
	if old != nil && old.l.Key == l.Key && !s.listenOver(old, now) {
		old.seen = now
		s.listening.mu.Unlock()
		return false
	}
	n := &listen{id: id.New(), account: p.AccountID, accountName: p.DisplayName, device: p.DeviceID, network: p.Network, l: l, started: now, seen: now}
	s.listening.by[key] = n
	s.listening.mu.Unlock()
	if old != nil {
		s.publishEnded(old.id, "completed")
	}
	s.publishLive(ctx, n.id)
	return true
}

// EndListening forgets what a device listens to: it plays a session now.
func (s *Service) EndListening(accountID, deviceID id.ID) {
	key := [2]id.ID{accountID, deviceID}
	s.listening.mu.Lock()
	old := s.listening.by[key]
	delete(s.listening.by, key)
	s.listening.mu.Unlock()
	if old != nil {
		s.publishEnded(old.id, "completed")
	}
}

func (s *Service) listenOver(l *listen, now time.Time) bool {
	if l.l.Duration > 0 {
		return now.After(l.started.Add(l.l.Duration + listenGrace))
	}
	return now.After(l.seen.Add(listenNoLength))
}

// stopListen ends a song from the administration; false: not one.
func (s *Service) stopListen(sessionID id.ID) bool {
	s.listening.mu.Lock()
	defer s.listening.mu.Unlock()
	for k, l := range s.listening.by {
		if l.id == sessionID {
			delete(s.listening.by, k)
			go s.publishEnded(sessionID, "stopped")
			return true
		}
	}
	return false
}

// listenSessions are the songs listened to now, as the administration's
// sessions; the ended ones are dropped on the way.
func (s *Service) listenSessions(ctx context.Context) []AdminSession {
	now := s.now().UTC()
	s.listening.mu.Lock()
	var live []listen
	for k, l := range s.listening.by {
		if s.listenOver(l, now) {
			delete(s.listening.by, k)
			continue
		}
		live = append(live, *l)
	}
	s.listening.mu.Unlock()
	namer, _ := s.store.(DeviceNamer)
	out := make([]AdminSession, 0, len(live))
	for _, l := range live {
		a := AdminSession{Account: AdminAccount{ID: id.Encode(id.Account, l.account), DisplayName: l.accountName},
			Title: l.l.Title, Artist: l.l.Artist, Image: l.l.Image, Network: string(l.network), Tracks: []Track{},
			StartedAt: l.started, LastActivityAt: l.seen}
		if namer != nil && l.device != (id.ID{}) {
			a.Device, a.Client, _ = namer.DeviceOf(ctx, l.device)
		}
		a.ID = id.Encode(id.Session, l.id)
		a.State = "playing"
		a.Mode = DirectPlay
		a.Reasons = []Reason{}
		a.DurationMs = l.l.Duration.Milliseconds()
		a.PositionMs = min(now.Sub(l.started), max(l.l.Duration, 0)).Milliseconds()
		if l.l.Duration == 0 {
			a.PositionMs = 0
		}
		if l.l.Codec != "" {
			a.Source.Audio = &SourceTrack{Codec: l.l.Codec, Channels: l.l.Channels}
		}
		out = append(out, a)
	}
	return out
}
