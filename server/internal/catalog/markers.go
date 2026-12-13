package catalog

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"math/bits"
	"slices"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/yield"
)

// Marker kinds.
const (
	MarkerIntro   = "intro"
	MarkerCredits = "credits"
)

// Marker is a part of a file a viewer may want to skip.
type Marker struct {
	Kind    string `json:"kind"`
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
}

// MarkerEpisode is an episode's file, for comparison with its season.
type MarkerEpisode struct {
	SeasonID, FileID id.ID
	Root, RelPath    string
	AudioIndex       int
	SubtitleIndex    int // a full text track; -1: none
	DurationMs       int64
	Size, MTime      int64
	Checked          bool
}

// MarkerStore keeps what comparisons found.
type MarkerStore interface {
	// MarkerEpisodes lists the analysed, reachable episode files of a library, by season.
	MarkerEpisodes(ctx context.Context, libraryID id.ID) ([]MarkerEpisode, error)
	// SaveMarkers replaces what is known of these files and marks them checked.
	SaveMarkers(ctx context.Context, files []MarkerEpisode, markers map[id.ID][]Marker, now time.Time) error
}

// Fingerprinter gives the audio fingerprint of a part of a file, a value every
// FingerprintStep.
type Fingerprinter func(ctx context.Context, root, rel string, audio int, from, length time.Duration) ([]uint32, error)

// FingerprintStep is the time one value of a Chromaprint fingerprint stands for.
const FingerprintStep = 4096 * time.Second / 3 / 11025

// What a marker can be. The same part of the first quarter of two episodes is an
// opening; of their end, credits. Shorter is a coincidence: a logo, a jingle.
const (
	minMarker        = 15 * time.Second
	maxIntro         = 2 * time.Minute
	maxCredits       = 450 * time.Second
	maxIntroSearch   = 10 * time.Minute
	minMarkedFile    = 5 * time.Minute
	maxBitDifference = 6
	maxMatchGap      = 3500 * time.Millisecond
	candidateShifts  = 16
	// Credits that stop this close to the end run to it.
	creditsEndSnap = 20 * time.Second
	// How many following episodes each is compared with: one may have no opening.
	markerNeighbours = 2
)

// CommonRun is a part found in two fingerprints.
type CommonRun struct {
	StartA, StartB, Length int
}

// FindCommon finds the longest part two fingerprints share. Exact values give the
// likely offsets, which a tolerant comparison then follows: the same sound encoded
// twice never gives quite the same values.
func FindCommon(a, b []uint32) (CommonRun, bool) {
	positions := make(map[uint32][]int32, len(b))
	for j, v := range b {
		if p := positions[v]; len(p) < 8 {
			positions[v] = append(p, int32(j))
		}
	}
	votes := map[int32]int32{}
	for i, v := range a {
		for _, j := range positions[v] {
			votes[j-int32(i)]++
		}
	}
	shifts := make([]int32, 0, len(votes))
	for s := range votes {
		shifts = append(shifts, s)
	}
	slices.SortFunc(shifts, func(x, y int32) int { return cmp.Or(cmp.Compare(votes[y], votes[x]), cmp.Compare(x, y)) })
	if len(shifts) > candidateShifts {
		shifts = shifts[:candidateShifts]
	}
	maxGap := int(maxMatchGap / FingerprintStep)
	var best CommonRun
	for _, s := range shifts {
		shift := int(s)
		start, last := -1, -1
		closeRun := func() {
			if start >= 0 && last-start+1 > best.Length && varied(a[start:last+1]) {
				best = CommonRun{StartA: start, StartB: start + shift, Length: last - start + 1}
			}
		}
		for i := max(0, -shift); i < len(a) && i+shift < len(b); i++ {
			if bits.OnesCount32(a[i]^b[i+shift]) > maxBitDifference {
				continue
			}
			if start >= 0 && i-last > maxGap {
				closeRun()
				start = -1
			}
			if start < 0 {
				start = i
			}
			last = i
		}
		closeRun()
	}
	return best, best.Length > 0
}

// varied tells sound from silence or a hum: those give nearly the same value all
// along, in every episode, and are not the same part of anything.
func varied(run []uint32) bool {
	distinct := make(map[uint32]struct{}, len(run))
	for _, v := range run {
		distinct[v] = struct{}{}
	}
	return len(distinct)*4 >= len(run)
}

// fingerprintDelay: a value says what sounded this long after its place, as a
// fingerprint needs a little sound before its first value (measured: 1.05 to 1.16 s).
const fingerprintDelay = 1100 * time.Millisecond

func stepsToMs(n int) int64 {
	return (time.Duration(n)*FingerprintStep + fingerprintDelay).Milliseconds()
}

type markerPrint struct {
	ep     MarkerEpisode
	intro  []uint32
	end    []uint32
	endAt  time.Duration
	cues   []Cue
	failed bool
}

// detectMarkers compares the episodes of one season, in order.
func detectMarkers(prints []markerPrint) map[id.ID][]Marker {
	intro, credits := map[id.ID]Marker{}, map[id.ID]Marker{}
	keep := func(m map[id.ID]Marker, f id.ID, v Marker) {
		if old, ok := m[f]; !ok || v.EndMs-v.StartMs > old.EndMs-old.StartMs {
			m[f] = v
		}
	}
	for i := range prints {
		for k := i + 1; k < len(prints) && k <= i+markerNeighbours; k++ {
			a, b := &prints[i], &prints[k]
			if a.failed || b.failed {
				continue
			}
			if r, ok := FindCommon(a.intro, b.intro); ok {
				if d := time.Duration(r.Length) * FingerprintStep; d >= minMarker && d <= maxIntro {
					keep(intro, a.ep.FileID, Marker{MarkerIntro, stepsToMs(r.StartA), stepsToMs(r.StartA + r.Length)})
					keep(intro, b.ep.FileID, Marker{MarkerIntro, stepsToMs(r.StartB), stepsToMs(r.StartB + r.Length)})
				}
			}
			if r, ok := FindCommon(a.end, b.end); ok {
				if d := time.Duration(r.Length) * FingerprintStep; d >= minMarker && d <= maxCredits {
					keep(credits, a.ep.FileID, creditsOf(a, r.StartA, r.Length))
					keep(credits, b.ep.FileID, creditsOf(b, r.StartB, r.Length))
				}
			}
		}
	}
	out := map[id.ID][]Marker{}
	for i := range prints {
		if m, ok := findRecap(prints[i].cues); ok {
			f := prints[i].ep.FileID
			opening, hasOpening := intro[f]
			if m, ok = recapBefore(m, opening, hasOpening); ok {
				out[f] = append(out[f], m)
			}
		}
	}
	for f, m := range intro {
		out[f] = append(out[f], m)
	}
	for f, m := range credits {
		out[f] = append(out[f], m)
	}
	return out
}

func creditsOf(p *markerPrint, start, length int) Marker {
	from := p.endAt.Milliseconds() + stepsToMs(start)
	to := p.endAt.Milliseconds() + stepsToMs(start+length)
	if p.ep.DurationMs-to <= creditsEndSnap.Milliseconds() {
		to = p.ep.DurationMs
	}
	return Marker{MarkerCredits, from, max(to, from+1)}
}

// MarkLibrary compares the seasons with a file not checked yet: a new episode
// asks its whole season again, since it may bring what the others lacked.
func MarkLibrary(ctx context.Context, store MarkerStore, fp Fingerprinter, cues CueReader, libraryID id.ID, log *slog.Logger, progress func(float64)) (int, error) {
	eps, err := store.MarkerEpisodes(ctx, libraryID)
	if err != nil {
		return 0, err
	}
	seasons := map[id.ID][]MarkerEpisode{}
	var order []id.ID
	for _, e := range eps {
		if _, ok := seasons[e.SeasonID]; !ok {
			order = append(order, e.SeasonID)
		}
		seasons[e.SeasonID] = append(seasons[e.SeasonID], e)
	}
	found := 0
	for n, sid := range order {
		list := seasons[sid]
		if !slices.ContainsFunc(list, func(e MarkerEpisode) bool { return !e.Checked }) {
			continue
		}
		prints := make([]markerPrint, 0, len(list))
		for _, e := range list {
			if err := ctx.Err(); err != nil {
				return found, err
			}
			if err := yield.Wait(ctx, 0); err != nil { // someone is watching and needs the machine
				return found, err
			}
			p, err := printOf(ctx, fp, cues, e)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return found, err
				}
				log.WarnContext(ctx, "markers: file not compared", slog.String("file_id", id.Encode(id.File, e.FileID)), slog.Any("error", err))
				p.failed = true
			}
			prints = append(prints, p)
		}
		markers := detectMarkers(prints)
		for _, m := range markers {
			found += len(m)
		}
		if err := store.SaveMarkers(ctx, list, markers, time.Now().UTC()); err != nil {
			return found, err
		}
		if progress != nil {
			progress(float64(n+1) / float64(len(order)))
		}
	}
	return found, nil
}

func printOf(ctx context.Context, fp Fingerprinter, cues CueReader, e MarkerEpisode) (markerPrint, error) {
	p := markerPrint{ep: e}
	dur := time.Duration(e.DurationMs) * time.Millisecond
	if dur < minMarkedFile || e.AudioIndex < 0 {
		p.failed = true // nothing to compare: not an error, and not asked again
		return p, nil
	}
	var err error
	if p.intro, err = fp(ctx, e.Root, e.RelPath, e.AudioIndex, 0, min(dur/4, maxIntroSearch)); err != nil {
		return p, err
	}
	length := min(dur/4, maxCredits)
	p.endAt = dur - length
	if p.end, err = fp(ctx, e.Root, e.RelPath, e.AudioIndex, p.endAt, length); err != nil {
		return p, err
	}
	if cues != nil && e.SubtitleIndex >= 0 {
		// Subtitles that cannot be read cost the recap, not the openings found by sound.
		p.cues, err = cues(ctx, e.Root, e.RelPath, e.SubtitleIndex, recapRead)
		if err != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return p, err
		}
	}
	return p, nil
}
