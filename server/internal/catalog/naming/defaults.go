package naming

import (
	"strconv"
	"strings"
)

// DefaultSeasonTitle names a season no file and no provider named. The
// catalogue keeps it as the title; clients show their own words instead,
// told by IsDefaultTitle.
func DefaultSeasonTitle(n int) string {
	if n == 0 {
		return "Épisodes spéciaux"
	}
	return "Saison " + strconv.Itoa(n)
}

// DefaultEpisodeTitle names an episode no file and no provider named.
func DefaultEpisodeTitle(n int) string { return "Épisode " + strconv.Itoa(n) }

// IsDefaultTitle says title is one the server made up for a season or an
// episode: clients name it in their language from its number.
func IsDefaultTitle(title string) bool {
	if title == "Épisodes spéciaux" {
		return true
	}
	for _, p := range []string{"Saison ", "Épisode "} {
		if n, ok := strings.CutPrefix(title, p); ok {
			_, err := strconv.Atoi(n)
			return err == nil && n != "" && n[0] != '+' && n[0] != '-'
		}
	}
	return false
}
