package naming

import "testing"

func TestDefaultTitlesAreKnownAgain(t *testing.T) {
	for _, s := range []string{DefaultSeasonTitle(0), DefaultSeasonTitle(2), DefaultEpisodeTitle(3), DefaultEpisodeTitle(112)} {
		if !IsDefaultTitle(s) {
			t.Errorf("%q not known as a stand-in", s)
		}
	}
	for _, s := range []string{"", "Saison", "Saison 2 bis", "Épisode -1", "Épisode +2", "Episode 3", "Le Retour", "Saison 1 : l'éveil"} {
		if IsDefaultTitle(s) {
			t.Errorf("%q taken for a stand-in", s)
		}
	}
}
