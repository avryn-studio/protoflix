package catalog

import (
	"testing"
	"time"
)

func TestDailyMixes(t *testing.T) {
	alb := func(artist string) AlbumSummary {
		return AlbumSummary{ID: "a" + artist, Artist: ArtistRef{ID: artist, Name: artist}}
	}
	recent := []AlbumSummary{alb("A"), alb("B"), alb("A"), {Artist: ArtistRef{ID: "V", Various: true}}, alb("C"), alb("D"), alb("E"), alb("F"), alb("G")}
	names := func(ms []DailyMix) (s string) {
		for _, m := range ms {
			s += m.Artist.ID
		}
		return
	}
	if got := names(DailyMixes(recent, 0)); got != "ABC" {
		t.Errorf("day 0: %s", got)
	}
	if got := names(DailyMixes(recent, 5)); got != "FAB" {
		t.Errorf("day 5: %s (from the six latest artists, turning)", got)
	}
	if got := names(DailyMixes(recent, -1)); got != "FAB" {
		t.Errorf("before 1970: %s", got)
	}
	if ms := DailyMixes(recent[:1], 3); len(ms) != 1 || ms[0].N != 1 {
		t.Errorf("one artist: %+v", ms)
	}
	if ms := DailyMixes(nil, 3); ms == nil || len(ms) != 0 {
		t.Errorf("none: %#v", ms)
	}
	// Paris, 10 December 2026 at 00:30: already the 10th there, still the 9th in UTC.
	at := time.Date(2026, 12, 9, 23, 30, 0, 0, time.UTC)
	if Day(at, time.Hour) != Day(at, 0)+1 {
		t.Error("the day turns at the listener's midnight")
	}
}
