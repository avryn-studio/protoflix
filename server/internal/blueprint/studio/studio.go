// Package studio is the server's side of the editor of described modules (ADR
// 0038, lot 5): drafts kept per server, the check the editor shows as one writes,
// trial runs with every card's values, and the package that the module store then
// installs like any unsigned file.
//
// A trial runs the engine in the server's process: the graph is the administrator's
// own, being written, and it has the same budgets as in the engine program. What
// it can reach is what its graph declares, through the same restricted client as
// the broker's; what it keeps goes in a folder of the draft's own. Installed, a
// described module runs confined like any other.
package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/modules/external"
	"protoflix/server/internal/modules/repo"
)

// Limits of a draft.
const (
	maxDraft  = 2 << 20
	maxDrafts = 200
)

// idPattern: a draft is a module of no repository, so its id starts with "x.".
var idPattern = regexp.MustCompile(`^x\.[a-z0-9_]+(\.[a-z0-9_]+)*$`)

// Draft is a module being written: its manifest and its graph.
type Draft struct {
	ID        string          `json:"id"`
	Manifest  json.RawMessage `json:"manifest"`
	Graph     json.RawMessage `json:"graph"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// Summary lists a draft.
type Summary struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ErrNotFound: no such draft.
var ErrNotFound = errors.New("studio: no such draft")

// Error is a refused request, with a code the API gives on.
type Error struct {
	Code, Message string
	Status        int
}

func (e *Error) Error() string     { return e.Message }
func (e *Error) ErrorCode() string { return e.Code }
func (e *Error) HTTPStatus() int   { return e.Status }
func invalid(format string, a ...any) *Error {
	return &Error{Code: "blueprint_invalid", Message: fmt.Sprintf(format, a...), Status: 422}
}

// Studio keeps the drafts of a server, in DATA_DIR/blueprints.
type Studio struct {
	dir string
	mu  sync.Mutex
	now func() time.Time
}

// New opens the studio's folder.
func New(dataDir string) *Studio {
	return &Studio{dir: filepath.Join(dataDir, "blueprints"), now: time.Now}
}

func (s *Studio) draftPath(id string) string { return filepath.Join(s.dir, "drafts", id+".json") }

// TrialDir is where a draft's trials keep their values, apart from any module's.
func (s *Studio) TrialDir(id string) string { return filepath.Join(s.dir, "trials", id) }

// List gives the drafts, the latest first.
func (s *Studio) List() ([]Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(filepath.Join(s.dir, "drafts"))
	if errors.Is(err, os.ErrNotExist) {
		return []Summary{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	for _, e := range entries {
		id, ok := cutSuffix(e.Name(), ".json")
		if !ok || !idPattern.MatchString(id) {
			continue
		}
		d, err := s.read(id)
		if err != nil {
			continue
		}
		var m struct{ Name string }
		_ = json.Unmarshal(d.Manifest, &m)
		out = append(out, Summary{ID: id, Name: m.Name, UpdatedAt: d.UpdatedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func cutSuffix(s, suffix string) (string, bool) {
	if len(s) > len(suffix) && s[len(s)-len(suffix):] == suffix {
		return s[:len(s)-len(suffix)], true
	}
	return "", false
}

func (s *Studio) read(id string) (Draft, error) {
	b, err := os.ReadFile(s.draftPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return Draft{}, ErrNotFound
	}
	if err != nil {
		return Draft{}, err
	}
	var d Draft
	if err := json.Unmarshal(b, &d); err != nil {
		return Draft{}, err
	}
	return d, nil
}

// Get reads a draft.
func (s *Studio) Get(id string) (Draft, error) {
	if !idPattern.MatchString(id) {
		return Draft{}, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read(id)
}

// Put keeps a draft. Its manifest and graph need not pass yet: a draft is work in
// progress, only JSON within its size.
func (s *Studio) Put(d Draft) (Draft, error) {
	if !idPattern.MatchString(d.ID) || len(d.ID) > 64 {
		return Draft{}, invalid("a module made here has an id starting with x., in lower case")
	}
	if !json.Valid(d.Manifest) || !json.Valid(d.Graph) {
		return Draft{}, invalid("the manifest and the graph are JSON")
	}
	d.UpdatedAt = s.now().UTC()
	b, err := json.Marshal(d)
	if err != nil {
		return Draft{}, err
	}
	if len(b) > maxDraft {
		return Draft{}, &Error{Code: "too_large", Message: fmt.Sprintf("a draft of %d bytes at most", maxDraft), Status: 413}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(s.draftPath(d.ID)); errors.Is(err, os.ErrNotExist) {
		entries, _ := os.ReadDir(filepath.Join(s.dir, "drafts"))
		if len(entries) >= maxDrafts {
			return Draft{}, &Error{Code: "too_many", Message: fmt.Sprintf("%d drafts at most", maxDrafts), Status: 409}
		}
	}
	if err := os.MkdirAll(filepath.Join(s.dir, "drafts"), 0o700); err != nil {
		return Draft{}, err
	}
	tmp := s.draftPath(d.ID) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return Draft{}, err
	}
	return d, os.Rename(tmp, s.draftPath(d.ID))
}

// Delete erases a draft and what its trials kept.
func (s *Studio) Delete(id string) error {
	if !idPattern.MatchString(id) {
		return ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.draftPath(id)); errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if err := os.RemoveAll(s.FilesDir(id)); err != nil {
		return err
	}
	return os.RemoveAll(s.TrialDir(id))
}

// Result is what the editor shows of a draft: each card's pins, the first problem,
// and what the module will ask for.
type Result struct {
	blueprint.Description
	// ManifestError: the manifest itself does not pass.
	ManifestError string `json:"manifest_error,omitempty"`
	// CapabilitiesError: the manifest does not declare what the graph does.
	CapabilitiesError string `json:"capabilities_error,omitempty"`
}

// definition reads a draft's manifest as a described module's.
func definition(manifest []byte) (external.Definition, error) {
	return external.ParseDefinition(bytes.NewReader(manifest))
}

// Check reads a draft as the server would install it.
// files is the draft's folder (its images); "" leaves the images unchecked.
func Check(manifest, graph []byte, files string) Result {
	var r Result
	d, err := definition(manifest)
	env := blueprint.Env{Settings: map[string]string{}, Surfaces: map[string]string{}}
	if err != nil {
		r.ManifestError = err.Error()
		// Still read the graph with what the manifest says, roughly.
		var m struct {
			Settings []struct{ Key, Type string }
			Surfaces []struct{ Name, Placement string }
		}
		_ = json.Unmarshal(manifest, &m)
		for _, s := range m.Settings {
			env.Settings[s.Key] = s.Type
		}
		for _, s := range m.Surfaces {
			env.Surfaces[s.Name] = s.Placement
		}
	} else {
		if !d.IsDescribed() {
			r.ManifestError = `the manifest names the engine: "engine": {"id": "engine.blueprint", "format": 1}`
		}
		env = d.BlueprintEnv(files)
	}
	g, err := blueprint.ParseBytes(graph)
	if err != nil {
		var be *blueprint.Error
		if !errors.As(err, &be) {
			be = &blueprint.Error{Code: blueprint.CodeSyntax, Message: err.Error()}
		}
		r.Description = blueprint.Description{Nodes: map[string]map[string]blueprint.NodeInfo{}, Error: be}
		return r
	}
	r.Description = blueprint.Describe(g, env)
	if d.IsDescribed() && g.Format > d.Engine.Format && r.ManifestError == "" {
		r.ManifestError = fmt.Sprintf("the graph is format %d: the manifest's engine format must be %d", g.Format, g.Format)
	}
	if r.Analysis != nil && r.ManifestError == "" {
		if err := d.Matches(r.Analysis); err != nil {
			r.CapabilitiesError = err.Error()
		}
	}
	return r
}

// Package makes a draft a module file, as the store installs one without a
// signature: manifest.json and graph.json in a gzipped tar. It is refused if the
// server would refuse it.
func Package(manifest, graph []byte, files string, w io.Writer) error {
	dir, err := os.MkdirTemp("", "pfmod-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, repo.ManifestName), manifest, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, repo.GraphName), graph, 0o644); err != nil {
		return err
	}
	if err := copyAssets(files, dir); err != nil {
		return err
	}
	d, err := external.ReadModule(dir)
	if err != nil {
		return invalid("%v", err)
	}
	if !idPattern.MatchString(d.ID) {
		return invalid("a module made here has an id starting with x.")
	}
	return repo.Pack(dir, w)
}

// copyAssets puts a draft's images in a package being made.
func copyAssets(files, dir string) error {
	if files == "" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(files, "assets"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !assetName.MatchString(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(files, "assets", e.Name()))
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "assets", e.Name()), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}
