package playback

import (
	"context"
	"log/slog"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// maxLiveSessions bounds the listing: far more than a home server plays.
const maxLiveSessions = 500

// softwareEncoder is the encoder without a hardware chain (ADR 0010).
const softwareEncoder = "libx264"

// ErrForbidden refuses what only an administrator may see.
var ErrForbidden = &Error{"forbidden", 403, "administrators only"}

// LiveRecord is a session running now, with what the listing shows.
type LiveRecord struct {
	Record
	AccountName    string
	Device, Client string
	Title          string // of the work: the series for an episode
	Private        bool   // of someone's own library: Title is PrivateContentTitle
	ParentID       *id.ID // the series, for an episode
	Episode        *EpisodeRef
	Streams        map[int]SourceTrack // of the file, by stream number
}

// EpisodeRef places an episode in its series.
type EpisodeRef struct {
	Season int    `json:"season,omitempty"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	// Untitled: Title is the server's stand-in ("Épisode 3"); clients name
	// it in their language.
	Untitled bool `json:"untitled,omitempty"`
}

// SourceTrack describes a track of the file being read.
type SourceTrack struct {
	Codec         string `json:"codec"`
	Profile       string `json:"profile,omitempty"`
	Width         int    `json:"width,omitempty"`
	Height        int    `json:"height,omitempty"`
	BitDepth      int    `json:"bit_depth,omitempty"`
	HDR           string `json:"hdr,omitempty"`
	Channels      int    `json:"channels,omitempty"`
	ChannelLayout string `json:"channel_layout,omitempty"`
	Language      string `json:"language,omitempty"`
}

// AdminAccount is who is playing.
type AdminAccount struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}

// AdminSource is what the session reads.
type AdminSource struct {
	Video *SourceTrack `json:"video,omitempty"`
	Audio *SourceTrack `json:"audio,omitempty"`
}

// AdminSession is a running session as an administrator sees it
// (AdminPlaybackSession). It tells what the server does with the file, and
// gives no way to watch: no media URL, no token, no path.
type AdminSession struct {
	View
	Account AdminAccount `json:"account"`
	Device  string       `json:"device"`
	Client  string       `json:"client"`
	ItemID  string       `json:"item_id"`
	Title   string       `json:"title"`
	// Private: a work of someone's own library; Title is "Contenu privé",
	// which clients say in their language.
	Private bool `json:"private,omitempty"`
	// Artist and Image: a song played outside any session (Listen), which
	// has no item; empty otherwise.
	Artist         string      `json:"artist,omitempty"`
	Image          string      `json:"image,omitempty"`
	ParentID       string      `json:"parent_id,omitempty"`
	Episode        *EpisodeRef `json:"episode"`
	Network        string      `json:"network"`
	Source         AdminSource `json:"source"`
	Tracks         []Track     `json:"tracks"`
	Encoder        *string     `json:"encoder"`
	TranscodeSpeed *float64    `json:"transcode_speed"`
	// Chain: where the conversion runs, when every chain is used (ADR 0061).
	Chain          *Placed   `json:"chain,omitempty"`
	StartedAt      time.Time `json:"started_at"`
	LastActivityAt time.Time `json:"last_activity_at"`
}

// Publisher sends events to connected clients (events.Bus).
type Publisher interface {
	Publish(topic, typ string, data any, aud events.Audience)
}

// EndedEvent is the data of a sessions.ended event.
type EndedEvent struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// publishLive tells administrators how a running session stands, in the view
// of LiveSessions. The change is made: a failure here only costs the event.
func (s *Service) publishLive(ctx context.Context, sessionID id.ID) {
	if s.events == nil {
		return
	}
	list, err := s.liveSessions(context.WithoutCancel(ctx))
	if err != nil {
		s.log.WarnContext(ctx, "session event not sent", slog.Any("error", err))
		return
	}
	want := id.Encode(id.Session, sessionID)
	for _, a := range list {
		if a.ID == want {
			s.events.Publish("sessions", "updated", a, events.Audience{Admins: true})
			return
		}
	}
}

func (s *Service) publishEnded(sessionID id.ID, state string) {
	s.pace.End(sessionID)
	if s.events != nil {
		s.events.Publish("sessions", "ended", EndedEvent{ID: id.Encode(id.Session, sessionID), State: state}, events.Audience{Admins: true})
	}
}

// LiveSessions lists the sessions running now, the latest first (admin).
func (s *Service) LiveSessions(ctx context.Context, p identity.Principal) ([]AdminSession, error) {
	if !p.IsAdmin() {
		return nil, ErrForbidden
	}
	return s.liveSessions(ctx)
}

// ErrStopped tells a player that an administrator stopped its session: it stops too, and does not open another
// one by itself as it does after an expiry (ErrEnded).
var ErrStopped = &Error{"session_stopped", 409, "an administrator stopped this playback"}

// StopByAdmin ends someone's playback from the administration: a conversion that takes the machine, a film left
// running. The position is kept, as for any stop. The player learns it at its next request.
func (s *Service) StopByAdmin(ctx context.Context, p identity.Principal, sessionID id.ID) error {
	if !p.IsAdmin() {
		return ErrForbidden
	}
	if s.stopListen(sessionID) {
		return nil // a song in passing: the next one asked shows again
	}
	r, err := s.store.Get(ctx, sessionID)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	s.stopped.Store(r.ID, now)
	s.stopped.Range(func(k, v any) bool { // a day is long enough for any player to have asked again
		if now.Sub(v.(time.Time)) > 24*time.Hour {
			s.stopped.Delete(k)
		}
		return true
	})
	if s.runner != nil && r.Mode != DirectPlay {
		s.runner.Stop(r.ID)
	}
	if r.EndedAt != nil {
		return nil
	}
	if err := s.store.End(ctx, r, "stopped", "stopped_by_admin", now); err != nil {
		return err
	}
	s.note(ctx, r.ID, EventEnded, r.PositionMs, "stopped_by_admin")
	s.publishEnded(r.ID, "stopped")
	return nil
}

// endedError is what a request on an ended session gets: stopped by an administrator, or simply ended.
func (s *Service) endedError(sessionID id.ID) error {
	if _, ok := s.stopped.Load(sessionID); ok {
		return ErrStopped
	}
	return ErrEnded
}

// EndAccount ends what an account is watching: it is going away.
func (s *Service) EndAccount(ctx context.Context, account id.ID) error {
	return s.endAccount(ctx, account, "account_deleted")
}

// RightsChanged ends an account's playbacks when an administrator changed its rights: libraries, age,
// remote access and quality are read at the start of a playback, and a player that keeps fetching
// without its heartbeat would otherwise keep a withdrawn title for hours (audit V1, 11.1). The player
// starts again, under the new rights.
func (s *Service) RightsChanged(ctx context.Context, account id.ID) error {
	return s.endAccount(ctx, account, "rights_withdrawn")
}

func (s *Service) endAccount(ctx context.Context, account id.ID, reason string) error {
	recs, err := s.store.Live(ctx, s.now().UTC().Add(-ExpireAfter), maxLiveSessions)
	if err != nil {
		return err
	}
	for _, r := range recs {
		if r.Record.AccountID != account {
			continue
		}
		if s.runner != nil && r.Record.Mode != DirectPlay {
			s.runner.Stop(r.Record.ID)
		}
		if err := s.store.End(ctx, r.Record, "stopped", reason, s.now().UTC()); err != nil {
			return err
		}
		s.publishEnded(r.Record.ID, "stopped")
	}
	return nil
}

// HasLive reports whether anyone is watching something.
func (s *Service) HasLive(ctx context.Context) (bool, error) {
	list, err := s.liveSessions(ctx)
	return len(list) > 0, err
}

func (s *Service) liveSessions(ctx context.Context) ([]AdminSession, error) {
	recs, err := s.store.Live(ctx, s.now().UTC().Add(-ExpireAfter), maxLiveSessions)
	if err != nil {
		return nil, err
	}
	out := make([]AdminSession, 0, len(recs))
	for _, r := range recs {
		a := AdminSession{View: s.buildView(r.Record, false), Account: AdminAccount{ID: id.Encode(id.Account, r.AccountID), DisplayName: r.AccountName},
			Device: r.Device, Client: r.Client, ItemID: id.Encode(id.Item, r.ItemID), Title: r.Title, Private: r.Private, Episode: r.Episode, Network: r.Network,
			Tracks: r.Plan.Tracks, StartedAt: r.StartedAt, LastActivityAt: r.LastActivity}
		if r.ParentID != nil {
			a.ParentID = id.Encode(id.Item, *r.ParentID)
		}
		a.Chain = s.chainNow(r.ID, r.Plan.Placement)
		for _, t := range r.Plan.Tracks {
			src, known := r.Streams[t.Stream]
			switch {
			case t.Kind == "video":
				if known {
					a.Source.Video = &src
				}
				if t.Action == "transcode" {
					enc := t.Encoder
					if enc == "" {
						enc = softwareEncoder // a session started before this field
					}
					a.Encoder = &enc
				}
			case t.Kind == "audio" && known:
				a.Source.Audio = &src
			}
		}
		if a.ConversionSpeed > 0 {
			speed := a.ConversionSpeed
			a.TranscodeSpeed = &speed
		}
		out = append(out, a)
	}
	return append(out, s.listenSessions(ctx)...), nil
}

// chainNow: where a placed conversion runs now. Stopped ahead, it may have
// gone on on another card giving the same picture (ADR 0061, transcoding's
// release_pool.go).
func (s *Service) chainNow(sid id.ID, pl *Placed) *Placed {
	pc, ok := s.runner.(Placer)
	if pl == nil || !ok {
		return pl
	}
	in, ok := s.runner.Info(sid)
	if !ok || in.Chain == "" || in.Chain == pl.Chain {
		return pl
	}
	now := *pl
	now.Chain, now.Label = in.Chain, in.Chain
	for _, c := range pc.Chains() {
		if c.Hardware.Name == in.Chain {
			now.Label = c.Label
		}
	}
	return &now
}
