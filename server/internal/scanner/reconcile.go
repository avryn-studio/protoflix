package scanner

import (
	"bytes"
	"time"

	"protoflix/server/internal/platform/id"
)

// Presence of a file (media_files.presence).
type Presence string

// Presences.
const (
	Present  Presence = "present"
	Settling Presence = "settling" // new or changing: waiting until stable
	Missing  Presence = "missing"  // not seen while the source was online
	Deleted  Presence = "deleted"  // missing, confirmed over time and scans
)

// Known is a file already recorded for the source.
type Known struct {
	ID            id.ID
	RelPath       string
	Size          int64
	MTime         time.Time
	Fingerprint   []byte // nil until computed
	Presence      Presence
	PresenceSince time.Time
	MissedScans   int
}

// Seen is a file found on disk by this scan.
type Seen struct {
	RelPath string
	Size    int64
	MTime   time.Time
}

// OpKind is a change to apply.
type OpKind int

// Operations.
const (
	OpInsert      OpKind = iota // new file
	OpUpdate                    // same row seen again: unchanged→present, changed, settled
	OpMove                      // a missing row reappears at another path (rename/move)
	OpMarkMissing               // not seen this scan
	OpMarkDeleted               // missing confirmed
)

// Op is one change, applied in batches by the store.
type Op struct {
	Kind           OpKind
	ID             id.ID
	RelPath        string
	Size           int64
	MTime          time.Time
	Fingerprint    []byte
	Presence       Presence
	ContentChanged bool // the file must be analysed again
}

// Rules tunes reconciliation.
type Rules struct {
	// Settle: a file modified less than this long ago is still being
	// written (copy, download): it is recorded as settling, not analysed.
	Settle time.Duration
	// A missing file becomes deleted only after DeleteAfterScans full scans
	// AND DeleteAfter time. Both, so neither a burst of scans nor a long
	// outage alone deletes anything.
	DeleteAfterScans int
	DeleteAfter      time.Duration
	// MassMissingRatio: if more than this share of known files (and at
	// least MassMissingMin) vanish at once, the scan is aborted: it looks
	// like an unmounted sub-share, not a real deletion.
	MassMissingRatio float64
	MassMissingMin   int
}

// DefaultRules are deliberately conservative (PRODUCT.md: the library is sacred).
var DefaultRules = Rules{
	Settle:           2 * time.Minute,
	DeleteAfterScans: 2,
	DeleteAfter:      72 * time.Hour,
	MassMissingRatio: 0.5,
	MassMissingMin:   10,
}

// Counters summarise a scan.
type Counters struct {
	Seen, New, Changed, Moved, Missing, Deleted, Settling int
}

// Abort reasons.
const (
	AbortEmptyRoot  = "empty_root"         // the root lists nothing but files were known: unmounted?
	AbortMassVanish = "mass_disappearance" // too many files vanished at once
)

// Fingerprinter computes a file's quick fingerprint (I/O, injected).
type Fingerprinter func(relPath string, size int64) ([]byte, error)

// Plan compares what is on disk with what is known and returns the
// changes. full reports a full scan (only full scans confirm deletions).
// force skips the empty-root and mass-disappearance safeguards (explicit
// admin action: the files were really removed). Even then nothing is
// deleted at once: files go missing, and are deleted only after the usual
// scans and delay; they keep their identity if the share comes back.
// When it returns an abort reason, ops must not be applied.
func Plan(known []Known, seen []Seen, now time.Time, full, force bool, r Rules, fp Fingerprinter) (ops []Op, c Counters, abort string) {
	byPath := make(map[string]*Known, len(known))
	livePresent := 0
	for i := range known {
		k := &known[i]
		byPath[k.RelPath] = k
		if k.Presence == Present || k.Presence == Settling {
			livePresent++
		}
	}
	c.Seen = len(seen)
	if !force && len(seen) == 0 && livePresent > 0 {
		return nil, c, AbortEmptyRoot
	}

	seenPaths := make(map[string]bool, len(seen))
	var fresh []Seen // paths not known: new files or moved ones
	for _, s := range seen {
		seenPaths[s.RelPath] = true
		k, ok := byPath[s.RelPath]
		if !ok {
			fresh = append(fresh, s)
			continue
		}
		changed := s.Size != k.Size || !s.MTime.Equal(k.MTime)
		settling := now.Sub(s.MTime) < r.Settle && (changed || !s.MTime.After(now) || !stayedStill(k, now, r))
		switch {
		case settling:
			c.Settling++
			if k.Presence != Settling || changed {
				ops = append(ops, Op{Kind: OpUpdate, ID: k.ID, RelPath: s.RelPath, Size: s.Size, MTime: s.MTime, Presence: Settling, ContentChanged: changed})
			}
		case changed || k.Presence == Settling || k.Fingerprint == nil:
			f, _ := fp(s.RelPath, s.Size) // a read error leaves no fingerprint; retried next scan
			if changed {
				c.Changed++
			}
			ops = append(ops, Op{Kind: OpUpdate, ID: k.ID, RelPath: s.RelPath, Size: s.Size, MTime: s.MTime, Fingerprint: f,
				Presence: Present, ContentChanged: changed || k.Presence == Settling})
		case k.Presence == Missing:
			ops = append(ops, Op{Kind: OpUpdate, ID: k.ID, RelPath: s.RelPath, Size: s.Size, MTime: s.MTime, Fingerprint: k.Fingerprint, Presence: Present})
		}
	}

	// Known files not seen at their path: candidates for a move, else missing.
	var vanished []*Known
	for i := range known {
		k := &known[i]
		if !seenPaths[k.RelPath] {
			vanished = append(vanished, k)
		}
	}
	// Moves: a fresh file with the same size and fingerprint as exactly one
	// vanished file is that file at its new path (identity kept).
	bySize := map[int64][]*Known{}
	for _, k := range vanished {
		if k.Fingerprint != nil {
			bySize[k.Size] = append(bySize[k.Size], k)
		}
	}
	moved := map[id.ID]bool{}
	for _, s := range fresh {
		settling := now.Sub(s.MTime) < r.Settle
		// A date in the future says nothing of when the file was written: it
		// may be a known file that moved.
		if settling && (!s.MTime.After(now) || len(bySize[s.Size]) == 0) {
			c.Settling++
			ops = append(ops, Op{Kind: OpInsert, ID: id.New(), RelPath: s.RelPath, Size: s.Size, MTime: s.MTime, Presence: Settling})
			continue
		}
		f, err := fp(s.RelPath, s.Size)
		if err == nil {
			var match *Known
			n := 0
			for _, k := range bySize[s.Size] {
				if !moved[k.ID] && bytes.Equal(k.Fingerprint, f) {
					match, n = k, n+1
				}
			}
			if n == 1 {
				moved[match.ID] = true
				c.Moved++
				ops = append(ops, Op{Kind: OpMove, ID: match.ID, RelPath: s.RelPath, Size: s.Size, MTime: s.MTime, Fingerprint: f, Presence: Present})
				continue
			}
			// n > 1: ambiguous (identical copies): never guess; treat as new.
		} else {
			f = nil
		}
		if settling {
			c.Settling++
			ops = append(ops, Op{Kind: OpInsert, ID: id.New(), RelPath: s.RelPath, Size: s.Size, MTime: s.MTime, Presence: Settling})
			continue
		}
		c.New++
		ops = append(ops, Op{Kind: OpInsert, ID: id.New(), RelPath: s.RelPath, Size: s.Size, MTime: s.MTime, Fingerprint: f, Presence: Present, ContentChanged: true})
	}

	newlyMissing := 0
	for _, k := range vanished {
		if moved[k.ID] {
			continue
		}
		switch k.Presence {
		case Present, Settling:
			newlyMissing++
			c.Missing++
			ops = append(ops, Op{Kind: OpMarkMissing, ID: k.ID})
		case Missing:
			c.Missing++
			if full && k.MissedScans+1 >= r.DeleteAfterScans && now.Sub(k.PresenceSince) >= r.DeleteAfter {
				c.Deleted++
				ops = append(ops, Op{Kind: OpMarkDeleted, ID: k.ID})
			} else if full {
				ops = append(ops, Op{Kind: OpMarkMissing, ID: k.ID}) // counts one more missed full scan
			}
		}
	}
	if !force && newlyMissing >= r.MassMissingMin && float64(newlyMissing) > r.MassMissingRatio*float64(livePresent) {
		return nil, c, AbortMassVanish
	}
	return ops, c, ""
}

// stayedStill reports whether a file dated in the future (a camera or a NAS
// with a wrong clock) is whole: its age says nothing, so the same size and date
// for Settle do.
func stayedStill(k *Known, now time.Time, r Rules) bool {
	switch k.Presence {
	case Present:
		return true
	case Settling:
		return now.Sub(k.PresenceSince) >= r.Settle
	}
	return k.Fingerprint != nil // missing, and whole before
}
