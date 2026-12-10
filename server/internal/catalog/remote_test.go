package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
)

// wire carries a worker's calls as JSON, both ways, into an exchange.
func wire(answer func(ctx context.Context, j jobs.Job, op string, body json.RawMessage) (json.RawMessage, error)) func(ctx context.Context, job id.ID, op string, in, out any) error {
	return func(ctx context.Context, job id.ID, op string, in, out any) error {
		body, err := json.Marshal(in)
		if err != nil {
			return err
		}
		res, err := answer(ctx, jobs.Job{ID: job}, op, body)
		if err != nil || out == nil {
			return err
		}
		return json.Unmarshal(res, out)
	}
}

type loudStore struct {
	mu       sync.Mutex
	todo     []LoudnessCandidate
	saved    map[id.ID]LoudnessMeasure
	albums   []id.ID
	savedFor map[id.ID]LoudnessCandidate
}

func (s *loudStore) LoudnessToMeasure(_ context.Context, limit int) ([]LoudnessCandidate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []LoudnessCandidate
	for _, c := range s.todo {
		if _, done := s.saved[c.FileID]; !done && len(out) < limit {
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *loudStore) SaveLoudness(_ context.Context, c LoudnessCandidate, m LoudnessMeasure, _ time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved[c.FileID], s.savedFor[c.FileID] = m, c
	return true, nil
}

func (s *loudStore) RefreshAlbumLoudness(_ context.Context, a id.ID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.albums = append(s.albums, a)
	return nil
}

func f64(v float64) *float64 { return &v }

// A worker measures tracks through its own folder; the coordinator stores each
// measure for the file it handed out and sets the album's (ADR 0020, step 3c).
func TestRemoteLoudnessIsStoredOnTheCoordinator(t *testing.T) {
	album := id.New()
	good := LoudnessCandidate{FileID: id.New(), AlbumID: album, Root: "/srv/music", RelPath: "a.flac", Size: 1, MTime: 2}
	bad := LoudnessCandidate{FileID: id.New(), AlbumID: album, Root: "/srv/music", RelPath: "b.flac", Size: 3, MTime: 4}
	store := &loudStore{todo: []LoudnessCandidate{good, bad}, saved: map[id.ID]LoudnessMeasure{}, savedFor: map[id.ID]LoudnessCandidate{}}
	ex := &LoudnessExchange{Store: store}
	var read []string
	measure := func(_ context.Context, root, rel string) (LoudnessMeasure, error) {
		read = append(read, root+"/"+rel)
		if rel == "b.flac" {
			return LoudnessMeasure{}, errUnreadableTrack
		}
		return LoudnessMeasure{LUFS: f64(-14.2), PeakDB: f64(-0.3)}, nil
	}
	h := RemoteLoudnessHandler(measure, func(err error) bool { return errors.Is(err, errUnreadableTrack) },
		func(r string) (string, bool) { return "/mnt/music", r == "/srv/music" }, wire(ex.Call), time.Minute)
	raw, err := h(context.Background(), jobs.Lease{JobID: id.New()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var r LoudnessResult
	_ = json.Unmarshal(raw, &r)
	if r.Measured != 1 || r.Failed != 1 {
		t.Fatalf("result %+v", r)
	}
	if len(read) != 2 || read[0] != "/mnt/music/a.flac" {
		t.Fatalf("read %v", read)
	}
	if m := store.saved[good.FileID]; m.LUFS == nil || *m.LUFS != -14.2 || store.savedFor[good.FileID] != good {
		t.Fatalf("saved %+v for %+v", m, store.savedFor[good.FileID])
	}
	if store.saved[bad.FileID].Failure == "" {
		t.Fatal("the unreadable track is not noted")
	}
	if len(store.albums) == 0 || store.albums[0] != album {
		t.Fatalf("albums refreshed %v", store.albums)
	}
}

var errUnreadableTrack = errors.New("unreadable")

// Only files handed out, only measures a meter can give, only their albums.
func TestRemoteLoudnessRefusesWhatWasNotGiven(t *testing.T) {
	given := LoudnessCandidate{FileID: id.New(), AlbumID: id.New(), Root: "/srv/music", RelPath: "a.flac"}
	store := &loudStore{todo: []LoudnessCandidate{given}, saved: map[id.ID]LoudnessMeasure{}, savedFor: map[id.ID]LoudnessCandidate{}}
	ex := &LoudnessExchange{Store: store}
	ctx, job := context.Background(), jobs.Job{ID: id.New()}
	call := func(op string, v any) error {
		b, _ := json.Marshal(v)
		_, err := ex.Call(ctx, job, op, b)
		return err
	}
	if err := call("next", limitRequest{Limit: 5}); err != nil {
		t.Fatal(err)
	}
	var je *jobs.JobError
	for name, c := range map[string]struct {
		op   string
		v    any
		code string
	}{
		"another file":  {"save", loudnessSave{FileID: id.New(), LUFS: f64(-20)}, "not_issued"},
		"another album": {"refresh", albumRef{AlbumID: id.New()}, "not_issued"},
		"loud as a jet": {"save", loudnessSave{FileID: given.FileID, LUFS: f64(400)}, "bad_call"},
		"unknown":       {"drop", struct{}{}, "bad_call"},
	} {
		if err := call(c.op, c.v); !errors.As(err, &je) || je.Code != c.code {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(store.saved) != 0 {
		t.Fatalf("saved %v", store.saved)
	}
}

type markStore struct {
	eps     []MarkerEpisode
	saved   [][]MarkerEpisode
	markers map[id.ID][]Marker
}

func (s *markStore) MarkerEpisodes(context.Context, id.ID) ([]MarkerEpisode, error) {
	return s.eps, nil
}

func (s *markStore) SaveMarkers(_ context.Context, files []MarkerEpisode, m map[id.ID][]Marker, _ time.Time) error {
	s.saved = append(s.saved, files)
	for k, v := range m {
		s.markers[k] = v
	}
	return nil
}

// A worker compares a season's episodes through its own folder; the
// coordinator keeps the markers of the files it handed out.
func TestRemoteMarkersAreKeptOnTheCoordinator(t *testing.T) {
	season := id.New()
	var eps []MarkerEpisode
	for _, rel := range []string{"e1.mkv", "e2.mkv", "e3.mkv"} {
		eps = append(eps, MarkerEpisode{SeasonID: season, FileID: id.New(), Root: "/srv/series", RelPath: rel, AudioIndex: 1, SubtitleIndex: -1,
			DurationMs: 40 * 60_000})
	}
	store := &markStore{eps: eps, markers: map[id.ID][]Marker{}}
	ex := &MarkerExchange{Store: store}
	lib := id.New()
	// Episodes that sound alike: the comparison finds something to keep.
	var roots []string
	fp := func(_ context.Context, root, rel string, _ int, from, length time.Duration) ([]uint32, error) {
		roots = append(roots, root)
		n := int(length / FingerprintStep)
		out := make([]uint32, n)
		for i := range out {
			out[i] = uint32(len(rel))*7919 + uint32(i)*104729 + uint32(from/time.Second)
		}
		if from == 0 {
			start := int(60 * time.Second / FingerprintStep)
			for i := 0; i < int(50*time.Second/FingerprintStep) && start+i < n; i++ {
				out[start+i] = uint32(i)*2654435761 ^ 0x9e3779b9
			}
		}
		return out, nil
	}
	h := RemoteMarkersHandler(fp, nil, func(r string) (string, bool) { return "/mnt/series", r == "/srv/series" },
		wire(func(ctx context.Context, j jobs.Job, op string, body json.RawMessage) (json.RawMessage, error) {
			return ex.Call(ctx, j, lib, op, body)
		}), slog.New(slog.DiscardHandler))
	payload, _ := json.Marshal(MarkersJob{LibraryID: id.Encode(id.Library, lib)})
	raw, err := h(context.Background(), jobs.Lease{JobID: id.New(), Payload: payload}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var r struct{ Markers int }
	_ = json.Unmarshal(raw, &r)
	if len(store.saved) != 1 || len(store.saved[0]) != 3 {
		t.Fatalf("saved %v", store.saved)
	}
	for _, root := range roots {
		if root != "/mnt/series" {
			t.Fatalf("read through %s", root)
		}
	}
	// What the comparison finds is markers.go's business; here, that it is kept.
	if r.Markers == 0 {
		t.Fatal("nothing found")
	}
	for _, e := range eps {
		if len(store.markers[e.FileID]) == 0 {
			t.Fatalf("markers %d: %v", r.Markers, store.markers)
		}
	}
}

// Markers only for files handed out, of a known kind, inside the file.
func TestRemoteMarkersRefuseWhatDoesNotFit(t *testing.T) {
	ep := MarkerEpisode{SeasonID: id.New(), FileID: id.New(), Root: "/srv/series", RelPath: "e1.mkv", DurationMs: 60_000}
	store := &markStore{eps: []MarkerEpisode{ep}, markers: map[id.ID][]Marker{}}
	ex := &MarkerExchange{Store: store}
	ctx, job, lib := context.Background(), jobs.Job{ID: id.New()}, id.New()
	if _, err := ex.Call(ctx, job, lib, "episodes", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	key := id.Encode(id.File, ep.FileID)
	var je *jobs.JobError
	for name, c := range map[string]struct {
		req  markersSave
		code string
	}{
		"another file":   {markersSave{Files: []id.ID{id.New()}}, "not_issued"},
		"marker astray":  {markersSave{Files: []id.ID{ep.FileID}, Markers: map[string][]Marker{id.Encode(id.File, id.New()): {{MarkerIntro, 0, 10}}}}, "not_issued"},
		"unknown kind":   {markersSave{Files: []id.ID{ep.FileID}, Markers: map[string][]Marker{key: {{"advert", 0, 10}}}}, "bad_call"},
		"past the end":   {markersSave{Files: []id.ID{ep.FileID}, Markers: map[string][]Marker{key: {{MarkerCredits, 50_000, 900_000}}}}, "bad_call"},
		"backwards":      {markersSave{Files: []id.ID{ep.FileID}, Markers: map[string][]Marker{key: {{MarkerIntro, 9_000, 1_000}}}}, "bad_call"},
		"no file at all": {markersSave{}, "bad_call"},
	} {
		b, _ := json.Marshal(c.req)
		if _, err := ex.Call(ctx, job, lib, "save", b); !errors.As(err, &je) || je.Code != c.code {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(store.saved) != 0 {
		t.Fatalf("saved %v", store.saved)
	}
	b, _ := json.Marshal(markersSave{Files: []id.ID{ep.FileID}, Markers: map[string][]Marker{key: {{MarkerIntro, 1_000, 30_000}}}})
	if _, err := ex.Call(ctx, job, lib, "save", b); err != nil || len(store.markers[ep.FileID]) != 1 {
		t.Fatalf("a fitting marker: %v %v", err, store.markers)
	}
}
