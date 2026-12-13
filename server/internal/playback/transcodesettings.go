package playback

import (
	"context"
	"log/slog"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transcoding"
)

// HybridSwitch turns hybrid conversions on and off (transcoding.Manager):
// once the card holds all the conversions it can, the next ones are decoded
// on the processor and still encoded by the card.
type HybridSwitch interface {
	SetHybrid(on bool)
	// HybridState: on, and whether this machine's card can take any.
	HybridState() (on, available bool)
	// ReleaseAhead and SetReleaseAhead: the lead past which a conversion all
	// on the card gives its place back (transcoding release.go).
	ReleaseAhead() time.Duration
	SetReleaseAhead(d time.Duration)
}

// TranscodeSettings are the administrator's choices for conversions.
type TranscodeSettings struct {
	// HybridDecode: once the card is full, decode further conversions on the
	// processor. Off by default: it takes processor from everything else.
	HybridDecode bool `json:"hybrid_decode"`
	// HybridAvailable: this machine's card can encode what the processor
	// decodes (read only).
	HybridAvailable bool `json:"hybrid_available"`
	// WhenTooSlow: what a conversion that cannot keep up does
	// (WhenSlowBestQuality, the default, or WhenSlowNeverPause; keepup.go).
	WhenTooSlow string `json:"when_too_slow"`
	// ReleaseAheadMinutes: a conversion all on the card, this many minutes
	// ahead of its player, stops and gives its place back; it starts again
	// when the player comes within 40 % of that. 10 by default.
	ReleaseAheadMinutes int `json:"release_ahead_minutes"`
	// PlaybackFirst: downloads and heavy tasks give way to what is watched
	// when it needs it (ADR 0068). On by default.
	PlaybackFirst bool `json:"playback_first"`
}

// TranscodeChange is what an administrator changes; nil: left as it is.
type TranscodeChange struct {
	HybridDecode        *bool
	WhenTooSlow         *string
	ReleaseAheadMinutes *int
	PlaybackFirst       *bool
}

var errBadReleaseAhead = &Error{"validation_failed", 422, "release_ahead_minutes must be between 2 and 30"}

// TranscodeSettings returns the choices (admin).
func (s *Service) TranscodeSettings(ctx context.Context, p identity.Principal) (TranscodeSettings, error) {
	if !p.IsAdmin() {
		return TranscodeSettings{}, ErrForbidden
	}
	on, err := s.store.TranscodeHybrid(ctx)
	if err != nil {
		return TranscodeSettings{}, err
	}
	slow, err := s.store.WhenTooSlow(ctx)
	if err != nil {
		return TranscodeSettings{}, err
	}
	yields, err := s.store.PlaybackFirst(ctx)
	if err != nil {
		return TranscodeSettings{}, err
	}
	set := TranscodeSettings{HybridDecode: on != nil && *on, WhenTooSlow: cmpOr(slow, WhenSlowBestQuality), PlaybackFirst: yields}
	if s.policy != nil {
		// The power mode holds them (ADR 0062): what is in force.
		pol := s.policy.Policy()
		set.HybridDecode, set.ReleaseAheadMinutes = pol.Hybrid, int(pol.ReleaseAhead/time.Minute)
		if s.hybrid != nil {
			_, set.HybridAvailable = s.hybrid.HybridState()
		}
	} else if s.hybrid != nil {
		_, set.HybridAvailable = s.hybrid.HybridState()
		set.ReleaseAheadMinutes = int(s.hybrid.ReleaseAhead() / time.Minute)
	} else if n, err := s.store.ReleaseAhead(ctx); err != nil {
		return TranscodeSettings{}, err
	} else {
		set.ReleaseAheadMinutes = 10
		if n != nil {
			set.ReleaseAheadMinutes = *n
		}
	}
	return set, nil
}

// SetTranscodeSettings records the choices and applies them at once to the
// conversions that start (admin). Those running are left as they are.
func (s *Service) SetTranscodeSettings(ctx context.Context, p identity.Principal, set TranscodeChange) (TranscodeSettings, error) {
	if !p.IsAdmin() {
		return TranscodeSettings{}, ErrForbidden
	}
	if w := set.WhenTooSlow; w != nil && *w != WhenSlowBestQuality && *w != WhenSlowNeverPause {
		return TranscodeSettings{}, errBadWhenSlow
	}
	if n := set.ReleaseAheadMinutes; n != nil && (time.Duration(*n)*time.Minute < transcoding.MinReleaseAhead || time.Duration(*n)*time.Minute > transcoding.MaxReleaseAhead) {
		return TranscodeSettings{}, errBadReleaseAhead
	}
	if s.policy != nil && (set.HybridDecode != nil || set.ReleaseAheadMinutes != nil) {
		// Through the power mode (ADR 0062): a change makes it custom.
		if err := s.changePolicy(ctx, p, func(pol *transcoding.Policy) {
			if set.HybridDecode != nil {
				pol.Hybrid = *set.HybridDecode
			}
			if n := set.ReleaseAheadMinutes; n != nil {
				pol.ReleaseAhead = time.Duration(*n) * time.Minute
			}
		}); err != nil {
			return TranscodeSettings{}, err
		}
		set.HybridDecode, set.ReleaseAheadMinutes = nil, nil
	}
	if set.HybridDecode != nil {
		if err := s.store.SetTranscodeHybrid(ctx, *set.HybridDecode, p.AccountID, s.now().UTC()); err != nil {
			return TranscodeSettings{}, err
		}
		if s.hybrid != nil {
			s.hybrid.SetHybrid(*set.HybridDecode)
		}
		s.log.InfoContext(ctx, "transcoding settings changed", slog.String("by", id.Encode(id.Account, p.AccountID)), slog.Bool("hybrid_decode", *set.HybridDecode))
	}
	if set.WhenTooSlow != nil {
		if err := s.store.SetWhenTooSlow(ctx, *set.WhenTooSlow, p.AccountID, s.now().UTC()); err != nil {
			return TranscodeSettings{}, err
		}
		s.log.InfoContext(ctx, "transcoding settings changed", slog.String("by", id.Encode(id.Account, p.AccountID)), slog.String("when_too_slow", *set.WhenTooSlow))
	}
	if on := set.PlaybackFirst; on != nil {
		if err := s.store.SetPlaybackFirst(ctx, *on, p.AccountID, s.now().UTC()); err != nil {
			return TranscodeSettings{}, err
		}
		s.pace.SetOn(*on) // at once, for what runs too
		s.log.InfoContext(ctx, "playback settings changed", slog.String("by", id.Encode(id.Account, p.AccountID)), slog.Bool("playback_first", *on))
	}
	if n := set.ReleaseAheadMinutes; n != nil {
		if err := s.store.SetReleaseAhead(ctx, *n, p.AccountID, s.now().UTC()); err != nil {
			return TranscodeSettings{}, err
		}
		if s.hybrid != nil {
			s.hybrid.SetReleaseAhead(time.Duration(*n) * time.Minute)
		}
		s.log.InfoContext(ctx, "transcoding settings changed", slog.String("by", id.Encode(id.Account, p.AccountID)), slog.Int("release_ahead_minutes", *n))
	}
	return s.TranscodeSettings(ctx, p)
}

// ApplyTranscodeSettings gives the conversions the recorded choices, at
// startup. Never set: left as the server's configuration says
// (PROTOFLIX_TRANSCODE_HYBRID, off by default).
func (s *Service) ApplyTranscodeSettings(ctx context.Context) error {
	first, err := s.store.PlaybackFirst(ctx)
	if err != nil {
		return err
	}
	s.pace.SetOn(first)
	if s.policy != nil {
		return s.ApplyPolicy(ctx) // the power mode holds them (ADR 0062)
	}
	if s.hybrid == nil {
		return nil
	}
	if n, err := s.store.ReleaseAhead(ctx); err != nil {
		return err
	} else if n != nil {
		s.hybrid.SetReleaseAhead(time.Duration(*n) * time.Minute)
	}
	on, err := s.store.TranscodeHybrid(ctx)
	if err != nil || on == nil {
		return err
	}
	s.hybrid.SetHybrid(*on)
	return nil
}
