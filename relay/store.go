package main

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Errors of the store.
var (
	ErrUnknown  = errors.New("relay: unknown handle")
	ErrNotYours = errors.New("relay: handle bound to another installation")
	ErrFull     = errors.New("relay: too many handles")
)

// maxHandles bounds the file: far beyond what the project's phones need.
const maxHandles = 200_000

// perToken: the handles one device token keeps, one per registration (a phone signed in to several
// servers, or again); the oldest goes first.
const perToken = 8

// How long a handle lives without being used: one no server ever wrote to is a registration that went
// nowhere (or filler); one no server wrote to for a year belongs to a phone nobody pushes to any more
// (audit V1, 6.4).
//
// The first is long: a server writes to a phone only when it has something to say, and one that
// rarely does may leave a good handle unused for weeks; dropped, its next notification would be
// refused and the server would forget the phone. The limits per address keep the file from filling.
const (
	unboundLife = 180 * 24 * time.Hour
	idleLife    = 365 * 24 * time.Hour
)

// Target is what a handle stands for.
type Target struct {
	Platform string    `json:"platform"`
	Token    string    `json:"token"`
	Install  []byte    `json:"install,omitempty"` // the installation allowed to write, set by its first send
	Created  time.Time `json:"created"`
	Used     time.Time `json:"used,omitzero"` // last write, kept in memory and saved with the next change
}

// Store keeps the handles in memory and in one JSON file, rewritten whole and
// renamed into place: a few hundred thousand lines at most, no database needed.
type Store struct {
	path string

	mu      sync.Mutex
	handles map[string]*Target
	byToken map[string][]string // oldest first
	// changes counts what changed in memory, saved what the file holds of it.
	changes, saved uint64
	writes         int // of the file, for the tests

	saving sync.Mutex // held while the file is written, so that mu need not be
}

// OpenStore reads path, or starts empty when it does not exist.
func OpenStore(path string) (*Store, error) {
	s := &Store{path: path, handles: map[string]*Target{}, byToken: map[string][]string{}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.handles); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	for h, t := range s.handles {
		k := t.Platform + "/" + t.Token
		s.byToken[k] = append(s.byToken[k], h)
		// Handles kept before their use was noted count from now, not from their making.
		if t.Used.IsZero() {
			t.Used = now
			s.changes++
		}
	}
	for _, hs := range s.byToken {
		slices.SortFunc(hs, func(a, b string) int { return s.handles[a].Created.Compare(s.handles[b].Created) })
	}
	return s, nil
}

// Register gives a token a new handle at each registration. A handle belongs to the first installation
// that writes to it: given again to the next server a phone signs in to, it would be refused there, and
// that server would drop the phone's push for good (audit V1, 6.4).
func (s *Store) Register(platform, token string, now time.Time) (string, error) {
	h, at, err := s.register(platform, token, now)
	if err != nil {
		return "", err
	}
	return h, s.save(at)
}

func (s *Store) register(platform, token string, now time.Time) (string, uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := platform + "/" + token
	if hs := s.byToken[k]; len(hs) >= perToken {
		s.dropLocked(hs[0])
	}
	if len(s.handles) >= maxHandles {
		s.pruneLocked(now)
	}
	if len(s.handles) >= maxHandles {
		return "", 0, ErrFull
	}
	h, err := newHandle()
	if err != nil {
		return "", 0, err
	}
	s.handles[h] = &Target{Platform: platform, Token: token, Created: now.UTC()}
	s.byToken[k] = append(s.byToken[k], h)
	s.changes++
	return h, s.changes, nil
}

// Prune forgets the handles unused for too long, and saves what changed since the last save.
func (s *Store) Prune(now time.Time) error {
	s.mu.Lock()
	s.pruneLocked(now)
	at := s.changes
	s.mu.Unlock()
	return s.save(at)
}

func (s *Store) pruneLocked(now time.Time) {
	for h, t := range s.handles {
		last := t.Used
		if last.IsZero() {
			last = t.Created
		}
		if (t.Install == nil && now.Sub(last) > unboundLife) || now.Sub(last) > idleLife {
			s.dropLocked(h)
		}
	}
}

func (s *Store) dropLocked(handle string) {
	t, ok := s.handles[handle]
	if !ok {
		return
	}
	k := t.Platform + "/" + t.Token
	s.byToken[k] = slices.DeleteFunc(s.byToken[k], func(h string) bool { return h == handle })
	if len(s.byToken[k]) == 0 {
		delete(s.byToken, k)
	}
	delete(s.handles, handle)
	s.changes++
}

// Bind returns the handle's target for install: the first installation to
// write to a handle owns it, any other is refused, unless the acts of
// succession lead from the owner's key to install (the installation changed
// its key, ADR 0066 of the server): the handle passes to the new key.
func (s *Store) Bind(handle string, install ed25519.PublicKey, acts []act, now time.Time) (Target, error) {
	t, at, err := s.bind(handle, install, acts, now)
	if err != nil {
		return Target{}, err
	}
	return t, s.save(at)
}

// bind also says what must be saved before the answer: 0 when only the time of use changed.
func (s *Store) bind(handle string, install ed25519.PublicKey, acts []act, now time.Time) (Target, uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.handles[handle]
	if !ok {
		return Target{}, 0, ErrUnknown
	}
	owner := ed25519.PublicKey(t.Install)
	if t.Install != nil && !install.Equal(owner) && !follows(owner, install, acts) {
		return Target{}, 0, ErrNotYours
	}
	if t.Install == nil || !install.Equal(owner) {
		t.Install = append([]byte(nil), install...)
		t.Used = now.UTC()
		s.changes++
		return *t, s.changes, nil
	}
	if now.Sub(t.Used) > time.Hour {
		t.Used = now.UTC()
		s.changes++
	}
	return *t, 0, nil
}

// Drop forgets a handle whose token is gone.
func (s *Store) Drop(handle string) error {
	s.mu.Lock()
	_, ok := s.handles[handle]
	s.dropLocked(handle)
	at := s.changes
	s.mu.Unlock()
	if !ok {
		return nil
	}
	return s.save(at)
}

// Len is the number of handles.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.handles)
}

// save returns once the file holds the changes up to at. One writing serves all those who wait for it, and
// the table is only held for its copy: a rush of registrations neither writes the file once each nor
// holds up what is sent meanwhile (audit 2026-12).
func (s *Store) save(at uint64) error {
	s.saving.Lock()
	defer s.saving.Unlock()
	s.mu.Lock()
	if s.saved >= at {
		s.mu.Unlock()
		return nil
	}
	upTo := s.changes
	table := make(map[string]Target, len(s.handles))
	for h, t := range s.handles {
		table[h] = *t // Install is replaced, never written into
	}
	s.mu.Unlock()
	if err := s.write(table); err != nil {
		return err
	}
	s.mu.Lock()
	s.saved = upTo
	s.writes++
	s.mu.Unlock()
	return nil
}

func (s *Store) write(table map[string]Target) error {
	raw, err := json.Marshal(table)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".handles-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}
