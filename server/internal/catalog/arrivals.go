package catalog

import (
	"time"

	"protoflix/server/internal/platform/id"
)

// Arrival is a film or an episode still downloading, already in the catalogue
// (ADR 0048): its file row stays "settling", with its path in the library's
// .protoflix folder, until the download ends and it moves to its place.
type Arrival struct {
	FileID     id.ID
	DownloadID id.ID
	SourceID   id.ID
	// RelPath is the .part file's path in its source.
	RelPath string
	// Name and TMDB are what identification reads (FileRef).
	Name string
	TMDB int64
	// Total and Done are bytes; RateBps how fast they come.
	Total, Done, RateBps int64
	Paused               bool
	UpdatedAt            time.Time
}

// Fraction is how much has arrived, in [0, 1].
func (a Arrival) Fraction() float64 {
	if a.Total <= 0 {
		return 0
	}
	return min(float64(a.Done)/float64(a.Total), 1)
}

// ArrivalView is what a client is told of a file still arriving.
type ArrivalView struct {
	// Percent received, 0 to 100.
	Percent int `json:"percent"`
	// RateBps: the download's rate, bytes per second.
	RateBps int64 `json:"rate_bps"`
	// WatchableInS: seconds before it can be watched from the start without
	// catching up with the download; 0: now; -1: unknown (paused, no rate).
	WatchableInS int64 `json:"watchable_in_s"`
	Paused       bool  `json:"paused"`
}

// View says, for a film of duration durationMs, when it can be watched
// without waiting: when what is left to download takes less than the film
// minus a margin (ADR 0048, §4).
func (a Arrival) View(durationMs int64) ArrivalView {
	v := ArrivalView{Percent: int(a.Fraction() * 100), RateBps: a.RateBps, Paused: a.Paused, WatchableInS: -1}
	if a.Paused || a.RateBps <= 0 || durationMs <= 0 {
		return v
	}
	left := float64(a.Total-a.Done) / float64(a.RateBps) // seconds to the end of the download
	room := float64(durationMs)/1000*0.8 - 120           // what watching gives it, with a margin
	if left <= room {
		v.WatchableInS = 0
		return v
	}
	// After waiting w seconds, left - w is still to come: it fits once
	// w = left - room.
	v.WatchableInS = int64(left - max(room, 0))
	return v
}
