package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
)

// Loudness and markers on a remote worker (ADR 0020, V2 step 3c). The worker
// runs the same LoudnessPass and MarkLibrary, over stores made of calls to the
// coordinator; the coordinator answers through an exchange that writes into
// the real store, and only for files it handed to that job.

// Job types run remotely.
const (
	JobLoudness = "music.loudness"
	JobMarkers  = "media.markers"
)

// RemoteCall asks the coordinator op about the job the worker holds.
type RemoteCall func(ctx context.Context, op string, in, out any) error

// ErrNotHanded is a report on a file the job was not given.
var ErrNotHanded = errors.New("catalog: this file was not handed to this job")

// notHanded is retried, not failed: a coordinator restarted meanwhile forgot
// what it handed out, and the next attempt asks again.
func notHanded() error { return jobs.Retryable("not_issued", ErrNotHanded) }

func badCall(err error) error { return jobs.Permanent("bad_call", err) }

// ---- Loudness

// LoudnessExchange answers a worker measuring loudness, on the coordinator.
type LoudnessExchange struct {
	Store LoudnessStore
	Busy  func(ctx context.Context) bool // someone watching: the worker waits too
	Now   func() time.Time

	files  jobs.Handed[id.ID, LoudnessCandidate]
	albums jobs.Handed[id.ID, bool]
}

type loudnessSave struct {
	FileID  id.ID    `json:"file_id"`
	LUFS    *float64 `json:"lufs"`
	PeakDB  *float64 `json:"peak_db"`
	Failure string   `json:"failure"`
}

type albumRef struct {
	AlbumID id.ID `json:"album_id"`
}

type limitRequest struct {
	Limit int `json:"limit"`
}

// finite in [lo, hi], or nil.
func within(v *float64, lo, hi float64) bool {
	return v == nil || (!math.IsNaN(*v) && *v >= lo && *v <= hi)
}

// Call answers op for job j.
func (e *LoudnessExchange) Call(ctx context.Context, j jobs.Job, op string, body json.RawMessage) (json.RawMessage, error) {
	switch op {
	case "next":
		var req limitRequest
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, badCall(err)
		}
		list, err := e.Store.LoudnessToMeasure(ctx, min(max(req.Limit, 1), 200))
		if err != nil {
			return nil, err
		}
		for _, c := range list {
			e.files.Give(j.ID, c.FileID, c)
			e.albums.Give(j.ID, c.AlbumID, true)
		}
		if list == nil {
			list = []LoudnessCandidate{}
		}
		return json.Marshal(list)
	case "save":
		var req loudnessSave
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, badCall(err)
		}
		c, ok := e.files.Take(j.ID, req.FileID)
		if !ok {
			return nil, notHanded()
		}
		// Measures a loudness meter can give, nothing else.
		if !within(req.LUFS, -120, 10) || !within(req.PeakDB, -200, 30) {
			return nil, badCall(fmt.Errorf("measure out of range"))
		}
		m := LoudnessMeasure{LUFS: req.LUFS, PeakDB: req.PeakDB, Failure: truncate(req.Failure, 500)}
		now := time.Now
		if e.Now != nil {
			now = e.Now
		}
		saved, err := e.Store.SaveLoudness(ctx, c, m, now())
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]bool{"saved": saved})
	case "refresh":
		var req albumRef
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, badCall(err)
		}
		if _, ok := e.albums.Get(j.ID, req.AlbumID); !ok {
			return nil, notHanded()
		}
		return json.RawMessage("null"), e.Store.RefreshAlbumLoudness(ctx, req.AlbumID)
	case "busy":
		busy := e.Busy != nil && e.Busy(ctx)
		return json.Marshal(map[string]bool{"busy": busy})
	}
	return nil, badCall(fmt.Errorf("unknown call %q", op))
}

// Forget drops what a job was handed, once it ended.
func (e *LoudnessExchange) Forget(job id.ID) {
	e.files.Forget(job)
	e.albums.Forget(job)
}

// RemoteLoudnessStore is a worker's LoudnessStore.
type RemoteLoudnessStore struct{ Call RemoteCall }

// LoudnessToMeasure implements LoudnessStore.
func (s RemoteLoudnessStore) LoudnessToMeasure(ctx context.Context, limit int) ([]LoudnessCandidate, error) {
	var out []LoudnessCandidate
	return out, s.Call(ctx, "next", limitRequest{Limit: limit}, &out)
}

// SaveLoudness implements LoudnessStore; the coordinator keeps its own time.
func (s RemoteLoudnessStore) SaveLoudness(ctx context.Context, c LoudnessCandidate, m LoudnessMeasure, _ time.Time) (bool, error) {
	var out struct {
		Saved bool `json:"saved"`
	}
	err := s.Call(ctx, "save", loudnessSave{FileID: c.FileID, LUFS: m.LUFS, PeakDB: m.PeakDB, Failure: m.Failure}, &out)
	return out.Saved, err
}

// RefreshAlbumLoudness implements LoudnessStore.
func (s RemoteLoudnessStore) RefreshAlbumLoudness(ctx context.Context, albumID id.ID) error {
	return s.Call(ctx, "refresh", albumRef{AlbumID: albumID}, nil)
}

// RemoteLoudnessHandler measures on a worker. mapRoot turns the coordinator's
// folder into this machine's; budget bounds a pass, as on the coordinator.
func RemoteLoudnessHandler(measure func(ctx context.Context, root, rel string) (LoudnessMeasure, error), unreadable func(error) bool,
	mapRoot func(string) (string, bool), call func(ctx context.Context, job id.ID, op string, in, out any) error, budget time.Duration) jobs.Handler {
	return func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
		ask := func(ctx context.Context, op string, in, out any) error { return call(ctx, l.JobID, op, in, out) }
		pass := LoudnessPass{Store: RemoteLoudnessStore{Call: ask}, Unreadable: unreadable,
			Measure: func(ctx context.Context, root, rel string) (LoudnessMeasure, error) {
				local, ok := mapRoot(root)
				if !ok {
					return LoudnessMeasure{}, jobs.Retryable("source_not_here", fmt.Errorf("no local folder for %s", root))
				}
				return measure(ctx, local, rel)
			},
			Busy: func(ctx context.Context) bool {
				var out struct {
					Busy bool `json:"busy"`
				}
				return ask(ctx, "busy", struct{}{}, &out) == nil && out.Busy
			},
		}
		r, err := pass.Run(ctx, budget, p)
		if err != nil {
			return nil, err
		}
		return json.Marshal(r)
	}
}

// ---- Markers

// MarkersJob is what a worker is given to compare a library's episodes.
type MarkersJob struct {
	LibraryID string `json:"library_id"`
}

// MarkerExchange answers a worker comparing episodes, on the coordinator.
type MarkerExchange struct {
	Store MarkerStore
	Now   func() time.Time

	files jobs.Handed[id.ID, MarkerEpisode]
}

type markersSave struct {
	Files   []id.ID             `json:"files"`
	Markers map[string][]Marker `json:"markers"` // by encoded file id
}

// maxMarkersPerFile: an opening, a recap, credits; a few more never hurt.
const maxMarkersPerFile = 8

// Call answers op for job j, on library lib.
func (e *MarkerExchange) Call(ctx context.Context, j jobs.Job, lib id.ID, op string, body json.RawMessage) (json.RawMessage, error) {
	switch op {
	case "episodes":
		eps, err := e.Store.MarkerEpisodes(ctx, lib)
		if err != nil {
			return nil, err
		}
		for _, ep := range eps {
			e.files.Give(j.ID, ep.FileID, ep)
		}
		if eps == nil {
			eps = []MarkerEpisode{}
		}
		return json.Marshal(eps)
	case "save":
		var req markersSave
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, badCall(err)
		}
		if len(req.Files) == 0 {
			return nil, badCall(errors.New("no file"))
		}
		eps := make([]MarkerEpisode, 0, len(req.Files))
		byFile := map[string]MarkerEpisode{}
		for _, f := range req.Files {
			ep, ok := e.files.Get(j.ID, f)
			if !ok {
				return nil, notHanded()
			}
			eps = append(eps, ep)
			byFile[id.Encode(id.File, f)] = ep
		}
		markers := make(map[id.ID][]Marker, len(req.Markers))
		for key, list := range req.Markers {
			ep, ok := byFile[key]
			if !ok {
				return nil, notHanded()
			}
			if len(list) > maxMarkersPerFile {
				return nil, badCall(fmt.Errorf("%d markers for one file", len(list)))
			}
			for _, m := range list {
				switch {
				case m.Kind != MarkerIntro && m.Kind != MarkerCredits && m.Kind != MarkerRecap:
					return nil, badCall(fmt.Errorf("marker kind %q", m.Kind))
				case m.StartMs < 0 || m.EndMs <= m.StartMs || m.EndMs > ep.DurationMs+recapMargin.Milliseconds():
					return nil, badCall(fmt.Errorf("marker %d-%d ms outside a %d ms file", m.StartMs, m.EndMs, ep.DurationMs))
				}
			}
			markers[ep.FileID] = list
		}
		now := time.Now
		if e.Now != nil {
			now = e.Now
		}
		if err := e.Store.SaveMarkers(ctx, eps, markers, now().UTC()); err != nil {
			return nil, err
		}
		for _, f := range req.Files {
			e.files.Take(j.ID, f)
		}
		return json.RawMessage("null"), nil
	}
	return nil, badCall(fmt.Errorf("unknown call %q", op))
}

// Forget drops what a job was handed, once it ended.
func (e *MarkerExchange) Forget(job id.ID) { e.files.Forget(job) }

// RemoteMarkerStore is a worker's MarkerStore.
type RemoteMarkerStore struct{ Call RemoteCall }

// MarkerEpisodes implements MarkerStore; the coordinator knows the library.
func (s RemoteMarkerStore) MarkerEpisodes(ctx context.Context, _ id.ID) ([]MarkerEpisode, error) {
	var out []MarkerEpisode
	return out, s.Call(ctx, "episodes", struct{}{}, &out)
}

// SaveMarkers implements MarkerStore.
func (s RemoteMarkerStore) SaveMarkers(ctx context.Context, files []MarkerEpisode, markers map[id.ID][]Marker, _ time.Time) error {
	req := markersSave{Files: make([]id.ID, len(files)), Markers: make(map[string][]Marker, len(markers))}
	for i, f := range files {
		req.Files[i] = f.FileID
	}
	for f, m := range markers {
		req.Markers[id.Encode(id.File, f)] = m
	}
	return s.Call(ctx, "save", req, nil)
}

// RemoteMarkersHandler compares episodes on a worker.
func RemoteMarkersHandler(fp Fingerprinter, cues CueReader, mapRoot func(string) (string, bool),
	call func(ctx context.Context, job id.ID, op string, in, out any) error, log *slog.Logger) jobs.Handler {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
		var in MarkersJob
		if err := json.Unmarshal(l.Payload, &in); err != nil {
			return nil, jobs.Permanent("bad_payload", err)
		}
		lid, err := id.Decode(id.Library, in.LibraryID)
		if err != nil {
			return nil, jobs.Permanent("bad_payload", err)
		}
		local := func(root string) (string, error) {
			if r, ok := mapRoot(root); ok {
				return r, nil
			}
			return "", jobs.Retryable("source_not_here", fmt.Errorf("no local folder for %s", root))
		}
		mfp := func(ctx context.Context, root, rel string, audio int, from, length time.Duration) ([]uint32, error) {
			r, err := local(root)
			if err != nil {
				return nil, err
			}
			return fp(ctx, r, rel, audio, from, length)
		}
		var mcues CueReader
		if cues != nil {
			mcues = func(ctx context.Context, root, rel string, stream int, length time.Duration) ([]Cue, error) {
				r, err := local(root)
				if err != nil {
					return nil, err
				}
				return cues(ctx, r, rel, stream, length)
			}
		}
		store := RemoteMarkerStore{Call: func(ctx context.Context, op string, in, out any) error { return call(ctx, l.JobID, op, in, out) }}
		found, err := MarkLibrary(ctx, store, mfp, mcues, lid, log, func(f float64) {
			if p != nil {
				p(f)
			}
		})
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]int{"markers": found})
	}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
