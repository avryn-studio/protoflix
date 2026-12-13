package store

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
)

// What became of one module in UpdateOfficial.
const (
	LocalUpdated    = "updated"
	LocalWentBack   = "went_back"   // the new version failed its check, the old one is back
	LocalFailed     = "failed"      // nothing changed
	LocalNeedsClick = "needs_click" // it asks for more than was accepted
	LocalLeft       = "left"        // this version was left or failed before: name the module to try again
)

// LocalUpdate is what UpdateOfficial did with one module.
type LocalUpdate struct {
	ID      string `json:"id"`
	From    string `json:"from"`
	Version string `json:"version"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
}

// UpdateOfficial looks for updates and installs them now, for the administrator
// of the machine, who asked for it there (`protoflix module update`): so also on a
// kernel without Landlock, where only the server on its own must not. The rest
// stays: official repository only, nothing that asks for a new right, and the
// check that brings the old version back. ids limits it to these modules, and
// tries again a version that was left.
func (s *Store) UpdateOfficial(ctx context.Context, ids []string) ([]LocalUpdate, error) {
	s.mu.Lock()
	for _, id := range ids {
		if s.st.Install[id] == nil {
			s.mu.Unlock()
			return nil, ErrNotInstalled
		}
	}
	s.mu.Unlock()
	o, err := s.Check(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range o.Sources {
		if r.ID == OfficialID && r.Error != "" {
			return nil, errors.New("official repository: " + r.Error)
		}
	}
	out := []LocalUpdate{}
	for _, f := range o.Offers {
		if !f.Official || !f.Update || len(ids) > 0 && !slices.Contains(ids, f.ID) {
			continue
		}
		u := LocalUpdate{ID: f.ID, From: f.InstalledVersion, Version: f.Version}
		switch {
		case len(f.Added) > 0 || !s.comparable(f.ID):
			u.Outcome = LocalNeedsClick
		case len(ids) == 0 && s.autoFailed(f.ID, f.Sequence):
			u.Outcome = LocalLeft
		default:
			// Not cut short if the one who asked goes away.
			run, cancel := context.WithTimeout(context.WithoutCancel(ctx), autoLimit)
			err := s.Install(run, f.Source, f.ID, f.Sequence, f.CapabilitiesDigest, false)
			cancel()
			var back *RolledBack
			switch {
			case err == nil:
				u.Outcome = LocalUpdated
			case errors.As(err, &back):
				s.rememberAutoFailure(f.ID, f.Sequence)
				u.Outcome, u.Reason = LocalWentBack, back.Reason
			default:
				u.Outcome, u.Reason = LocalFailed, err.Error()
			}
			s.o.Log.InfoContext(ctx, "modules: update asked on this machine", slog.String("module", u.ID),
				slog.String("version", u.Version), slog.String("outcome", u.Outcome), slog.String("reason", u.Reason))
		}
		out = append(out, u)
	}
	return out, nil
}

// comparable says whether the version in place can be read: otherwise nobody
// knows what the next one adds.
func (s *Store) comparable(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	in := s.st.Install[id]
	if in == nil {
		return false
	}
	_, err := readDefinition(filepath.Join(s.moduleDir(id), in.Current.Dir))
	return err == nil
}
