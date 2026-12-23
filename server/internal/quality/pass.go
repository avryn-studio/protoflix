package quality

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"protoflix/server/internal/platform/id"
)

const (
	// PassBudget bounds one pass: the hourly job gives the disk back.
	PassBudget = 20 * time.Minute
	perPass    = 5000

	// The end of the file: how far from it one looks, and how much may be
	// missing. On sound files the last packet is within 1.1 s of it.
	tailSpan = 20 * time.Second
	tailGap  = 5 * time.Second
	// Excerpts decoded.
	excerptSpan = 3 * time.Second
	// Soundtracks compared: three windows, at 8 kHz, up to 5 s apart.
	soundRate   = 8000
	soundSpan   = 40 * time.Second
	soundLeast  = 15 * time.Second
	soundReach  = 5.0
	soundClear  = 20.0 // two languages of the same film: 40 to 260; nothing in common: under 11
	soundAgree  = 20 * time.Millisecond
	soundLate   = 120 * time.Millisecond // what is seen on lips
	soundOthers = 4                      // tracks compared with the first
	// 4K pictures: how many are looked at, how many must tell something.
	pictures      = 6
	leastPictures = 4
	// pictureSpan: in a shorter video, the pictures may all come from one shot,
	// and a soft one says nothing of the rest (seen on a real 4K excerpt).
	pictureSpan = 10 * time.Minute
	// realDetail: no 1080p picture made larger goes past 3.3 dB (ADR 0072).
	realDetail = 3.5
)

var excerptsAt = []float64{0.15, 0.5, 0.8}

// errGone: the disk is not there. Never the file's fault.
var errGone = errors.New("quality: the source is not reachable")

// PassResult sums up a pass.
type PassResult struct {
	Facts     int `json:"facts"`   // files whose labels were checked
	Samples   int `json:"samples"` // files whose excerpts were read
	Found     int `json:"found"`
	Skipped   int `json:"skipped,omitempty"` // changed or gone meanwhile
	Left      int `json:"left,omitempty"`
	Duplicate int `json:"duplicates"`
}

// RunPass checks what is new or changed, until nothing is left or the budget is
// spent. What it looked at is saved file by file: stopped, it goes on from there.
func (s *Service) RunPass(ctx context.Context, budget time.Duration, progress func(float64)) (PassResult, error) {
	var r PassResult
	if !s.On() {
		return r, nil
	}
	s.mu.Lock()
	s.pass = passState{running: true, started: s.now()}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.pass = passState{}
		s.mu.Unlock()
		s.o.Publish()
	}()
	for s.On() {
		list, err := s.o.Store.FactsDue(ctx, FactsVersion, 500)
		if err != nil {
			return r, err
		}
		if len(list) == 0 {
			break
		}
		for _, f := range list {
			found := facts(f)
			if err := s.o.Store.SaveFacts(ctx, f, found, FactsVersion, s.now()); err != nil {
				return r, err
			}
			r.Facts++
			r.Found += len(found)
		}
	}
	if err := s.findDuplicates(ctx, &r); err != nil {
		return r, err
	}
	s.o.Publish()
	if s.o.Inspector == nil {
		return r, nil
	}
	return r, s.samples(ctx, budget, progress, &r)
}

func (s *Service) findDuplicates(ctx context.Context, r *PassResult) error {
	copies, err := s.o.Store.Copies(ctx)
	if err != nil {
		return err
	}
	found := duplicates(copies)
	r.Duplicate = len(found)
	return s.o.Store.SaveDuplicates(ctx, found, s.now())
}

func (s *Service) samples(ctx context.Context, budget time.Duration, progress func(float64), r *PassResult) error {
	list, err := s.o.Store.SamplesDue(ctx, SamplesVersion, perPass)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(budget)
	gone := map[string]bool{}
	for i, f := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !s.On() || time.Now().After(deadline) {
			r.Left = len(list) - i
			return nil
		}
		if gone[f.Root] {
			r.Skipped++
			continue
		}
		s.mu.Lock()
		s.pass.file = f.RelPath
		s.mu.Unlock()
		found, err := s.sample(ctx, f)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, errGone):
			gone[f.Root] = true
			r.Skipped++
			continue
		case errors.Is(err, errChanged):
			r.Skipped++
			continue
		case err != nil:
			return err
		}
		if !s.On() {
			return nil // switched off meanwhile, its memory perhaps erased
		}
		kinds := sampleKinds
		if f.ReadSame { // read whole: that says more than excerpts
			kinds = slices.DeleteFunc(slices.Clone(kinds), func(k Kind) bool { return k == Damaged })
		}
		if err := s.o.Store.SaveSamples(ctx, f, kinds, found, SamplesVersion, s.now()); err != nil {
			return err
		}
		r.Samples++
		r.Found += len(found)
		if len(found) > 0 {
			s.o.Publish()
		}
		if progress != nil {
			progress(float64(i+1) / float64(len(list)))
		}
	}
	return nil
}

// errChanged: the file is not the one the analysis knows; the scanner will say.
var errChanged = errors.New("quality: the file changed")

// still makes sure that the disk is there and the file the one that was
// analysed, before blaming it for anything.
func still(f File) error {
	root, err := os.OpenRoot(f.Root)
	if err != nil {
		return errGone
	}
	defer root.Close()
	fi, err := root.Stat(filepath.FromSlash(f.RelPath))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errChanged
	case err != nil:
		return errGone
	case fi.Size() != f.Size || fi.ModTime().UnixMilli() != f.MTimeMs:
		return errChanged
	}
	return nil
}

// sample looks at excerpts of a file. An engine that cannot tell finds nothing:
// only what was seen is reported.
func (s *Service) sample(ctx context.Context, f File) ([]Finding, error) {
	if err := still(f); err != nil {
		return nil, err
	}
	var found []Finding
	there := f // what the file really holds: past its end, nothing more to say
	for _, look := range []func(context.Context, File) (*Finding, error){s.ending, s.excerpts, s.definition} {
		v, err := look(ctx, there)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil && s.o.Broken(err) {
			return nil, err // this machine, not the file: nothing was looked at
		}
		if err != nil {
			s.o.Logger.DebugContext(ctx, "quality: excerpt", slog.Any("error", err))
		}
		if v == nil {
			continue
		}
		found = append(found, *v)
		if v.Kind == Truncated {
			there.Duration = 0
			if v.Evidence.EndMs != nil {
				there.Duration = time.Duration(*v.Evidence.EndMs) * time.Millisecond
			}
		}
	}
	shifted, err := s.soundtracks(ctx, there)
	if err != nil {
		return nil, err
	}
	found = append(found, shifted...)
	// A disk that went away during the reading looks like a damaged file.
	if err := still(f); err != nil {
		return nil, err
	}
	for i := range found {
		found[i].FileID, found[i].Signature = f.ID, f.Signature()
	}
	return found, nil
}

// played lists the pictures and sounds of a file; every track with subtitles.
func played(f File, subtitles bool) []int {
	var out []int
	for _, s := range f.Streams {
		if s.Kind == "video" || s.Kind == "audio" || subtitles && s.Kind == "subtitle" {
			out = append(out, s.Index)
		}
	}
	return out
}

// ending checks that the file goes as far as it says. The announced duration is
// the longest track's: one that gets there is enough.
func (s *Service) ending(ctx context.Context, f File) (*Finding, error) {
	if f.Duration < 2*tailSpan {
		return nil, nil
	}
	t, err := s.o.Inspector.Tail(ctx, f, played(f, true), f.Duration-tailSpan)
	if err != nil {
		return nil, err
	}
	return cut(f, t.Ends, t.Heard), nil
}

func cut(f File, ends map[int]time.Duration, h Heard) *Finding {
	e := Evidence{DeclaredMs: f.Duration.Milliseconds(), Message: h.First, Errors: h.Errors}
	last := time.Duration(-1)
	for _, v := range ends {
		last = max(last, v)
	}
	if f.Duration-last < tailGap {
		return nil
	}
	if last >= 0 {
		ms := last.Milliseconds()
		e.EndMs = &ms
	}
	certainty := Certain
	if last < 0 && h.Errors == 0 {
		certainty = Suspected // silence is not a proof: the engine may have read nothing
	}
	return &Finding{Kind: Truncated, Certainty: certainty, Evidence: e}
}

// excerpts decodes three moments of the file.
func (s *Service) excerpts(ctx context.Context, f File) (*Finding, error) {
	if f.ReadSame || f.Duration <= 0 {
		return nil, nil
	}
	e := Evidence{}
	for _, at := range excerptsAt {
		from := time.Duration(at * float64(f.Duration))
		d, err := s.o.Inspector.Decode(ctx, f, played(f, false), from, excerptSpan, nil)
		if err != nil {
			return nil, err
		}
		e.Checked++
		if d.Errors > 0 {
			e.Bad++
			e.Errors += d.Errors
			e.AtMs = append(e.AtMs, from.Milliseconds())
			if e.Message == "" {
				e.Message = d.First
			}
		}
	}
	if e.Bad == 0 {
		return nil, nil
	}
	return &Finding{Kind: Damaged, Certainty: Suspected, Evidence: e}, nil
}

// definition looks for 4K detail in a 4K file. HDR is left out: too many real
// ones are made from a 2K master (ADR 0072).
func (s *Service) definition(ctx context.Context, f File) (*Finding, error) {
	i := slices.IndexFunc(f.Streams, func(v Stream) bool { return v.Kind == "video" })
	if i < 0 || f.Personal || f.Duration < pictureSpan {
		return nil, nil
	}
	v := f.Streams[i]
	if class(v.Width, v.Height) != 4 || v.HDR || v.Interlaced {
		return nil, nil
	}
	e := Evidence{Width: v.Width, Height: v.Height}
	for n := range pictures {
		at := time.Duration((0.1 + 0.8*float64(n)/(pictures-1)) * float64(f.Duration))
		p, err := s.o.Inspector.KeyPicture(ctx, f, v.Index, v.Width, v.Height, at)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			continue
		}
		c, ok := fineDetail(p, v.Width, v.Height)
		if !ok {
			continue
		}
		if c >= realDetail {
			return nil, nil // one picture with 4K detail is enough
		}
		e.Checked++
		e.Contrast = append(e.Contrast, math.Round(c*10)/10)
		e.AtMs = append(e.AtMs, at.Milliseconds())
	}
	if e.Checked < leastPictures {
		return nil, nil
	}
	return &Finding{Kind: Definition, Certainty: Suspected, Evidence: e}, nil
}

// soundtracks compares the first soundtrack with the others. Two languages of a
// film share their music and effects: a shift between them shows.
func (s *Service) soundtracks(ctx context.Context, f File) ([]Finding, error) {
	audio := slices.DeleteFunc(ofKind(f.Streams, "audio"), func(a Stream) bool { return isAside(a.Title) })
	span := min(soundSpan, f.Duration/5)
	if len(audio) < 2 || span < soundLeast {
		return nil, nil
	}
	var out []Finding
	for _, other := range audio[1:min(len(audio), 1+soundOthers)] {
		var lags []time.Duration
		for _, at := range []float64{0.2, 0.5, 0.8} {
			from := min(time.Duration(at*float64(f.Duration)), f.Duration-span)
			x, y, err := s.o.Inspector.TwoSoundtracks(ctx, f, audio[0].Index, other.Index, soundRate, from, span)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil && s.o.Broken(err) {
				return nil, err
			}
			if err != nil || len(x) < 10*soundRate {
				continue
			}
			if l, clear := lag(x, y, soundRate, soundReach); clear >= soundClear {
				lags = append(lags, time.Duration(l*float64(time.Second)))
			}
		}
		by, ok := agreed(lags)
		if !ok || by.Abs() < soundLate {
			continue
		}
		e := Evidence{Track: trackRef(f, other.Index), Other: trackRef(f, audio[0].Index), Checked: 3}
		for _, l := range lags {
			e.OffsetMs = append(e.OffsetMs, l.Milliseconds())
		}
		out = append(out, Finding{Kind: AudioOffset, Subject: "track:" + strconv.Itoa(other.Index), Certainty: Suspected, Evidence: e})
	}
	return out, nil
}

// agreed is the shift that at least two excerpts give, none saying otherwise.
func agreed(lags []time.Duration) (time.Duration, bool) {
	if len(lags) < 2 || slices.Max(lags)-slices.Min(lags) > soundAgree {
		return 0, false
	}
	slices.Sort(lags)
	return lags[len(lags)/2], true
}

// ReadResult is what reading a whole file gave.
type ReadResult struct {
	Errors int `json:"errors"`
	Found  int `json:"found"`
}

// ReadWhole decodes a file from end to end, as the administrator asked.
func (s *Service) ReadWhole(ctx context.Context, file id.ID, progress func(float64)) (ReadResult, error) {
	var r ReadResult
	if !s.On() {
		return r, ErrOff
	}
	if s.o.Inspector == nil {
		return r, ErrNoEngine
	}
	f, ok, err := s.o.Store.File(ctx, file)
	if err != nil {
		return r, err
	}
	if !ok {
		return r, ErrNotFound
	}
	if err := still(f); err != nil {
		return r, err
	}
	told := func(v float64) {
		s.mu.Lock()
		s.progress[file] = v
		s.mu.Unlock()
		if progress != nil {
			progress(v)
		}
	}
	told(0)
	defer func() {
		s.mu.Lock()
		delete(s.progress, file)
		s.mu.Unlock()
		s.o.Publish()
	}()
	d, err := s.o.Inspector.Decode(ctx, f, played(f, false), 0, 0, func(at time.Duration) {
		if f.Duration > 0 {
			told(min(float64(at)/float64(f.Duration), 1))
		}
	})
	if err != nil {
		return r, err
	}
	if err := still(f); err != nil {
		return r, err
	}
	var found []Finding
	if d.Errors > 0 {
		found = append(found, Finding{FileID: f.ID, Kind: Damaged, Certainty: Certain, Signature: f.Signature(),
			Evidence: Evidence{Whole: true, Errors: d.Errors, Message: d.First, AtMs: []int64{d.FirstAt.Milliseconds()}}})
	}
	r.Errors, r.Found = d.Errors, len(found)
	return r, s.o.Store.SaveRead(ctx, f, d.Errors, found, s.now())
}
