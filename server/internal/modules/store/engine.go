package store

import (
	"path/filepath"
	"slices"

	"protoflix/server/internal/modules/external"
)

// Engine finds an installed engine of described modules (ADR 0038). It is installed
// like a module, from the official repository only: an engine id has no "x." and
// checkID keeps it there. Its files are checked against their signature before
// each start of a module it runs. A described module of any source runs on it.
func (s *Store) Engine(id string, format int) *external.Engine {
	s.mu.Lock()
	in := s.st.Install[id]
	if in == nil || !in.official() {
		s.mu.Unlock()
		return nil
	}
	v := in.Current
	s.mu.Unlock()
	dir := filepath.Join(s.moduleDir(id), v.Dir)
	d, err := readDefinition(dir)
	if err != nil || !d.IsEngine() || !slices.Contains(d.Formats, format) {
		return nil
	}
	return &external.Engine{ID: d.ID, Version: d.Version, ExecDir: filepath.Join(dir, "bin"), Program: d.Program, Formats: d.Formats,
		Verify: func() error { return s.verifyFiles(id, v) }}
}
