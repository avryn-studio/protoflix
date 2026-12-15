package catalog

import (
	"context"
	"errors"
	"strings"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Subtitles fetched for a file live outside its library, which the server only
// reads (ADR 0024, lot 8). They are offered as more sidecars: Root names their
// folder, and a saved sidecar's place is told apart from a library path by a
// prefix no path can carry.
const savedMark = "\x00"

// SavedRef is how a saved sidecar's place travels with a playback plan.
func SavedRef(root, rel string) string { return savedMark + root + savedMark + rel }

// SplitSavedRef reads it back; ok is false for a file beside the film.
func SplitSavedRef(ref string) (root, rel string, ok bool) {
	rest, found := strings.CutPrefix(ref, savedMark)
	if !found {
		return "", "", false
	}
	root, rel, ok = strings.Cut(rest, savedMark)
	return root, rel, ok
}

// Ref is the sidecar's place for the playback layer.
func (s Sidecar) Ref() string {
	if s.Root != "" {
		return SavedRef(s.Root, s.RelPath)
	}
	return s.RelPath
}

// SetSavedSubtitles gives the subtitles saved for a file.
func (s *Service) SetSavedSubtitles(f func(fileID id.ID) []Sidecar) { s.saved = f }

func (s *Service) savedOf(fileID id.ID) []Sidecar {
	if s.saved == nil {
		return nil
	}
	return s.saved(fileID)
}

// LanguageCode turns a language as written in names or by services ("fr",
// "french") into the form the analysis stores ("fre"); "" when unknown.
func LanguageCode(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if base, _, found := strings.Cut(s, "-"); found { // "pt-br": its language
		s = base
	}
	return sidecarLanguages[s]
}

// SubtitleTarget is what a subtitle search needs to know of what is played.
type SubtitleTarget struct {
	Kind          Kind
	Title         string
	Year          *int
	IDs           map[string]string // the film's or the episode's
	Season        *int
	Episode       *int
	SeriesIDs     map[string]string
	SeriesTitle   string
	Playable      Playable
	VersionFileID id.ID
	LibraryID     id.ID
}

// SubtitleTarget resolves an item for a subtitle search, with the same rights as
// playing it.
func (s *Service) SubtitleTarget(ctx context.Context, p identity.Principal, itemID id.ID, versionID *id.ID) (SubtitleTarget, error) {
	pl, err := s.Playable(ctx, p, itemID, versionID)
	if err != nil {
		return SubtitleTarget{}, err
	}
	if pl.Kind != Movie && pl.Kind != Episode && pl.Kind != PersonalVideo {
		return SubtitleTarget{}, ErrNotPlayable
	}
	it, err := s.store.Item(ctx, itemID)
	if err != nil {
		return SubtitleTarget{}, err
	}
	// A title a linked server shares: its file and its tracks are there; one
	// saved here would never be offered (ADR 0050).
	if _, shared := s.originsOf(ctx)[it.LibraryID]; shared {
		return SubtitleTarget{}, errShared
	}
	t := SubtitleTarget{Kind: it.Kind, Title: it.Title, Year: it.Year, Playable: pl, VersionFileID: pl.FileID, LibraryID: it.LibraryID}
	if s.curate != nil {
		if t.IDs, err = s.curate.ExternalIDs(ctx, it.ID); err != nil {
			return SubtitleTarget{}, err
		}
	}
	if it.Kind == Episode {
		t.Episode = it.Index
		if it.ParentID != nil {
			if season, err := s.store.Item(ctx, *it.ParentID); err == nil {
				t.Season = season.Index
			}
		}
		if series, err := s.store.Item(ctx, it.RootID); err == nil {
			t.SeriesTitle, t.Year = series.Title, series.Year
			if s.curate != nil {
				if t.SeriesIDs, err = s.curate.ExternalIDs(ctx, series.ID); err != nil {
					return SubtitleTarget{}, err
				}
			}
		}
	}
	return t, nil
}

// SubtitleTargets resolves what an item holds: itself when it can be played, the
// episodes of a season or a series. Those that cannot be read now are left out.
func (s *Service) SubtitleTargets(ctx context.Context, p identity.Principal, itemID id.ID) ([]SubtitleTarget, error) {
	it, _, err := s.visibleRoot(ctx, p, itemID)
	if err != nil {
		return nil, err
	}
	if it.Kind != Season && it.Kind != Series {
		t, err := s.SubtitleTarget(ctx, p, itemID, nil)
		if err != nil {
			return nil, err
		}
		return []SubtitleTarget{t}, nil
	}
	kids, err := s.store.Children(ctx, it.ID)
	if err != nil {
		return nil, err
	}
	var out []SubtitleTarget
	for _, k := range kids {
		ts, err := s.SubtitleTargets(ctx, p, k.ID)
		var said *Error
		if errors.As(err, &said) {
			continue // offline, missing, not analysed yet, shared
		}
		if err != nil {
			return nil, err
		}
		out = append(out, ts...)
	}
	return out, nil
}
