package playback

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Event kinds of a session's timeline.
const (
	// PrivateContentTitle replaces a title of someone's own library in what
	// administrators see (authn-authz.md §7). The views also say "private":
	// clients put it in their language.
	PrivateContentTitle = "Contenu privé"

	EventStarted  = "started"
	EventPlaying  = "playing"
	EventPaused   = "paused"
	EventBuffer   = "buffering"
	EventSeek     = "seek"
	EventFallback = "software_fallback"
	// EventLowered: "never pause" lowered the picture's size (keepup.go).
	EventLowered = "lowered"
	EventEnded   = "ended"
	// EventClientError: the player says what failed on its side; the detail
	// is its code, then what it said ("decoder_failed: hevc Main 10 …").
	EventClientError = "client_error"
)

// SessionEvent is a moment of a playback (GET /admin/sessions/{id}/events).
type SessionEvent struct {
	At         time.Time `json:"at"`
	Kind       string    `json:"kind"`
	PositionMs int64     `json:"position_ms"`
	Detail     string    `json:"detail,omitempty"`
}

// EndedRecord is a finished session, with what the history shows.
type EndedRecord struct {
	LiveRecord
	EndReason string
}

// HistoryEntry is a finished session as an administrator reads it. Like the live
// listing, it tells what the server did, with no way to watch.
type HistoryEntry struct {
	ID      string       `json:"id"`
	Account AdminAccount `json:"account"`
	Device  string       `json:"device"`
	Client  string       `json:"client"`
	ItemID  string       `json:"item_id"`
	Title   string       `json:"title"`
	// Private: a work of someone's own library (Title "Contenu privé").
	Private  bool        `json:"private,omitempty"`
	ParentID string      `json:"parent_id,omitempty"`
	Episode  *EpisodeRef `json:"episode"`
	Mode     Mode        `json:"mode"`
	// VideoKept: the picture went out as the file holds it, the sound alone
	// converted when Mode is transcode (V1 review, 5.1). Nil: no picture.
	VideoKept  *bool     `json:"video_kept"`
	State      string    `json:"state"`
	EndReason  string    `json:"end_reason"`
	Reasons    []Reason  `json:"reasons"`
	Encoder    *string   `json:"encoder"`
	Network    string    `json:"network"`
	PositionMs int64     `json:"position_ms"`
	DurationMs int64     `json:"duration_ms"`
	StartedAt  time.Time `json:"started_at"`
	EndedAt    time.Time `json:"ended_at"`
}

// HistoryPage is a page of finished sessions, the latest first.
type HistoryPage struct {
	Items      []HistoryEntry `json:"items"`
	NextCursor *string        `json:"next_cursor"`
}

type historyCursor struct {
	Started int64  `json:"s"`
	ID      []byte `json:"i"`
}

// errBadCursor refuses a cursor that did not come from here.
var errBadCursor = &Error{"bad_request", 400, "malformed cursor"}

// SessionHistory lists finished sessions (admin).
func (s *Service) SessionHistory(ctx context.Context, p identity.Principal, cursor string, limit int) (HistoryPage, error) {
	if !p.IsAdmin() {
		return HistoryPage{}, ErrForbidden
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var before *historyCursor
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		var c historyCursor
		if err != nil || json.Unmarshal(raw, &c) != nil || len(c.ID) != 16 {
			return HistoryPage{}, errBadCursor
		}
		before = &c
	}
	var startedBefore *time.Time
	var idBefore []byte
	if before != nil {
		t := time.UnixMilli(before.Started).UTC()
		startedBefore, idBefore = &t, before.ID
	}
	recs, err := s.store.Ended(ctx, startedBefore, idBefore, limit+1)
	if err != nil {
		return HistoryPage{}, err
	}
	page := HistoryPage{Items: make([]HistoryEntry, 0, min(len(recs), limit))}
	if len(recs) > limit {
		recs = recs[:limit]
		last := recs[limit-1]
		raw, err := json.Marshal(historyCursor{Started: last.StartedAt.UnixMilli(), ID: last.ID.Bytes()})
		if err != nil {
			return HistoryPage{}, err
		}
		next := base64.RawURLEncoding.EncodeToString(raw)
		page.NextCursor = &next
	}
	for _, r := range recs {
		e := HistoryEntry{ID: id.Encode(id.Session, r.ID), Account: AdminAccount{ID: id.Encode(id.Account, r.AccountID), DisplayName: r.AccountName},
			Device: r.Device, Client: r.Client, ItemID: id.Encode(id.Item, r.ItemID), Title: r.Title, Private: r.Private, Episode: r.Episode, Mode: r.Mode, State: r.State,
			EndReason: r.EndReason, Reasons: r.Plan.Reasons, Network: r.Network, PositionMs: r.PositionMs, DurationMs: r.DurationMs, StartedAt: r.StartedAt,
			VideoKept: videoKept(r.Plan)}
		if e.Reasons == nil {
			e.Reasons = []Reason{}
		}
		if r.EndedAt != nil {
			e.EndedAt = *r.EndedAt
		}
		if r.ParentID != nil {
			e.ParentID = id.Encode(id.Item, *r.ParentID)
		}
		for _, t := range r.Plan.Tracks {
			if t.Kind == "video" && t.Action == "transcode" {
				enc := t.Encoder
				if enc == "" {
					enc = softwareEncoder
				}
				e.Encoder = &enc
			}
		}
		page.Items = append(page.Items, e)
	}
	return page, nil
}

// videoKept reads it in a session's plan, fixed for the session (a change of
// quality opens another): whether its video track was copied, nil when it has none.
func videoKept(p Plan) *bool {
	for _, t := range p.Tracks {
		if t.Kind == "video" {
			kept := t.Action != "transcode"
			return &kept
		}
	}
	return nil
}

// SessionEvents returns the timeline of a session (admin).
func (s *Service) SessionEvents(ctx context.Context, p identity.Principal, sessionID id.ID) ([]SessionEvent, error) {
	if !p.IsAdmin() {
		return nil, ErrForbidden
	}
	if _, err := s.store.Get(ctx, sessionID); err != nil {
		return nil, err
	}
	return s.store.Events(ctx, sessionID)
}

// note records a moment of a session. It is told after the fact: a failure here
// must not cost the playback.
func (s *Service) note(ctx context.Context, sessionID id.ID, kind string, positionMs int64, detail string) {
	err := s.store.AddEvent(context.WithoutCancel(ctx), sessionID, SessionEvent{At: s.now().UTC(), Kind: kind, PositionMs: positionMs, Detail: detail})
	if err != nil && !errors.Is(err, context.Canceled) {
		s.log.WarnContext(ctx, "session event not kept", slog.Any("error", err))
	}
}

// noteFallback says so when the hardware just gave way to the processor.
func (s *Service) noteFallback(ctx context.Context, sessionID id.ID, positionMs int64) {
	if s.runner == nil {
		return
	}
	if in, ok := s.runner.Info(sessionID); ok && in.SoftwareFallback {
		s.note(ctx, sessionID, EventFallback, positionMs, "")
	}
}
