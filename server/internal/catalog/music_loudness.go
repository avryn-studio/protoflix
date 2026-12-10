package catalog

import (
	"context"
	"errors"
	"math"
	"time"

	"protoflix/server/internal/platform/id"
)

// The loudness of music without ReplayGain tags (ADR 0057, lot 4): the server
// measures it in the background (EBU R128) and serves a gain from it, as if
// the file carried the tags. ReplayGain 2.0 aims at -18 LUFS.
const loudnessTarget = -18.0

// LoudnessCandidate is a present music file without ReplayGain tags, not yet
// measured as it is now.
type LoudnessCandidate struct {
	FileID, AlbumID id.ID
	Root, RelPath   string
	Size, MTime     int64
}

// LoudnessMeasure is what a measure gave: a loudness (nil for silence), or
// why the file could not be read.
type LoudnessMeasure struct {
	LUFS, PeakDB *float64
	Failure      string
}

// LoudnessStore keeps the measures.
type LoudnessStore interface {
	// LoudnessToMeasure lists up to limit candidates, albums together.
	LoudnessToMeasure(ctx context.Context, limit int) ([]LoudnessCandidate, error)
	// SaveLoudness stores a measure; false when the file changed meanwhile
	// (nothing is stored).
	SaveLoudness(ctx context.Context, c LoudnessCandidate, m LoudnessMeasure, at time.Time) (bool, error)
	// RefreshAlbumLoudness sets the album's loudness on its measured tracks
	// once all its present tracks are measured.
	RefreshAlbumLoudness(ctx context.Context, albumID id.ID) error
}

// LoudnessPass measures music files, a pass at a time.
type LoudnessPass struct {
	Store LoudnessStore
	// Measure reads a file's loudness; an error whose cause is the file is
	// stored as a failure (not retried until the file changes).
	Measure func(ctx context.Context, root, rel string) (LoudnessMeasure, error)
	// Unreadable tells a failure of the file from one of the machine (no
	// engine, cancelled): only the former is stored.
	Unreadable func(error) bool
	// Busy: someone is watching or listening; the pass waits.
	Busy func(ctx context.Context) bool
	Now  func() time.Time
}

// LoudnessResult counts one pass.
type LoudnessResult struct {
	Measured int  `json:"measured"`
	Failed   int  `json:"failed"`
	Changed  int  `json:"changed"`
	Left     bool `json:"left"` // stopped by its budget with files still to measure
}

// loudnessBatch: candidates read at a time.
const loudnessBatch = 20

// Run measures until nothing is left, the budget is spent, or ctx ends. It
// waits while Busy, and that time does not count in the budget.
func (p LoudnessPass) Run(ctx context.Context, budget time.Duration, progress func(float64)) (LoudnessResult, error) {
	var r LoudnessResult
	now := p.Now
	if now == nil {
		now = time.Now
	}
	spent, seen := time.Duration(0), map[id.ID]bool{}
	for {
		list, err := p.Store.LoudnessToMeasure(ctx, loudnessBatch)
		if err != nil {
			return r, err
		}
		fresh, albums := 0, map[id.ID]bool{}
		for _, c := range list {
			if seen[c.FileID] {
				continue
			}
			seen[c.FileID] = true
			fresh++
			if spent >= budget {
				r.Left = true
				return r, p.refresh(ctx, albums)
			}
			if err := p.wait(ctx); err != nil {
				return r, err
			}
			start := time.Now()
			m, err := p.Measure(ctx, c.Root, c.RelPath)
			spent += time.Since(start)
			switch {
			case ctx.Err() != nil:
				return r, ctx.Err()
			case err != nil && (p.Unreadable == nil || !p.Unreadable(err)):
				return r, err
			case err != nil:
				m = LoudnessMeasure{Failure: err.Error()}
			}
			ok, err := p.Store.SaveLoudness(ctx, c, m, now())
			if err != nil {
				return r, err
			}
			switch {
			case !ok:
				r.Changed++
			case m.Failure != "":
				r.Failed++
			default:
				r.Measured++
			}
			albums[c.AlbumID] = true
			if progress != nil {
				progress(math.Min(1, float64(spent)/float64(budget)))
			}
		}
		if err := p.refresh(ctx, albums); err != nil {
			return r, err
		}
		if fresh == 0 {
			return r, nil
		}
	}
}

func (p LoudnessPass) refresh(ctx context.Context, albums map[id.ID]bool) error {
	for a := range albums {
		if err := p.Store.RefreshAlbumLoudness(ctx, a); err != nil {
			return err
		}
	}
	return nil
}

// wait returns once nobody is watching or listening.
func (p LoudnessPass) wait(ctx context.Context) error {
	for p.Busy != nil && p.Busy(ctx) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
	return ctx.Err()
}

// ErrNoLoudnessEngine: no FFmpeg to measure with.
var ErrNoLoudnessEngine = errors.New("catalog: no engine to measure loudness")

// MeasuredGain turns measured loudness into the gain served (nil when there
// is none), as ReplayGain 2.0 would tag it.
func MeasuredGain(lufs, albumLUFS *float64) *ReplayGain {
	g := ReplayGain{TrackDB: gainOf(lufs), AlbumDB: gainOf(albumLUFS)}
	if g.TrackDB == nil && g.AlbumDB == nil {
		return nil
	}
	return &g
}

func gainOf(lufs *float64) *float64 {
	if lufs == nil {
		return nil
	}
	g := loudnessTarget - *lufs
	if g < -40 || g > 40 {
		return nil
	}
	g = math.Round(g*100) / 100
	return &g
}

// AlbumLoudness is the loudness of tracks played one after the other: their
// energy averaged by duration (seconds), as ReplayGain's album gain.
func AlbumLoudness(lufs, seconds []float64) (float64, bool) {
	var energy, total float64
	for i, l := range lufs {
		w := 1.0
		if i < len(seconds) && seconds[i] > 0 {
			w = seconds[i]
		}
		energy += w * math.Pow(10, l/10)
		total += w
	}
	if total == 0 {
		return 0, false
	}
	return math.Round(10*math.Log10(energy/total)*100) / 100, true
}
