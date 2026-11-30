package catalog

import (
	"context"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// timed writes cues from their starts in seconds, each lasting two seconds at most.
func timed(lines ...any) []Cue {
	var out []Cue
	for i := 0; i+1 < len(lines); i += 2 {
		s := int64(lines[i].(int)) * 1000
		out = append(out, Cue{StartMs: s, EndMs: s + 1500, Text: lines[i+1].(string)})
	}
	return out
}

// S04E02 of a real show, as its subtitles run: the clips, the announcement among them, a silence, the story.
func measuredRecap() []Cue {
	return timed(10, "Tu vends pas ici.", 11, "Cette boîte, elle est à moi.", 13, "Les ecstas sont où ?", 16, "Bingo !",
		19, "Précédemment dans\r\nTulsa King.", 22, "C'est parti !", 25, "Je couvrirai vos arrières.", 30, "Le meilleur millésime.",
		36, "Bradley a appelé.", 41, "La gouverneure adjointe.", 47, "Tu veux savoir.", 53, "J'aimerais que tu intègres mon cabinet.",
		58, "Si Dwight résiste aux balles,", 62, "ce n'est pas notre cas.", 63, "L'avion s'est écrasé.",
		80, "Loin de la foule déchaînée", 107, "Messagerie vocale", 119, "Nous sommes réunis aujourd'hui")
}

func TestFindRecapFollowsTheSubtitlesAroundTheAnnouncement(t *testing.T) {
	m, ok := findRecap(measuredRecap())
	if !ok {
		t.Fatal("not found")
	}
	if m.Kind != MarkerRecap || m.StartMs != 10_000 || m.EndMs != 65_000 {
		t.Fatalf("got %+v", m)
	}
}

func TestAnnouncements(t *testing.T) {
	for _, s := range []string{"Précédemment dans Tulsa King", "PRÉCÉDEMMENT DANS\nLOST", "<i>Précédemment dans Lost</i>", "Précédemment...", "{\\an8}Précédemment sur Dexter :", "Previously on Lost", "Previously...", "Dans les épisodes précédents", "Anteriormente en Lost", "Zuvor bei Lost", "Nella puntata precedente"} {
		if !announcesRecap(s) {
			t.Errorf("%q not taken for an announcement", s)
		}
	}
	for _, s := range []string{"Vous l'avez dit précédemment.", "Précédemment, on se disait tout.", "Previously, I was a cop.", "Je l'ai vu précédemment dans ce bar.", "Précédemment dans cette maison, " + "il y avait des gens que tu aurais aimé connaître et qui ne sont plus là."} {
		if announcesRecap(s) {
			t.Errorf("%q taken for an announcement", s)
		}
	}
}

func TestNoRecapWithoutAClearOne(t *testing.T) {
	if _, ok := findRecap(timed(10, "Bonjour.", 12, "Comment ça va ?", 30, "Bien.")); ok {
		t.Error("found without an announcement")
	}
	if _, ok := findRecap(nil); ok {
		t.Error("found in nothing")
	}
	if _, ok := findRecap(timed(200, "Précédemment dans Lost", 202, "Oui.", 400, "Fin.")); ok {
		t.Error("an announcement this late is a line of the story")
	}
	if _, ok := findRecap(timed(10, "Précédemment dans Lost", 30, "Bonjour.")); ok {
		t.Error("an announcement alone is no recap")
	}
	// Words running on past the end of what was read: where the recap stops is not known.
	if _, ok := findRecap(timed(10, "Précédemment dans Lost", 14, "A", 18, "B", 22, "C", 26, "D", 30, "E")); ok {
		t.Error("no end seen")
	}
	// Dialogue that never pauses: the end would be a guess, and would swallow the story.
	var long []any
	for s := 10; s < 300; s += 4 {
		long = append(long, s, "Encore une réplique.")
	}
	long = append(long, 14, "Précédemment dans Lost", 400, "Fin.")
	cues := timed(long...)
	cues[1].Text = "Précédemment dans Lost"
	if _, ok := findRecap(cues[: len(cues)-2 : len(cues)-2]); ok {
		t.Error("too long")
	}
}

func TestRecapStopsBeforeTheOpening(t *testing.T) {
	r := Marker{MarkerRecap, 10_000, 65_000}
	if got, ok := recapBefore(r, Marker{MarkerIntro, 100_000, 160_000}, true); !ok || got.EndMs != 65_000 {
		t.Errorf("untouched: %+v %v", got, ok)
	}
	if got, ok := recapBefore(r, Marker{MarkerIntro, 50_000, 110_000}, true); !ok || got.EndMs != 50_000 {
		t.Errorf("cut: %+v %v", got, ok)
	}
	if _, ok := recapBefore(r, Marker{MarkerIntro, 20_000, 80_000}, true); ok {
		t.Error("nothing left is no recap")
	}
	if got, ok := recapBefore(r, Marker{}, false); !ok || got != r {
		t.Errorf("no opening: %+v %v", got, ok)
	}
}

func TestMarkLibraryAddsTheRecapToWhatItCompares(t *testing.T) {
	season := id.New()
	withSubs, without := id.New(), id.New()
	opening := noise(1, 60)
	store := &fakeMarkers{saved: map[id.ID][]Marker{}, eps: []MarkerEpisode{
		{SeasonID: season, FileID: withSubs, RelPath: "e2", AudioIndex: 1, SubtitleIndex: 3, DurationMs: int64(40 * time.Minute / time.Millisecond)},
		{SeasonID: season, FileID: without, RelPath: "e3", AudioIndex: 1, SubtitleIndex: -1, DurationMs: int64(40 * time.Minute / time.Millisecond)},
	}}
	fp := func(_ context.Context, _, rel string, _ int, from, _ time.Duration) ([]uint32, error) {
		if from == 0 {
			return joined(noise(seedOf(rel), 120), opening, noise(9, 30)), nil
		}
		return noise(seedOf(rel)+100, 60), nil
	}
	read := 0
	cues := func(_ context.Context, _, rel string, stream int, length time.Duration) ([]Cue, error) {
		read++
		if rel != "e2" || stream != 3 || length != recapRead {
			t.Errorf("read %s stream %d for %v", rel, stream, length)
		}
		return measuredRecap(), nil
	}
	if _, err := MarkLibrary(context.Background(), store, fp, cues, id.New(), noLog(), nil); err != nil {
		t.Fatal(err)
	}
	if read != 1 {
		t.Errorf("read %d files", read)
	}
	var recap *Marker
	for _, m := range store.saved[withSubs] {
		if m.Kind == MarkerRecap {
			recap = &m
		}
	}
	if recap == nil || recap.StartMs != 10_000 {
		t.Fatalf("saved %+v", store.saved[withSubs])
	}
	for _, m := range store.saved[without] {
		if m.Kind == MarkerRecap {
			t.Errorf("recap on a file without subtitles: %+v", m)
		}
	}
}

func seedOf(s string) uint64 {
	var n uint64
	for _, c := range s {
		n = n*31 + uint64(c)
	}
	return n
}
