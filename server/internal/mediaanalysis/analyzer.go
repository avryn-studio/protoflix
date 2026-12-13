package mediaanalysis

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/yield"
	"protoflix/server/internal/storage"
)

// Pending is a file waiting for analysis, as the store saw it. Size and
// MTime let the store discard a result if the file changed meanwhile.
type Pending struct {
	FileID  id.ID
	RelPath string
	Size    int64
	MTime   int64 // as stored (Unix ms)
}

// Result is what gets stored for one file: an analysis, or the reason the
// file could not be read.
type Result struct {
	File       Pending
	Analysis   Analysis // zero when Unreadable
	Unreadable string   // non-empty: the engine's message
	// Temporary: Unreadable comes from the disk or the machine (read error,
	// timeout), not from the content. The store has it tried again later, a
	// few times, and keeps what it knew of the file meanwhile.
	Temporary bool `json:",omitempty"`
	At        time.Time
}

// Store persists analyses.
type Store interface {
	// ToAnalyse lists up to limit present files of a source analysed by an
	// older parser than version, but those waiting to be tried again.
	ToAnalyse(ctx context.Context, sourceID id.ID, version, limit int) ([]Pending, error)
	// Save stores a result and marks the file analysed, in one transaction.
	// It reports false (and stores nothing) when the file changed since
	// ToAnalyse.
	Save(ctx context.Context, r Result) (bool, error)
}

// Analyzer analyses the pending files of a source.
type Analyzer struct {
	store  Store
	prober Prober
	log    *slog.Logger
	now    func() time.Time
}

// Options configure an Analyzer.
type Options struct {
	Logger *slog.Logger
	Now    func() time.Time
}

// NewAnalyzer returns an analyzer. prober may be nil (no engine): every run
// then fails with ErrEngineMissing.
func NewAnalyzer(store Store, prober Prober, o Options) *Analyzer {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Analyzer{store: store, prober: prober, log: o.Logger, now: o.Now}
}

// Counters of one run.
type Counters struct {
	Analysed   int `json:"analysed"`
	Unreadable int `json:"unreadable"`
	Changed    int `json:"changed"`             // modified during analysis: picked up again by the next scan
	Postponed  int `json:"postponed,omitempty"` // not readable for now: tried again later
}

// batch bounds memory and the time between two progress reports.
const batch = 50

// analyseEvery: the most one file waits for what is being watched.
const analyseEvery = 10 * time.Second

// AnalyseSource analyses every pending file of the source rooted at root,
// batch by batch, until none is left or ctx ends. A file the engine cannot
// read is recorded as unreadable (not retried until it changes), so one bad
// file never blocks the others. One that cannot be read for now is postponed;
// if the source itself went away, the run stops there (ErrSourceGone) and what
// is left stays to analyse. progress, if set, gets the count so far.
func (a *Analyzer) AnalyseSource(ctx context.Context, sourceID id.ID, root string, progress func(done int)) (Counters, error) {
	var c Counters
	if a.prober == nil {
		return c, ErrEngineMissing
	}
	r, err := storage.OpenRoot(root)
	if err != nil {
		return c, fmt.Errorf("mediaanalysis: open source: %w", err)
	}
	defer r.Close()

	seen := map[id.ID]bool{} // a file whose save was refused must not loop
	for {
		files, err := a.store.ToAnalyse(ctx, sourceID, ParserVersion, batch)
		if err != nil {
			return c, err
		}
		fresh := 0
		for _, f := range files {
			if seen[f.FileID] {
				continue
			}
			seen[f.FileID] = true
			fresh++
			res := Result{File: f}
			// Someone is watching and needs the machine: one file at a time, far
			// apart, so that what just arrived still shows up.
			if err := yield.Wait(ctx, analyseEvery); err != nil {
				return c, err
			}
			an, err := a.prober.Probe(ctx, r, f.RelPath)
			switch {
			case ctx.Err() != nil:
				return c, ctx.Err()
			case errors.Is(err, ErrEngineMissing):
				return c, err
			case err != nil:
				// Unreadable: recorded, not retried until the scanner sees new
				// content. But a disk that fails says nothing of the file.
				res.Unreadable = err.Error()
				if res.Temporary = !errors.Is(err, ErrUnreadable) || !readable(r, f.RelPath); res.Temporary {
					if s := storage.Probe(root); s.State != storage.Online || s.Sampled == 0 {
						return c, fmt.Errorf("%w: %v", ErrSourceGone, err)
					}
				}
			default:
				res.Analysis = an
			}
			res.At = a.now()
			ok, err := a.store.Save(ctx, res)
			if err != nil {
				return c, err
			}
			switch {
			case !ok:
				c.Changed++
			case res.Temporary:
				c.Postponed++
				a.log.WarnContext(ctx, "media file not readable for now", slog.String("file", id.Encode(id.File, f.FileID)), slog.String("reason", res.Unreadable))
			case res.Unreadable != "":
				c.Unreadable++
				a.log.InfoContext(ctx, "media file unreadable", slog.String("file", id.Encode(id.File, f.FileID)), slog.String("reason", res.Unreadable))
			default:
				c.Analysed++
			}
			if progress != nil {
				progress(c.Analysed + c.Unreadable + c.Changed + c.Postponed)
			}
		}
		if fresh == 0 {
			return c, nil
		}
	}
}

// readable reports whether the start and the end of a file can be read: a file
// the engine refused on a disk that answers is a bad file, not a bad disk.
func readable(r *storage.Root, rel string) bool {
	f, err := r.Open(rel)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false
	}
	buf := make([]byte, 64<<10)
	for _, at := range []int64{0, max(st.Size()-int64(len(buf)), 0)} {
		if _, err := f.ReadAt(buf, at); err != nil && !errors.Is(err, io.EOF) {
			return false
		}
	}
	return true
}
