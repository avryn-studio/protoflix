package catalog

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

// noise is a fingerprint nothing else shares.
func noise(seed uint64, seconds float64) []uint32 {
	r := rand.New(rand.NewPCG(seed, seed+1))
	out := make([]uint32, int(time.Duration(seconds*float64(time.Second))/FingerprintStep))
	for i := range out {
		out[i] = r.Uint32()
	}
	return out
}

// blurred is the same sound encoded again: a few bits differ.
func blurred(in []uint32, seed uint64) []uint32 {
	r := rand.New(rand.NewPCG(seed, 9))
	out := make([]uint32, len(in))
	for i, v := range in {
		// Most values keep a bit or two of difference, some stay exact.
		if r.IntN(3) > 0 {
			v ^= 1 << r.IntN(32)
		}
		out[i] = v
	}
	return out
}

func joined(parts ...[]uint32) []uint32 {
	var out []uint32
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestFindCommonFollowsTheSameSoundAtAnotherPlace(t *testing.T) {
	opening := noise(1, 60)
	a := joined(noise(2, 30), opening, noise(3, 100))
	b := joined(noise(4, 5), blurred(opening, 5), noise(6, 90))
	r, ok := FindCommon(a, b)
	if !ok {
		t.Fatal("not found")
	}
	steps := func(s float64) int { return int(time.Duration(s*float64(time.Second)) / FingerprintStep) }
	if d := r.StartA - steps(30); d < -2 || d > 2 {
		t.Errorf("start in a: %d", r.StartA)
	}
	if d := r.StartB - steps(5); d < -2 || d > 2 {
		t.Errorf("start in b: %d", r.StartB)
	}
	if d := r.Length - len(opening); d < -4 || d > 4 {
		t.Errorf("length: %d, want %d", r.Length, len(opening))
	}
	// Nothing in common: at most a chance value or two.
	if r, _ := FindCommon(noise(7, 60), noise(8, 60)); time.Duration(r.Length)*FingerprintStep >= minMarker {
		t.Errorf("found in noise: %+v", r)
	}
	// Silence is in every episode, and is not a shared part.
	silence := make([]uint32, 2000)
	if r, ok := FindCommon(joined(noise(12, 5), silence), joined(silence, noise(13, 5))); ok && time.Duration(r.Length)*FingerprintStep >= minMarker {
		t.Errorf("found in silence: %+v", r)
	}
	if _, ok := FindCommon(nil, noise(8, 5)); ok {
		t.Error("found in nothing")
	}
}

func noLog() *slog.Logger { return slog.New(slog.DiscardHandler) }

type fakeMarkers struct {
	eps   []MarkerEpisode
	saved map[id.ID][]Marker
	saves int
}

func (f *fakeMarkers) MarkerEpisodes(context.Context, id.ID) ([]MarkerEpisode, error) {
	return f.eps, nil
}

func (f *fakeMarkers) SaveMarkers(_ context.Context, files []MarkerEpisode, m map[id.ID][]Marker, _ time.Time) error {
	f.saves++
	for _, e := range files {
		f.saved[e.FileID] = m[e.FileID]
	}
	return nil
}

func TestASeasonFindsItsOpeningAndCredits(t *testing.T) {
	season := id.New()
	opening, credits := noise(10, 45), noise(11, 60)
	type content struct{ head, tail []uint32 }
	files := map[string]content{}
	store := &fakeMarkers{saved: map[id.ID][]Marker{}}
	add := func(name string, seed uint64, c content) MarkerEpisode {
		files[name] = c
		e := MarkerEpisode{SeasonID: season, FileID: id.New(), RelPath: name, AudioIndex: 1, DurationMs: 40 * 60 * 1000}
		store.eps = append(store.eps, e)
		return e
	}
	head := func(seed uint64, before float64) []uint32 {
		return joined(noise(seed, before), blurred(opening, seed+100), noise(seed+1, 400))
	}
	tail := func(seed uint64) []uint32 {
		return joined(noise(seed+2, 450-60), blurred(credits, seed+200))
	}
	e1 := add("e1", 20, content{head(20, 10), tail(20)})
	e2 := add("e2", 30, content{head(30, 90), tail(30)})
	// No opening in this one, and shorter credits are nothing like the others'.
	e3 := add("e3", 40, content{noise(40, 600), noise(41, 450)})
	e4 := add("e4", 50, content{head(50, 0), tail(50)})
	fp := func(_ context.Context, _, rel string, audio int, from, length time.Duration) ([]uint32, error) {
		if audio != 1 {
			t.Errorf("audio: %d", audio)
		}
		if from == 0 {
			if length != maxIntroSearch {
				t.Errorf("searched %v for the opening", length)
			}
			return files[rel].head, nil
		}
		return files[rel].tail, nil
	}
	if _, err := MarkLibrary(context.Background(), store, fp, nil, id.New(), noLog(), nil); err != nil {
		t.Fatal(err)
	}
	near := func(got, want int64) bool { return got-want < 1500 && want-got < 1500 }
	of := func(e MarkerEpisode, kind string) *Marker {
		for _, m := range store.saved[e.FileID] {
			if m.Kind == kind {
				return &m
			}
		}
		return nil
	}
	for _, c := range []struct {
		e     MarkerEpisode
		start int64
	}{{e1, 10000}, {e2, 90000}, {e4, 0}} {
		m := of(c.e, MarkerIntro)
		if m == nil || !near(m.StartMs, c.start) || !near(m.EndMs, c.start+45000) {
			t.Errorf("intro of %s: %+v", c.e.RelPath, m)
		}
		cr := of(c.e, MarkerCredits)
		// The film ends with them: they run to the end of the file.
		if cr == nil || !near(cr.StartMs, 40*60*1000-60000) || cr.EndMs != 40*60*1000 {
			t.Errorf("credits of %s: %+v", c.e.RelPath, cr)
		}
	}
	if len(store.saved[e3.FileID]) != 0 {
		t.Errorf("markers in an episode without any: %+v", store.saved[e3.FileID])
	}
	if store.saves != 1 {
		t.Errorf("saves: %d", store.saves)
	}
}

func TestOnlySeasonsWithSomethingNewAreAsked(t *testing.T) {
	store := &fakeMarkers{saved: map[id.ID][]Marker{}}
	done, fresh := id.New(), id.New()
	long := int64(40 * 60 * 1000)
	store.eps = []MarkerEpisode{
		{SeasonID: done, FileID: id.New(), RelPath: "old1", AudioIndex: 0, DurationMs: long, Checked: true},
		{SeasonID: done, FileID: id.New(), RelPath: "old2", AudioIndex: 0, DurationMs: long, Checked: true},
		{SeasonID: fresh, FileID: id.New(), RelPath: "known", AudioIndex: 0, DurationMs: long, Checked: true},
		{SeasonID: fresh, FileID: id.New(), RelPath: "new", AudioIndex: 0, DurationMs: long},
		{SeasonID: fresh, FileID: id.New(), RelPath: "short", AudioIndex: 0, DurationMs: 60000},
		{SeasonID: fresh, FileID: id.New(), RelPath: "silent", AudioIndex: -1, DurationMs: long},
		{SeasonID: fresh, FileID: id.New(), RelPath: "broken", AudioIndex: 0, DurationMs: long},
	}
	asked := map[string]int{}
	fp := func(_ context.Context, _, rel string, _ int, _, _ time.Duration) ([]uint32, error) {
		asked[rel]++
		if rel == "broken" {
			return nil, errors.New("cannot read")
		}
		return noise(1, 5), nil
	}
	if _, err := MarkLibrary(context.Background(), store, fp, nil, id.New(), noLog(), nil); err != nil {
		t.Fatal(err)
	}
	if asked["old1"] != 0 || asked["old2"] != 0 {
		t.Errorf("checked season asked again: %v", asked)
	}
	if asked["known"] != 2 || asked["new"] != 2 || asked["short"] != 0 || asked["silent"] != 0 {
		t.Errorf("asked: %v", asked)
	}
	// A cancelled job leaves nothing marked as checked.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	store.saves = 0
	if _, err := MarkLibrary(ctx, store, fp, nil, id.New(), noLog(), nil); !errors.Is(err, context.Canceled) || store.saves != 0 {
		t.Errorf("cancelled: %v, saves %d", err, store.saves)
	}
}
