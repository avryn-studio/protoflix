package catalog

import (
	"testing"

	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
)

// Held here and by two links: this server's own shows; the received ones
// stay out of the lists, and each knows the others.
func TestGroupTwins(t *testing.T) {
	own, viaBruno, viaChloe, alone := id.New(), id.New(), id.New(), id.New()
	set := groupTwins([]Twin{
		{ItemID: own, Key: "tmdb:603"},
		{ItemID: viaBruno, Key: "tmdb:603", Level: "play"},
		{ItemID: viaBruno, Key: "imdb:tt0133093", Level: "play"},
		{ItemID: viaChloe, Key: "imdb:tt0133093", Level: "copy"},
		{ItemID: alone, Key: "tmdb:1", Level: "view"},
	})
	if set.hidden[own] || set.hidden[alone] {
		t.Fatal("this server's own, or a work held once, hidden")
	}
	if !set.hidden[viaBruno] {
		t.Fatal("Bruno's copy of a film this server has is shown")
	}
	// Chloé's is the same film through Bruno's imdb id: hidden too.
	if !set.hidden[viaChloe] {
		t.Fatal("Chloé's copy, the same film through Bruno's, is shown")
	}
	if len(set.others[own]) != 2 {
		t.Fatalf("own: %+v", set.others[own])
	}

	// Two links, nothing here: the one that allows the most stays.
	a, b := id.New(), id.New()
	set = groupTwins([]Twin{{ItemID: a, Key: "k", Level: "view"}, {ItemID: b, Key: "k", Level: "play"}})
	if !set.hidden[a] || set.hidden[b] {
		t.Fatalf("view kept over play: %+v", set.hidden)
	}

	// A season here does not hide the whole series a link shares.
	mine, full := id.New(), id.New()
	set = groupTwins([]Twin{{ItemID: mine, Key: "tmdb:1399", Episodes: 10}, {ItemID: full, Key: "tmdb:1399", Level: "play", Episodes: 73}})
	if set.hidden[full] || len(set.others[mine]) != 1 {
		t.Fatalf("the fuller series is hidden: %+v", set.hidden)
	}
}

// A work without ids (its server has no metadata service) joins the work
// with ids of its title and year; never when two works with ids have it.
func TestGroupTwinsByTitle(t *testing.T) {
	own, copied := id.New(), id.New()
	set := groupTwins([]Twin{
		{ItemID: own, Key: "tmdb:385736"},
		{ItemID: own, Key: "idtitle:movie:la folle histoire de max et léon:2016"},
		{ItemID: copied, Key: "title:movie:la folle histoire de max et léon:2016", Level: "copy"},
	})
	if !set.hidden[copied] || len(set.others[own]) != 1 {
		t.Fatalf("the copy without ids is not the same film: %+v %+v", set.hidden, set.others)
	}
	// Two films of one title and year, with their own ids: not one, and the
	// one without ids cannot tell which it is.
	a, b, c := id.New(), id.New(), id.New()
	set = groupTwins([]Twin{
		{ItemID: a, Key: "tmdb:1"}, {ItemID: a, Key: "idtitle:movie:les misérables:2019"},
		{ItemID: b, Key: "tmdb:2", Level: "play"}, {ItemID: b, Key: "idtitle:movie:les misérables:2019", Level: "play"},
		{ItemID: c, Key: "title:movie:les misérables:2019", Level: "play"},
	})
	if len(set.hidden) != 0 || len(set.others[a]) != 0 {
		t.Fatalf("works of different ids made one by their title: %+v %+v", set.hidden, set.others)
	}
}

// Held twice here: the best picture shows, then the oldest; a series with
// more episodes wins, and one with fewer hides nothing.
func TestGroupTwinsHeldTwiceHere(t *testing.T) {
	older, newer := id.New(), id.New()
	if newer.String() < older.String() { // made within the same millisecond
		older, newer = newer, older
	}
	set := groupTwins([]Twin{{ItemID: older, Key: "tmdb:1", Picture: 46}, {ItemID: newer, Key: "tmdb:1", Picture: 46}})
	if !set.hidden[newer] || set.hidden[older] || len(set.others[older]) != 1 {
		t.Fatalf("same picture: the oldest is not the one shown: %+v", set.hidden)
	}
	hd, uhd := id.New(), id.New()
	set = groupTwins([]Twin{{ItemID: hd, Key: "tmdb:2", Picture: 31}, {ItemID: uhd, Key: "tmdb:2", Picture: 46}})
	if !set.hidden[hd] || set.hidden[uhd] {
		t.Fatalf("the 1080p copy is shown over the 4K one: %+v", set.hidden)
	}
	// A received copy never wins over one held here, whatever its picture.
	via := id.New()
	set = groupTwins([]Twin{{ItemID: hd, Key: "tmdb:2", Picture: 31}, {ItemID: via, Key: "tmdb:2", Level: "copy", Picture: 46}})
	if !set.hidden[via] || set.hidden[hd] {
		t.Fatalf("received over own: %+v", set.hidden)
	}
	// V2: chosen by hand, over the best picture.
	set = groupTwins([]Twin{{ItemID: hd, Key: "tmdb:2", Picture: 31, Chosen: true}, {ItemID: uhd, Key: "tmdb:2", Picture: 46}})
	if set.hidden[hd] || !set.hidden[uhd] || !set.chosen[hd] || set.chosen[uhd] {
		t.Fatalf("the copy chosen by hand is hidden: %+v %+v", set.hidden, set.chosen)
	}
	few, many := id.New(), id.New()
	set = groupTwins([]Twin{{ItemID: few, Key: "tmdb:3", Episodes: 3, Picture: 46}, {ItemID: many, Key: "tmdb:3", Episodes: 20, Picture: 31}})
	if !set.hidden[few] || set.hidden[many] {
		t.Fatalf("the series with fewer episodes is shown: %+v", set.hidden)
	}
}

// V2: at a same resolution, Dolby Vision before HDR10, HDR10 before SDR.
func TestRankPrefersDolbyVision(t *testing.T) {
	rank := func(hdr ma.HDR, w, h int) int {
		return (&version{video: &ma.Stream{Kind: ma.Video, Width: w, Height: h, HDR: hdr}}).rank()
	}
	if !(rank(ma.DolbyVision, 3840, 2160) > rank(ma.HDR10, 3840, 2160) && rank(ma.HDR10, 3840, 2160) > rank(ma.SDR, 3840, 2160)) {
		t.Fatal("4K: Dolby Vision, HDR10, SDR")
	}
	if rank(ma.DolbyVision, 1920, 1080) >= rank(ma.SDR, 3840, 2160) {
		t.Fatal("resolution first")
	}
}
