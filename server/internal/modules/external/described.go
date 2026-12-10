package external

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/modules/protocol"
)

// Described modules (ADR 0038): a manifest and a graph, run by the official engine.
// The server reads the graph, checks it against the manifest, and finds what it
// does: a manifest that says otherwise is refused.

// KindEngine marks the engine of described modules in its manifest.
const KindEngine = "engine"

// Engine is an installed engine, as a described module starts it.
type Engine struct {
	ID, Version string
	// ExecDir holds Program, the only folder of it the confined process reads.
	ExecDir, Program string
	Formats          []int
	// Verify checks its files before each start: what was signed, or nothing in
	// development.
	Verify func() error
}

// EngineResolver finds the engine a described module asks for, nil without one.
type EngineResolver func(id string, format int) *Engine

// IsEngine says whether this manifest is an engine's.
func (d Definition) IsEngine() bool { return d.Kind == KindEngine }

// IsDescribed says whether this is a described module.
func (d Definition) IsDescribed() bool { return d.Engine != nil }

func (d Definition) validateKind() error {
	switch {
	case d.Kind != "" && d.Kind != KindEngine:
		return fmt.Errorf("manifest: unknown kind %q", d.Kind)
	case d.IsEngine():
		// An engine runs what a described module gives it, with that module's
		// capabilities: it has none, no settings and no surfaces of its own.
		if d.ID != blueprint.EngineID {
			return fmt.Errorf("manifest: the only engine is %s", blueprint.EngineID)
		}
		if d.Engine != nil || len(d.Settings) > 0 || len(d.Surfaces) > 0 || len(d.Capabilities.NetworkHosts) > 0 ||
			d.Capabilities.NetworkRaw != nil || d.Capabilities.NetworkConfigured != nil || d.Capabilities.NetworkPublic != nil {
			return errors.New("manifest: an engine has no capabilities, settings or surfaces of its own")
		}
		if len(d.Formats) == 0 {
			return errors.New("manifest: an engine says the graph formats it reads")
		}
		for _, f := range d.Formats {
			if f < blueprint.MinFormat || f > blueprint.Format {
				return fmt.Errorf("manifest: graph format %d, this server reads %d to %d", f, blueprint.MinFormat, blueprint.Format)
			}
		}
	case d.Engine != nil:
		if d.Program != "" {
			return errors.New("manifest: a described module has an engine, not a program")
		}
		if d.Engine.ID != blueprint.EngineID {
			return fmt.Errorf("manifest: unknown engine %q", d.Engine.ID)
		}
		if d.Engine.Format < blueprint.MinFormat || d.Engine.Format > blueprint.Format {
			return fmt.Errorf("manifest: graph format %d, this server reads %d to %d", d.Engine.Format, blueprint.MinFormat, blueprint.Format)
		}
		if d.Capabilities.NetworkRaw != nil {
			return errors.New("manifest: a described module has no direct network access")
		}
		if len(d.Formats) > 0 {
			return errors.New("manifest: formats are an engine's")
		}
	case len(d.Formats) > 0:
		return errors.New("manifest: formats are an engine's")
	}
	return nil
}

// env is what the graph is checked against.
func (d Definition) env(assets []string) blueprint.Env {
	env := blueprint.Env{Settings: map[string]string{}, Surfaces: map[string]string{}, Assets: assets}
	for _, s := range d.Settings {
		env.Settings[s.Key] = string(s.Type)
	}
	for _, s := range d.Surfaces {
		env.Surfaces[s.Name] = s.Placement
	}
	return env
}

// LoadGraph reads a described module's graph from its folder, checks it against
// this manifest, and compares what it does with the capabilities declared. Nothing
// to do for another module.
func (d *Definition) LoadGraph(dir string) error {
	if d.Engine == nil {
		return nil
	}
	path := filepath.Join(dir, blueprint.GraphFile)
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("described module: %s is missing", blueprint.GraphFile)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("described module: %s must be a plain file", blueprint.GraphFile)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	g, b, err := blueprint.Parse(f)
	f.Close()
	if err != nil {
		return fmt.Errorf("graph: %w", err)
	}
	// The engine is chosen by the manifest's format: it must read the graph's.
	if g.Format > d.Engine.Format {
		return fmt.Errorf("graph: format %d, but the manifest asks an engine of format %d", g.Format, d.Engine.Format)
	}
	prog, err := blueprint.Check(g, d.env(listAssets(dir)))
	if err != nil {
		return fmt.Errorf("graph: %w", err)
	}
	if err := d.matches(&prog.Analysis); err != nil {
		return err
	}
	d.graph, d.analysis = b, &prog.Analysis
	return nil
}

// listAssets names the images of a module's assets folder.
func listAssets(dir string) []string {
	entries, err := os.ReadDir(filepath.Join(dir, assetsFolder))
	if err != nil {
		return []string{}
	}
	out := []string{}
	for _, e := range entries {
		if e.Type().IsRegular() && assetName.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// matches compares the capabilities found in the graph with those declared: the
// hosts, the setting that holds addresses. Neither more nor less: a module cannot
// hide a host, nor declare one for later.
func (d Definition) matches(a *blueprint.Analysis) error {
	declared := d.hosts()
	var problems []string
	// A graph names each host it calls: it never needs a suffix.
	for _, s := range d.suffixes() {
		problems = append(problems, "network_hosts declares *."+s+": a graph names its hosts")
	}
	for _, h := range a.Hosts {
		if !slices.Contains(declared, h) {
			problems = append(problems, "the graph calls "+h+", which network_hosts does not declare")
		}
	}
	for _, h := range declared {
		if !slices.Contains(a.Hosts, h) {
			problems = append(problems, "network_hosts declares "+h+", which the graph never calls")
		}
	}
	problems = append(problems, d.matchesFlows(a)...)
	if !slices.Equal(d.Roles, a.Roles) && !(len(d.Roles) == 0 && len(a.Roles) == 0) {
		problems = append(problems, fmt.Sprintf("roles says %v, the graph answers %v", d.Roles, a.Roles))
	}
	if (d.Capabilities.NetworkPublic != nil) != a.Public {
		problems = append(problems, fmt.Sprintf("network_public says %t, the graph %t", d.Capabilities.NetworkPublic != nil, a.Public))
	}
	if d.Capabilities.Storage != a.Storage {
		problems = append(problems, fmt.Sprintf("storage says %t, the graph %t", d.Capabilities.Storage, a.Storage))
	}
	if d.Capabilities.TimerMin != a.TimerMin {
		problems = append(problems, fmt.Sprintf("timer_min says %d, the graph's shortest timer is %d", d.Capabilities.TimerMin, a.TimerMin))
	}
	c := d.Capabilities.NetworkConfigured
	switch {
	case c == nil && a.ConfiguredSetting != "":
		problems = append(problems, "the graph calls the address of setting "+a.ConfiguredSetting+", which network_configured does not declare")
	case c != nil && c.Setting != a.ConfiguredSetting:
		problems = append(problems, "network_configured names setting "+c.Setting+", which the graph does not call")
	}
	if len(problems) > 0 {
		return &blueprint.Error{Code: blueprint.CodeManifest, Message: "the manifest does not say what the graph does: " + strings.Join(problems, "; ")}
	}
	return nil
}

// matchesFlows compares what each host receives, declared and found: the same,
// neither more nor less.
func (d Definition) matchesFlows(a *blueprint.Analysis) []string {
	found := map[string][]string{}
	for key, hosts := range a.SecretHosts {
		for _, h := range hosts {
			found[h] = append(found[h], "secret:"+key)
		}
	}
	for _, h := range a.Viewing {
		found[h] = append(found[h], Received)
	}
	for _, h := range a.Account {
		found[h] = append(found[h], blueprint.Account)
	}
	declared := map[string][]string{}
	for _, u := range d.Capabilities.NetworkHosts {
		declared[u.Host] = u.Receives
	}
	if c := d.Capabilities.NetworkConfigured; c != nil {
		declared["setting:"+c.Setting] = c.Receives
	}
	if pub := d.Capabilities.NetworkPublic; pub != nil {
		declared[blueprint.PublicHost] = pub.Receives
	}
	var problems []string
	for h, got := range found {
		for _, x := range got {
			if !slices.Contains(declared[h], x) {
				problems = append(problems, fmt.Sprintf("the graph may send %s to %s, which the manifest does not say", x, shownHost(h)))
			}
		}
	}
	for h, said := range declared {
		for _, x := range said {
			if !slices.Contains(found[h], x) {
				problems = append(problems, fmt.Sprintf("the manifest says %s receives %s, which the graph never sends", shownHost(h), x))
			}
		}
	}
	slices.Sort(problems)
	return problems
}

func shownHost(h string) string {
	if h == blueprint.PublicHost {
		return "any public address"
	}
	if k, ok := strings.CutPrefix(h, "setting:"); ok {
		return "the address of setting " + k
	}
	return h
}

// Analysis is what a described module's graph does, nil for another module.
func (d Definition) Analysis() *blueprint.Analysis { return d.analysis }

// described is what the engine receives in the welcome.
func (d Definition) described() *protocol.Described {
	env := d.env(nil)
	return &protocol.Described{Module: d.ID, Version: d.Version, Graph: d.graph, Settings: env.Settings, Surfaces: env.Surfaces}
}

// readManifest reads a folder's manifest, whatever it describes.
func readManifest(dir string) (Definition, error) {
	path := filepath.Join(dir, ManifestFile)
	// Not a pipe, which would hold the server's start up, nor a link out.
	if info, err := os.Lstat(path); err != nil {
		return Definition{}, err
	} else if !info.Mode().IsRegular() {
		return Definition{}, errors.New("the manifest must be a plain file")
	}
	f, err := os.Open(path)
	if err != nil {
		return Definition{}, err
	}
	defer f.Close()
	return ParseDefinition(io.Reader(f))
}

// ReadModule reads a module's folder: its manifest, and a described module's graph.
func ReadModule(dir string) (Definition, error) {
	d, err := readManifest(dir)
	if err != nil {
		return d, err
	}
	return d, d.LoadGraph(dir)
}

// processes are what the catalogue shows as run: the program, the engine on behalf
// of a described module, nothing for an engine.
func (d Definition) processes() []string {
	switch {
	case d.IsEngine():
		return []string{}
	case d.Engine != nil:
		return []string{d.Engine.ID}
	}
	return []string{d.Program}
}

const noEngine = "le moteur des modules décrits (engine.blueprint) n'est pas installé : installez-le depuis le dépôt officiel"

// engine finds this described module's engine, nil when none is installed.
func (m *Module) engine() *Engine {
	if m.def.Engine == nil || m.o.Engines == nil {
		return nil
	}
	return m.o.Engines(m.def.Engine.ID, m.def.Engine.Format)
}

// program gives what to start: the module's program, or its engine with the
// engine's own check before the module's.
func (m *Module) program() (execDir, path string, before func() error, err error) {
	if !m.def.IsDescribed() {
		return m.execDir, filepath.Join(m.execDir, m.def.Program), m.o.BeforeStart, nil
	}
	e := m.engine()
	if e == nil {
		return "", "", nil, errors.New(noEngine)
	}
	own := m.o.BeforeStart
	return e.ExecDir, filepath.Join(e.ExecDir, e.Program), func() error {
		if e.Verify != nil {
			if err := e.Verify(); err != nil {
				return fmt.Errorf("moteur : %w", err)
			}
		}
		if own != nil {
			return own()
		}
		return nil
	}, nil
}

// BlueprintEnv is what a graph is checked against: this manifest's settings and
// surfaces, and the images in dir's assets ("" leaves them unchecked).
func (d Definition) BlueprintEnv(dir string) blueprint.Env {
	if dir == "" {
		return d.env(nil)
	}
	return d.env(listAssets(dir))
}

// Matches says whether the manifest declares what the graph does.
func (d Definition) Matches(a *blueprint.Analysis) error { return d.matches(a) }
