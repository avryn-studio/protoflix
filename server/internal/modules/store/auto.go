package store

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"time"
)

const (
	autoTick  = time.Hour
	autoEvery = 24 * time.Hour
	autoLimit = 15 * time.Minute // one module: its download, its data, its check
)

// AutoPolicy is what the administrator lets the server do on its own, asked anew
// each time: the same choice as for the server's own updates.
type AutoPolicy struct {
	// Check reads the repositories once a day. Off, the server calls nobody.
	Check bool
	// Install applies what is due now.
	Install bool
}

// RunAuto does the work until ctx ends. after runs when something happened, for
// the audit log.
func (s *Store) RunAuto(ctx context.Context, policy func() AutoPolicy, after func(context.Context)) {
	t := time.NewTicker(autoTick)
	defer t.Stop()
	for {
		if s.autoOnce(ctx, policy()) {
			after(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// autoOnce checks when due, then installs what may go in without anyone: only from
// the official repository, and only what asks for nothing more than what was
// accepted. A new capability, or a module from elsewhere, waits for the
// administrator. It says whether anything may have happened.
func (s *Store) autoOnce(ctx context.Context, p AutoPolicy) bool {
	if !p.Check {
		return false
	}
	s.mu.Lock()
	due := s.checked.IsZero() || s.o.Now().Sub(s.checked) >= autoEvery
	s.mu.Unlock()
	if due {
		if _, err := s.Check(ctx); err != nil { // busy: the next tick
			return false
		}
	}
	acted := due // a check may have stopped what a revoked key signed
	if !p.Install {
		return acted
	}
	// Without Landlock (a Pixel 6 kernel), a module runs as the server's account:
	// an official repository taken over would have the server through an update
	// nobody saw. Updates are then offered, installed in one click (decided by the
	// owner, 2026-12-10; audit V1, 5.2).
	if !s.confined() {
		if due {
			s.o.Log.InfoContext(ctx, "modules: updates wait for a click: this kernel cannot keep modules in their folders (no Landlock)")
		}
		return acted
	}
	for _, o := range s.Overview().Offers {
		if !o.Official || !o.Update || len(o.Added) > 0 || !s.autoAllowed(o) {
			continue
		}
		// Not cut short by a stop: the server's own update can restart it in these
		// same hours, and a stop in the middle is gone back on at the next start.
		run, cancel := context.WithTimeout(context.WithoutCancel(ctx), autoLimit)
		err := s.Install(run, o.Source, o.ID, o.Sequence, o.CapabilitiesDigest, false)
		cancel()
		acted = true
		var back *RolledBack
		switch {
		case err == nil:
			s.o.Log.InfoContext(ctx, "modules: updated", slog.String("module", o.ID), slog.String("version", o.Version))
		case ctx.Err() != nil:
			// Stopping says nothing of this version.
		case errors.As(err, &back):
			s.rememberAutoFailure(o.ID, o.Sequence)
			s.o.Log.WarnContext(ctx, "modules: automatic update went back", slog.String("module", o.ID), slog.String("reason", back.Reason))
		default:
			s.holdBack(o.ID)
			s.o.Log.WarnContext(ctx, "modules: automatic update", slog.String("module", o.ID), slog.Any("error", err))
		}
	}
	return acted
}

// autoAllowed refuses what failed, what waits, and what cannot be compared with the
// version in place: an unreadable manifest says nothing of what is being added.
func (s *Store) autoAllowed(o Offer) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.AutoFailed[o.ID] == o.Sequence || s.o.Now().Before(s.autoWait[o.ID]) {
		return false
	}
	in := s.st.Install[o.ID]
	if in == nil {
		return false
	}
	_, err := readDefinition(filepath.Join(s.moduleDir(o.ID), in.Current.Dir))
	return err == nil
}

func (s *Store) holdBack(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.autoWait == nil {
		s.autoWait = map[string]time.Time{}
	}
	s.autoWait[id] = s.o.Now().Add(autoEvery)
}

func (s *Store) autoFailed(id string, seq uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.AutoFailed[id] == seq
}

// rememberAutoFailure stops a version that failed from being tried every hour,
// server restarts included. The administrator can still install it.
func (s *Store) rememberAutoFailure(id string, seq uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.AutoFailed == nil {
		s.st.AutoFailed = map[string]uint64{}
	}
	s.st.AutoFailed[id] = seq
	if err := s.saveState(); err != nil {
		s.o.Log.Warn("modules: saving state", slog.Any("error", err))
	}
}

func (s *Store) confined() bool {
	if s.o.Confined != nil {
		return s.o.Confined()
	}
	return confinement().Files
}
