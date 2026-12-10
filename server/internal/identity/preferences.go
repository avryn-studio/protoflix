package identity

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// PlaybackPreferences follow an account from one device to another. The server
// keeps them; choosing the tracks from them is the client's.
type PlaybackPreferences struct {
	// AudioLanguages and SubtitleLanguages are language tags, preferred first.
	// Empty: the language of the interface.
	AudioLanguages    []string `json:"audio_languages"`
	SubtitleLanguages []string `json:"subtitle_languages"`
	SubtitleMode      string   `json:"subtitle_mode"`
	MaxQualityLocal   string   `json:"max_quality_local"`
	// VoiceBoost lifts dialogue by 3 dB where the server folds 5.1 or 7.1
	// down to stereo (engine/ffmpeg/README.md, step E). Nil in a change:
	// kept as it was, for clients that send back only the fields they know.
	VoiceBoost *bool `json:"voice_boost"`
	// BurnStyledSubtitles: a styled subtitle (ASS/SSA) that comes with its
	// own fonts is drawn into the picture, with its places, fonts and
	// effects; false, it is sent as plain text and the picture is left as it
	// is. True by default. Nil in a change: kept as it was.
	BurnStyledSubtitles *bool `json:"burn_styled_subtitles"`
}

const (
	defaultSubtitleMode = "forced_only"
	defaultMaxQuality   = "original"
	maxLanguages        = 10
	// fallbackLocale is the language of a server nobody has set one for.
	fallbackLocale = "fr"
)

var (
	subtitleModes = []string{"off", defaultSubtitleMode, "always", "hearing_impaired"}
	maxQualities  = []string{defaultMaxQuality, "2160p", "1080p", "720p"}
)

func defaultPreferences() PlaybackPreferences {
	return PlaybackPreferences{AudioLanguages: []string{}, SubtitleLanguages: []string{},
		SubtitleMode: defaultSubtitleMode, MaxQualityLocal: defaultMaxQuality, VoiceBoost: new(bool), BurnStyledSubtitles: new(true)}
}

// Preferences returns the caller's, or the defaults.
func (s *Service) Preferences(ctx context.Context, p Principal) (PlaybackPreferences, error) {
	raw, err := s.store.GetPreferences(ctx, p.AccountID)
	if errors.Is(err, ErrNotFound) {
		return defaultPreferences(), nil
	}
	if err != nil {
		return PlaybackPreferences{}, err
	}
	out := defaultPreferences()
	if err := json.Unmarshal(raw, &out); err != nil {
		return PlaybackPreferences{}, err
	}
	return out, nil
}

// SetPreferences replaces the caller's. A field left out takes its default.
func (s *Service) SetPreferences(ctx context.Context, p Principal, in PlaybackPreferences) error {
	if in.SubtitleMode == "" {
		in.SubtitleMode = defaultSubtitleMode
	}
	if in.MaxQualityLocal == "" {
		in.MaxQualityLocal = defaultMaxQuality
	}
	if in.AudioLanguages == nil {
		in.AudioLanguages = []string{}
	}
	if in.SubtitleLanguages == nil {
		in.SubtitleLanguages = []string{}
	}
	if in.VoiceBoost == nil || in.BurnStyledSubtitles == nil {
		cur, err := s.Preferences(ctx, p)
		if err != nil {
			return err
		}
		if in.VoiceBoost == nil {
			in.VoiceBoost = cur.VoiceBoost
		}
		if in.BurnStyledSubtitles == nil {
			in.BurnStyledSubtitles = cur.BurnStyledSubtitles
		}
	}
	v := validation{}
	checkLanguages(v, "audio_languages", in.AudioLanguages)
	checkLanguages(v, "subtitle_languages", in.SubtitleLanguages)
	if !slices.Contains(subtitleModes, in.SubtitleMode) {
		v.add("subtitle_mode", "expected off, forced_only, always or hearing_impaired")
	}
	if !slices.Contains(maxQualities, in.MaxQualityLocal) {
		v.add("max_quality_local", "expected original, 2160p, 1080p or 720p")
	}
	if err := v.err(); err != nil {
		return err
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return s.store.PutPreferences(ctx, p.AccountID, raw, s.clock())
}

func checkLanguages(v validation, field string, tags []string) {
	if len(tags) > maxLanguages {
		v.add(field, "at most 10 languages")
		return
	}
	seen := make(map[string]bool, len(tags))
	for _, t := range tags {
		if len(t) > 16 || !localeRe.MatchString(t) {
			v.add(field, "expected language tags such as fr or en")
			return
		}
		if k := strings.ToLower(t); seen[k] {
			v.add(field, "a language appears twice")
			return
		} else {
			seen[k] = true
		}
	}
}

// DefaultLocale is the server's language: new accounts take it, and the login
// screen shows it. Public: it says nothing about anyone.
func (s *Service) DefaultLocale(ctx context.Context) (string, error) {
	l, err := s.store.GetDefaultLocale(ctx)
	if errors.Is(err, ErrNotFound) {
		return fallbackLocale, nil
	}
	return l, err
}

// SetDefaultLocale changes it (admin). Existing accounts keep their language.
func (s *Service) SetDefaultLocale(ctx context.Context, p Principal, locale string) error {
	if !p.IsAdmin() {
		return ErrForbidden
	}
	v := validation{}
	if len(locale) > 16 || !localeRe.MatchString(locale) {
		v.add("default_locale", "expected a language tag such as fr or en")
	}
	if err := v.err(); err != nil {
		return err
	}
	now := s.clock()
	return s.store.Atomic(ctx, func(st Store) error {
		if err := st.PutDefaultLocale(ctx, locale, p.AccountID, now); err != nil {
			return err
		}
		return st.Audit(ctx, AuditEvent{At: now, Actor: &p.AccountID, Action: "server.default_locale_updated", TargetType: "server",
			Details: map[string]any{"default_locale": locale}})
	})
}

// withDefaultLocale gives a new account the server's language when it asks for none.
func (s *Service) withDefaultLocale(ctx context.Context, in NewAccount) (NewAccount, error) {
	if in.Locale != "" {
		return in, nil
	}
	l, err := s.DefaultLocale(ctx)
	if err != nil {
		return in, err
	}
	in.Locale = l
	return in, nil
}
