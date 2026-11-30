package mediaanalysis

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"protoflix/server/internal/platform/id"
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
	At         time.Time
}

// Store persists analyses.
type Store interface {
	// ToAnalyse lists up to limit present files of a source analysed by an
	// older parser than version.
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
	Changed    int `json:"changed"` // modified during analysis: picked up again by the next scan
}

// batch bounds memory and the time between two progress reports.
const batch = 50

// AnalyseSource analyses every pending file of the source rooted at root,
// batch by batch, until none is left or ctx ends. A file the engine cannot
// read is recorded as unreadable (not retried until it changes), so one bad
// file never blocks the others. progress, if set, gets the count so far.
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
			an, err := a.prober.Probe(ctx, r, f.RelPath)
			switch {
			case ctx.Err() != nil:
				return c, ctx.Err()
			case errors.Is(err, ErrEngineMissing):
				return c, err
			case err != nil:
				// Unreadable, timed out, or vanished: recorded, not retried
				// until the scanner sees new content.
				res.Unreadable = err.Error()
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
			case res.Unreadable != "":
				c.Unreadable++
				a.log.InfoContext(ctx, "media file unreadable", slog.String("file", id.Encode(id.File, f.FileID)), slog.String("reason", res.Unreadable))
			default:
				c.Analysed++
			}
			if progress != nil {
				progress(c.Analysed + c.Unreadable + c.Changed)
			}
		}
		if fresh == 0 {
			return c, nil
		}
	}
}
