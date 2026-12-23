package catalog

import (
	"context"
	"testing"
	"time"

	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

func TestTwoSwappedLettersAreTheSameWord(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"endgame", "engdame", true},
		{"endgame", "endgame", true},
		{"endgame", "edngame", true},
		{"house", "horse", false}, // another word, not a slip of the fingers
		{"alien", "aliens", false},
		{"saw", "asw", false}, // too short to tell
		{"endgame", "egndmae", false},
	} {
		if got := sameWord(c.a, c.b); got != c.want {
			t.Errorf("%s / %s: %v", c.a, c.b, got)
		}
	}
}

// altTMDB answers as TMDB did for "Avengers.Engdame.Encore.2026…": nothing for
// the misspelt name, "Avengers: Endgame" (2019) once the word is left out, and
// "Avengers Endgame: Encore" among its other names, that of its re-release.
type altTMDB struct{ searches []string }

var endgame = metadata.Candidate{ID: "299534", Title: "Avengers : Endgame", OriginalTitle: "Avengers: Endgame", Year: 2019, Popularity: 65}

func (f *altTMDB) Name() string { return "tmdb" }
func (f *altTMDB) Search(_ context.Context, _ metadata.Kind, title string, _ int) ([]metadata.Candidate, error) {
	f.searches = append(f.searches, title)
	if title == "Avengers Encore" {
		return []metadata.Candidate{endgame}, nil
	}
	return nil, nil
}
func (f *altTMDB) AlternativeTitles(_ context.Context, _ metadata.Kind, id string) ([]metadata.AltTitle, error) {
	if id != endgame.ID {
		return nil, nil
	}
	return []metadata.AltTitle{{Title: "Vingadores: Ultimato"}, {Title: "Avengers Endgame: Encore", ReRelease: true}}, nil
}
func (f *altTMDB) Details(_ context.Context, _ metadata.Kind, id string) (metadata.Details, error) {
	return metadata.Details{ID: id, Title: endgame.Title, Year: endgame.Year}, nil
}
func (f *altTMDB) Season(context.Context, string, int) (metadata.SeasonDetails, error) {
	return metadata.SeasonDetails{}, metadata.ErrNotFound
}
func (f *altTMDB) FindByExternal(context.Context, metadata.Kind, string, string) (string, error) {
	return "", nil
}
func (f *altTMDB) Images(context.Context, metadata.Kind, string) ([]metadata.Image, error) {
	return nil, nil
}
func (f *altTMDB) Image(context.Context, string, string) ([]byte, string, error) {
	return nil, "", metadata.ErrNotFound
}

type matchLog struct{ updates []MatchUpdate }

func (s *matchLog) ToMatch(context.Context, id.ID, time.Time, time.Time, int) ([]MatchItem, error) {
	return nil, nil
}
func (s *matchLog) ApplyMatch(_ context.Context, u MatchUpdate) error {
	s.updates = append(s.updates, u)
	return nil
}
func (s *matchLog) Reunite(_ context.Context, itemID id.ID, _, _ string, _ time.Time) (id.ID, error) {
	return itemID, nil
}

func (s *matchLog) MatchFinished(context.Context, id.ID) error          { return nil }
func (s *matchLog) Children(context.Context, id.ID) ([]Item, error)     { return nil, nil }
func (s *matchLog) PurgeUnusedCredits(context.Context, time.Time) error { return nil }

// A misspelt file name of a re-release, with the year of the file, is still the
// work: found by leaving the wrong word out, recognised by its other name.
func TestAMisspeltReReleaseIsRecognised(t *testing.T) {
	store, p := &matchLog{}, &altTMDB{}
	m := NewMatcher(store, nil)
	state, err := m.matchOne(context.Background(), p, MatchItem{ID: id.New(), Kind: Movie, Title: "Avengers Engdame Encore", Year: 2026})
	if err != nil || state != Auto {
		t.Fatalf("state %q, %v (searches %q, updates %+v)", state, err, p.searches, store.updates)
	}
	last := store.updates[len(store.updates)-1]
	if last.State != Auto || last.IDs["tmdb"] != endgame.ID {
		t.Fatalf("applied: %+v", last)
	}
	// Without its other names, the same film would only have been proposed.
	cands, scores := Rank("Avengers Engdame Encore", 2026, []metadata.Candidate{endgame})
	if confident("Avengers Engdame Encore", cands, scores) {
		t.Fatalf("sure without the other names: %v", scores)
	}
}
