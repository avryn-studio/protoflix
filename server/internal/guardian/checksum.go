package guardian

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"protoflix/server/internal/platform/id"
)

// chunk is the read size: the rate, the pause and the cache advice are
// applied between chunks.
const chunk = 4 << 20

// busyEvery: how often the guardian asks whether someone is watching.
const busyEvery = 2 * time.Second

// PassResult sums up one checksum pass.
type PassResult struct {
	Hashed     int   `json:"hashed"`   // first sum of a file
	Verified   int   `json:"verified"` // read again, same content
	Replaced   int   `json:"replaced"`
	Rewritten  int   `json:"rewritten,omitempty"`
	Corrupted  int   `json:"corrupted,omitempty"`
	Unreadable int   `json:"unreadable,omitempty"`
	Skipped    int   `json:"skipped,omitempty"` // gone meanwhile
	Bytes      int64 `json:"bytes"`
	Left       int   `json:"left"` // still due when the pass ended
	PausedMs   int64 `json:"paused_ms,omitempty"`
}

// RunPass reads the files that are due, until none is left or the pass
// budget is spent. It runs on its own OS thread, at idle I/O priority and
// nice 19 on Linux (ADR 0032 §2).
func (s *Service) RunPass(ctx context.Context, budget time.Duration, progress func(float64)) (PassResult, error) {
	if !s.Enabled() {
		return PassResult{}, nil
	}
	if budget <= 0 {
		budget = PassBudget
	}
	type out struct {
		r   PassResult
		err error
	}
	done := make(chan out, 1)
	go func() {
		// The thread is never unlocked: it ends with this goroutine, and its
		// lowered priority with it.
		runtime.LockOSThread()
		lowerPriority()
		r, err := s.pass(ctx, budget, progress)
		done <- out{r, err}
	}()
	o := <-done
	return o.r, o.err
}

func (s *Service) pass(ctx context.Context, budget time.Duration, progress func(float64)) (PassResult, error) {
	var res PassResult
	start := s.now()
	deadline := time.Now().Add(budget)
	s.setState(func(p *PassState) { *p = PassState{Running: true, StartedAt: ptr(start)} })
	defer s.setState(func(p *PassState) { *p = PassState{} })

	list, err := s.o.Store.Candidates(ctx, start, candidatesPerPass)
	if err != nil {
		return res, err
	}
	var total int64
	for _, c := range list {
		total += c.Size
	}
	rd := &throttle{s: s, rate: int64(s.o.RateMiB) << 20}
	changed := false
	for i, c := range list {
		if time.Now().After(deadline) {
			res.Left = len(list) - i
			break
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
		s.setState(func(p *PassState) { p.File = c.shown() })
		outcome, err := s.check(ctx, rd, c)
		if err != nil {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			return res, err
		}
		switch outcome {
		case outHashed:
			res.Hashed++
		case outVerified:
			res.Verified++
		case outReplaced:
			res.Replaced++
		case outRewritten:
			res.Rewritten++
		case outCorrupted:
			res.Corrupted++
		case outUnreadable:
			res.Unreadable++
		case outSkipped:
			res.Skipped++
		}
		if outcome != outVerified && outcome != outSkipped {
			changed = true
		}
		if progress != nil && total > 0 {
			progress(min(float64(rd.done)/float64(total), 1))
		}
	}
	res.Bytes, res.PausedMs = rd.done, rd.paused.Milliseconds()
	if changed || res.Verified > 0 {
		s.o.Publish()
	}
	return res, nil
}

type outcome int

const (
	outSkipped outcome = iota
	outHashed
	outVerified
	outReplaced
	outRewritten
	outCorrupted
	outUnreadable
)

// check reads one file and records what it found.
func (s *Service) check(ctx context.Context, rd *throttle, c Candidate) (outcome, error) {
	f, err := os.OpenInRoot(c.Root, filepath.FromSlash(c.RelPath))
	if errors.Is(err, fs.ErrNotExist) {
		return outSkipped, nil // gone meanwhile: the scanner will say so
	}
	if err != nil {
		return s.unreadable(ctx, c, err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return s.unreadable(ctx, c, err)
	}
	if !fi.Mode().IsRegular() {
		return outSkipped, nil
	}
	size, mtime, ctime := fi.Size(), fi.ModTime().UnixNano(), ctimeOf(fi)
	digest, err := rd.sum(ctx, f)
	if ctx.Err() != nil {
		return outSkipped, ctx.Err()
	}
	if err != nil {
		return s.unreadable(ctx, c, err)
	}
	now := s.now()
	next := Checksum{FileID: c.FileID, Digest: digest, Size: size, MTimeNs: mtime, CTimeNs: ctime, State: StateOK,
		HashedAt: now, VerifiedAt: now, DueAt: now.Add(s.o.VerifyEvery)}
	ref := c.Ref
	fileID := c.FileID
	switch {
	case ref == nil:
		return outHashed, s.o.Store.SaveChecksum(ctx, next)

	case !hasReference(ref):
		// Unreadable before it was ever read: this is its first sum.
		if err := s.o.Store.SaveChecksum(ctx, next); err != nil {
			return 0, err
		}
		return outHashed, s.resolveFile(ctx, fileID, now)

	case ref.Size != size || ref.MTimeNs != mtime:
		// Replaced on purpose: a new reference, nothing to alarm.
		if err := s.o.Store.SaveChecksum(ctx, next); err != nil {
			return 0, err
		}
		if bytes.Equal(ref.Digest, digest) {
			return outVerified, s.resolveFile(ctx, fileID, now) // touched, same content
		}
		if err := s.event(ctx, EventReplaced, Info, &fileID, nil, fmt.Sprintf("size %d → %d", ref.Size, size)); err != nil {
			return 0, err
		}
		return outReplaced, s.resolveFile(ctx, fileID, now)

	case bytes.Equal(ref.Digest, digest):
		next.HashedAt = ref.HashedAt
		if err := s.o.Store.SaveChecksum(ctx, next); err != nil {
			return 0, err
		}
		if ref.State != StateOK {
			if err := s.event(ctx, EventRecovered, Info, &fileID, nil, "the content matches its reference again"); err != nil {
				return 0, err
			}
			return outVerified, s.resolveFile(ctx, fileID, now)
		}
		return outVerified, nil

	case ref.State == StateMismatch && bytes.Equal(ref.SeenDigest, digest):
		// Known corruption, unchanged: keep the alert, read again later.
		keep := *ref
		keep.VerifiedAt, keep.DueAt = now, now.Add(recheckMismatch)
		return outCorrupted, s.o.Store.SaveChecksum(ctx, keep)

	case ref.CTimeNs != 0 && ctime != 0 && ref.CTimeNs != ctime:
		// Written by a program that kept the date (cp -p, rsync -a, a tag
		// editor): corruption never moves ctime.
		if err := s.o.Store.SaveChecksum(ctx, next); err != nil {
			return 0, err
		}
		if err := s.resolveFile(ctx, fileID, now); err != nil {
			return 0, err
		}
		return outRewritten, s.event(ctx, EventRewritten, Warning, &fileID, nil, "content changed, date kept")
	}

	// Same size, same dates, another content: read once more to tell a
	// corrupt file from a failing read.
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return s.unreadable(ctx, c, err)
	}
	again, err := rd.sum(ctx, f)
	if ctx.Err() != nil {
		return outSkipped, ctx.Err()
	}
	if err != nil {
		return s.unreadable(ctx, c, err)
	}
	if !bytes.Equal(again, digest) {
		bad := *ref
		bad.State, bad.SeenDigest, bad.Detail = StateUnreadable, nil, "two reads gave different contents"
		bad.VerifiedAt, bad.DueAt = now, now.Add(retryUnreadable)
		if err := s.o.Store.SaveChecksum(ctx, bad); err != nil {
			return 0, err
		}
		s.log.WarnContext(ctx, "guardian: reads of a file disagree: check the cable, the disk or the memory",
			slog.String("file", c.shown()), slog.String("source", id.Encode(id.Source, c.SourceID)))
		return outUnreadable, s.alert(ctx, EventUnstable, Critical, &fileID, nil, bad.Detail)
	}
	bad := *ref
	bad.State, bad.SeenDigest, bad.Detail = StateMismatch, digest, "same size and date, another content"
	bad.VerifiedAt, bad.DueAt = now, now.Add(recheckMismatch)
	if err := s.o.Store.SaveChecksum(ctx, bad); err != nil {
		return 0, err
	}
	s.log.WarnContext(ctx, "guardian: a file changed without its size or date: probable corruption",
		slog.String("file", c.shown()), slog.String("source", id.Encode(id.Source, c.SourceID)),
		slog.String("expected", hex.EncodeToString(ref.Digest)), slog.String("read", hex.EncodeToString(digest)))
	return outCorrupted, s.alert(ctx, EventCorrupted, Critical, &fileID, nil, bad.Detail)
}

// unreadable records a read error (a permission problem is only a warning).
func (s *Service) unreadable(ctx context.Context, c Candidate, cause error) (outcome, error) {
	now := s.now()
	detail := cause.Error()
	if len(detail) > 300 {
		detail = detail[:300]
	}
	if c.Private { // the error's text carries the path
		detail = "read error"
		if errors.Is(cause, fs.ErrPermission) {
			detail = "permission denied"
		}
	}
	// Keep the reference: a read error says nothing of the content.
	rec := Checksum{FileID: c.FileID, State: StateUnreadable, Detail: detail, HashedAt: now, VerifiedAt: now, DueAt: now.Add(retryUnreadable)}
	if c.Ref != nil {
		rec = *c.Ref
		rec.State, rec.Detail, rec.VerifiedAt, rec.DueAt = StateUnreadable, detail, now, now.Add(retryUnreadable)
	}
	if rec.Digest == nil {
		// No reference yet: a zero sum stands for none, with the scanner's
		// size and date so the file is not taken for a changed one.
		rec.Digest = make([]byte, sha256.Size)
		rec.Size, rec.MTimeNs = c.Size, c.MTimeMs*int64(time.Millisecond)
	}
	if err := s.o.Store.SaveChecksum(ctx, rec); err != nil {
		return 0, err
	}
	sev := Critical
	if errors.Is(cause, fs.ErrPermission) {
		sev = Warning
	}
	logged := any(cause)
	if c.Private {
		logged = detail
	}
	s.log.WarnContext(ctx, "guardian: a file cannot be read", slog.String("file", c.shown()),
		slog.String("source", id.Encode(id.Source, c.SourceID)), slog.Any("error", logged))
	fileID := c.FileID
	return outUnreadable, s.alert(ctx, EventUnreadable, sev, &fileID, nil, detail)
}

// hasReference: a zero sum stands for "never read successfully".
func hasReference(c *Checksum) bool {
	for _, b := range c.Digest {
		if b != 0 {
			return true
		}
	}
	return false
}

// fileAlerts are the alerts a new reference or a good read closes.
var fileAlerts = []string{EventCorrupted, EventUnstable, EventUnreadable, EventRewritten}

func (s *Service) resolveFile(ctx context.Context, fileID id.ID, at time.Time) error {
	_, err := s.o.Store.Resolve(ctx, fileAlerts, &fileID, nil, at)
	return err
}

func (s *Service) event(ctx context.Context, kind, sev string, fileID, diskID *id.ID, detail string) error {
	return s.o.Store.AddEvent(ctx, Event{ID: id.New(), Kind: kind, Severity: sev, FileID: fileID, DiskID: diskID, Detail: detail, At: s.now()})
}

// alert adds an event unless the same one is already open.
func (s *Service) alert(ctx context.Context, kind, sev string, fileID, diskID *id.ID, detail string) error {
	if _, open, err := s.o.Store.OpenEvent(ctx, kind, fileID, diskID); err != nil || open {
		return err
	}
	if err := s.event(ctx, kind, sev, fileID, diskID, detail); err != nil {
		return err
	}
	s.o.Publish()
	return nil
}

// Accept makes the content read now the file's new reference: the admin
// knows where the change comes from.
func (s *Service) Accept(ctx context.Context, fileID id.ID) error {
	ref, ok, err := s.o.Store.Checksum(ctx, fileID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	if ref.State != StateMismatch || len(ref.SeenDigest) == 0 {
		return ErrNothingToAccept
	}
	now := s.now()
	ref.Digest, ref.SeenDigest, ref.State, ref.Detail = ref.SeenDigest, nil, StateOK, ""
	ref.HashedAt, ref.VerifiedAt, ref.DueAt = now, now, now.Add(s.o.VerifyEvery)
	if err := s.o.Store.SaveChecksum(ctx, ref); err != nil {
		return err
	}
	if err := s.resolveFile(ctx, fileID, now); err != nil {
		return err
	}
	if err := s.event(ctx, EventAccepted, Info, &fileID, nil, "content accepted by an administrator"); err != nil {
		return err
	}
	s.o.Publish()
	return nil
}

// Acknowledge marks an alert as seen.
func (s *Service) Acknowledge(ctx context.Context, eventID id.ID) error {
	ok, err := s.o.Store.Acknowledge(ctx, eventID, s.now())
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	s.o.Publish()
	return nil
}

// SourceSums returns a source's sums in the format of sha256sum -c.
func (s *Service) SourceSums(ctx context.Context, sourceID id.ID, w io.Writer) error {
	lines, err := s.o.Store.SourceSums(ctx, sourceID)
	if err != nil {
		return err
	}
	for _, l := range lines {
		// sha256sum escapes names holding a backslash or a newline.
		name, prefix := l.RelPath, ""
		if bytes.ContainsAny([]byte(name), "\\\n") {
			prefix = "\\"
			name = escapeName(name)
		}
		if _, err := fmt.Fprintf(w, "%s%s  %s\n", prefix, hex.EncodeToString(l.Digest), name); err != nil {
			return err
		}
	}
	return nil
}

func escapeName(s string) string {
	var b bytes.Buffer
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// throttle reads at a capped rate, pauses while someone watches and keeps
// the page cache for what is watched.
type throttle struct {
	s      *Service
	rate   int64 // bytes per second
	done   int64
	paused time.Duration

	busyAt  time.Time
	busy    bool
	window  time.Time
	inWin   int64
	scratch []byte
}

func (t *throttle) sum(ctx context.Context, f *os.File) ([]byte, error) {
	if t.scratch == nil {
		t.scratch = make([]byte, chunk)
	}
	h := sha256.New()
	var off int64
	for {
		if err := t.wait(ctx); err != nil {
			return nil, err
		}
		n, err := io.ReadFull(f, t.scratch)
		if n > 0 {
			h.Write(t.scratch[:n])
			dropCache(f, off, int64(n))
			off += int64(n)
			t.done += int64(n)
			t.inWin += int64(n)
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return h.Sum(nil), nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// wait pauses while someone watches, then keeps the rate.
func (t *throttle) wait(ctx context.Context) error {
	now := time.Now()
	if now.Sub(t.busyAt) >= busyEvery {
		t.busyAt, t.busy = now, t.s.isBusy(ctx)
	}
	if t.busy {
		t.s.setState(func(p *PassState) { p.Paused = true })
		start := time.Now()
		for t.busy {
			if err := sleep(ctx, 5*time.Second); err != nil {
				return err
			}
			t.busy = t.s.isBusy(ctx)
		}
		t.busyAt = time.Now()
		t.paused += time.Since(start)
		t.window, t.inWin = time.Time{}, 0
		t.s.setState(func(p *PassState) { p.Paused = false })
	}
	t.s.setState(func(p *PassState) { p.ReadBytes = t.done })
	if t.rate <= 0 {
		return nil
	}
	if t.window.IsZero() {
		t.window = time.Now()
		return nil
	}
	want := time.Duration(float64(t.inWin) / float64(t.rate) * float64(time.Second))
	if ahead := want - time.Since(t.window); ahead > 0 {
		if err := sleep(ctx, ahead); err != nil {
			return err
		}
	}
	if time.Since(t.window) > 10*time.Second {
		t.window, t.inWin = time.Now(), 0 // a fresh window: no burst after a slow stretch
	}
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	tm := time.NewTimer(d)
	defer tm.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-tm.C:
		return nil
	}
}
