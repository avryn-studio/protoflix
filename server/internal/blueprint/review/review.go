// Package review is the automatic review of a described module submitted for the
// community catalogue (ADR 0038, lot 7): the same in the editor, in pfrepo and in
// the submission service. It never contacts anything unless asked to resolve
// the hosts, runs each surface offline within the engine's budgets, and writes
// the reviewer's sheet: what the module contacts and why, what it shows, what it
// keeps, and its logic event by event.
package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/engine"
	"protoflix/server/internal/modules/external"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/modules/repo"
	"protoflix/server/internal/surfaces"
)

// Levels of a finding: "block" refuses the module; "warn" asks the reviewer to
// look; "info" only tells.
const (
	Block = "block"
	Warn  = "warn"
	Info  = "info"
)

// Finding is one result of the review.
type Finding struct {
	Rule     string `json:"rule"`
	Level    string `json:"level"`
	Message  string `json:"message"`
	Function string `json:"function,omitempty"`
	Node     string `json:"node,omitempty"`
}

// Report is the review of one module.
type Report struct {
	Module   string    `json:"module"`
	Version  string    `json:"version"`
	Name     string    `json:"name"`
	Passed   bool      `json:"passed"`
	Findings []Finding `json:"findings"`
	Sheet    *Sheet    `json:"sheet,omitempty"`
}

// Sheet is what the reviewer reads before deciding.
type Sheet struct {
	Description string         `json:"description"`
	Category    string         `json:"category"`
	Contacts    []Contact      `json:"contacts"`
	Secrets     []string       `json:"secrets"`
	Settings    []SettingLine  `json:"settings"`
	Surfaces    []SurfaceLine  `json:"surfaces"`
	Storage     bool           `json:"storage"`
	TimerMin    int            `json:"timer_min,omitempty"`
	Images      []ImageLine    `json:"images"`
	Outline     []EventOutline `json:"outline"`
	// Screens drawn in the designer (format 2): their values and their widgets, line by line.
	Screens   []ScreenOutline `json:"screens,omitempty"`
	Cards     int             `json:"cards"`
	Functions int             `json:"functions"`
	Trials    []TrialLine     `json:"trials"`
}

// Contact is a host the module calls, or the address the administrator sets.
type Contact struct {
	Host       string `json:"host"`
	Why        string `json:"why"`
	Configured bool   `json:"configured,omitempty"`
	Resolves   *bool  `json:"resolves,omitempty"`
	// Receives is what may be sent there: "viewing", "secret:<key>".
	Receives []string `json:"receives,omitempty"`
}

// SettingLine is a setting the administrator fills.
type SettingLine struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Required bool   `json:"required,omitempty"`
}

// SurfaceLine is a place of the module in the clients.
type SurfaceLine struct {
	Name      string          `json:"name"`
	Placement string          `json:"placement"`
	Audience  string          `json:"audience"`
	Clients   map[string]bool `json:"clients"`
	Label     string          `json:"label"`
	Actions   []string        `json:"actions,omitempty"`
}

// ImageLine is an image of the module.
type ImageLine struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Type string `json:"type"`
}

// EventOutline is an event's thread, card after card, with what each does.
type EventOutline struct {
	Event string   `json:"event"`
	Kind  string   `json:"kind"`
	Steps []string `json:"steps"`
}

// TrialLine is a surface shown offline by the review.
type TrialLine struct {
	Surface string `json:"surface"`
	Shown   bool   `json:"shown"`
	Offline bool   `json:"offline,omitempty"` // it needs the network to show
	Steps   int    `json:"steps"`
	Error   string `json:"error,omitempty"`
}

// Options of a review.
type Options struct {
	// ResolveHosts looks each host up in the DNS: the only thing that leaves.
	ResolveHosts bool
	Resolver     *net.Resolver
}

const (
	maxPackage = 8 << 20 // a described module is a manifest, a graph and images
	maxImages  = 32
	maxImage   = 512 << 10
)

// File reviews a .pfmod file.
func File(ctx context.Context, path string, o Options) (*Report, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxPackage {
		return &Report{Findings: []Finding{{Rule: "package", Level: Block, Message: fmt.Sprintf("a described module of %d bytes at most", maxPackage)}}}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Archive(ctx, f, o)
}

// Archive reviews a module file read from r.
func Archive(ctx context.Context, r io.Reader, o Options) (*Report, error) {
	dir, err := os.MkdirTemp("", "pfmod-review-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := repo.Unpack(io.LimitReader(r, maxPackage+1), dir); err != nil {
		return &Report{Findings: []Finding{{Rule: "package", Level: Block, Message: err.Error()}}}, nil
	}
	return Dir(ctx, dir, o)
}

// Dir reviews an unpacked module.
func Dir(ctx context.Context, dir string, o Options) (*Report, error) {
	rep := &Report{Findings: []Finding{}}
	add := func(rule, level, format string, a ...any) {
		rep.Findings = append(rep.Findings, Finding{Rule: rule, Level: level, Message: fmt.Sprintf(format, a...)})
	}
	defer func() {
		rep.Passed = !slices.ContainsFunc(rep.Findings, func(f Finding) bool { return f.Level == Block })
	}()
	if _, err := os.Stat(filepath.Join(dir, "bin")); err == nil {
		add("program", Block, "a described module carries no program: bin/ must not be in the package")
	}
	d, err := external.ReadModule(dir)
	if err != nil {
		f := Finding{Rule: "format", Level: Block, Message: err.Error()}
		var be *blueprint.Error
		if errors.As(err, &be) {
			f.Rule, f.Message, f.Function, f.Node = "graph."+be.Code, be.Message, be.Function, be.Node
		}
		rep.Findings = append(rep.Findings, f)
		return rep, nil
	}
	rep.Module, rep.Version, rep.Name = d.ID, d.Version, d.Name
	if !d.IsDescribed() {
		add("described", Block, "only a described module, made of cards, goes to the community catalogue")
		return rep, nil
	}
	if !strings.HasPrefix(d.ID, "x.") {
		add("id", Block, "a community module has an id starting with x.: never an official one")
	}
	if strings.TrimSpace(d.Description) == "" {
		add("texts", Warn, "the module has no description: the administrator would not know what it does")
	}
	if d.Category == "acquisition" {
		add("content", Warn, "a module to acquire works: admitted only if the publisher validates it himself (ADR 0038, decision 6)")
	}
	b, err := os.ReadFile(filepath.Join(dir, blueprint.GraphFile))
	if err != nil {
		return nil, err
	}
	g, err := blueprint.ParseBytes(b)
	if err != nil {
		return nil, err
	}
	env := d.BlueprintEnv(dir)
	prog, err := blueprint.Check(g, env)
	if err != nil {
		return nil, err // ReadModule has checked it
	}
	sheet := &Sheet{Description: d.Description, Category: d.Category, Storage: prog.Analysis.Storage, TimerMin: prog.Analysis.TimerMin,
		Secrets: prog.Analysis.Secrets, Cards: prog.Analysis.Nodes, Functions: len(g.Functions),
		Contacts: []Contact{}, Settings: []SettingLine{}, Surfaces: []SurfaceLine{}, Images: []ImageLine{}, Outline: []EventOutline{}, Trials: []TrialLine{}}
	rep.Sheet = sheet
	for _, h := range d.Capabilities.NetworkHosts {
		c := Contact{Host: h.Host, Why: h.Why, Receives: h.Receives}
		if o.ResolveHosts {
			ok := resolves(ctx, o.Resolver, h.Host)
			c.Resolves = &ok
			if !ok {
				add("hosts", Warn, "%s does not resolve: the module could not reach it", h.Host)
			}
		}
		sheet.Contacts = append(sheet.Contacts, c)
	}
	if c := d.Capabilities.NetworkConfigured; c != nil {
		sheet.Contacts = append(sheet.Contacts, Contact{Host: c.Setting, Why: c.Why, Configured: true, Receives: c.Receives})
		add("network", Info, "it calls the address the administrator sets in %s, on the local network only if he ticks it", c.Setting)
	}
	for _, s := range d.Settings {
		sheet.Settings = append(sheet.Settings, SettingLine{Key: s.Key, Label: s.Label, Type: string(s.Type), Required: s.Required})
	}
	if len(prog.Analysis.Viewing) > 0 {
		add("viewing", Info, "what people watch may leave for %s: check that the description says so", strings.Join(prog.Analysis.Viewing, ", "))
	}
	if len(prog.Analysis.Secrets) > 0 {
		add("secrets", Info, "it reads the secrets %s: they can only go into a request's header or body", strings.Join(prog.Analysis.Secrets, ", "))
	}
	for _, s := range d.Surfaces {
		line := SurfaceLine{Name: s.Name, Placement: s.Placement, Audience: s.Audience, Clients: s.Clients, Label: s.Label["fr"]}
		for _, a := range prog.Analysis.Actions {
			if surface, action, _ := strings.Cut(a, "."); surface == s.Name {
				line.Actions = append(line.Actions, action)
			}
		}
		sheet.Surfaces = append(sheet.Surfaces, line)
	}
	images(dir, sheet, add, g)
	unreached(prog, rep)
	sheet.Outline = outline(prog)
	sheet.Screens = screensOf(prog)
	settings := map[string]any{}
	for _, s := range d.Settings {
		if s.Default != nil {
			settings[s.Key] = s.Default
		}
	}
	for _, s := range d.Surfaces {
		if Isolate {
			sheet.Trials = append(sheet.Trials, trialInChild(ctx, childIn{ID: d.ID, Graph: b, Env: env, Settings: settings, Surface: s.Name}, add))
		} else {
			sheet.Trials = append(sheet.Trials, trialOf(ctx, d.ID, settings, prog, s.Name, add))
		}
	}
	return rep, nil
}

func resolves(ctx context.Context, r *net.Resolver, host string) bool {
	if r == nil {
		r = net.DefaultResolver
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addrs, err := r.LookupHost(ctx, host)
	return err == nil && len(addrs) > 0
}

func images(dir string, sheet *Sheet, add func(rule, level, format string, a ...any), g *blueprint.Graph) {
	entries, _ := os.ReadDir(filepath.Join(dir, "assets"))
	if len(entries) > maxImages {
		add("images", Block, "%d images at most", maxImages)
	}
	used := map[string]bool{}
	for _, n := range allNodes(g) {
		if n.Card == "ui.image_asset" {
			var name string
			_ = jsonString(n.Config["name"], &name)
			used[name] = true
		}
	}
	// A drawn screen shows an image of the module as {"asset": …} (ADR 0037).
	var walk func(ws []blueprint.Widget)
	walk = func(ws []blueprint.Widget) {
		for _, w := range ws {
			if raw, ok := w.Props["image"]; ok {
				var img struct {
					Asset string `json:"asset"`
				}
				if json.Unmarshal(raw, &img) == nil && img.Asset != "" {
					used[img.Asset] = true
				}
			}
			walk(w.Children)
		}
	}
	for _, s := range g.Screens {
		walk(s.Blocks)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			add("images", Block, "%s is not a plain file", e.Name())
			continue
		}
		b, _ := os.ReadFile(filepath.Join(dir, "assets", e.Name()))
		kind := http.DetectContentType(b)
		line := ImageLine{Name: e.Name(), Size: info.Size(), Type: kind}
		sheet.Images = append(sheet.Images, line)
		switch {
		case info.Size() > maxImage:
			add("images", Block, "%s is over %d bytes", e.Name(), maxImage)
		case !slices.Contains([]string{"image/png", "image/jpeg", "image/webp"}, kind):
			add("images", Block, "%s is not a PNG, JPEG or WebP image by its content", e.Name())
		case !used[e.Name()]:
			add("images", Warn, "%s is in the package but no card shows it", e.Name())
		}
	}
}

func allNodes(g *blueprint.Graph) []blueprint.Node {
	out := slices.Clone(g.Nodes)
	for _, f := range g.Functions {
		out = append(out, f.Nodes...)
	}
	return out
}

// unreached warns of cards with effects that no event runs: written and left.
func unreached(prog *blueprint.Program, rep *Report) {
	units := []*blueprint.Unit{prog.Main}
	for _, f := range prog.Functions {
		units = append(units, f)
	}
	for _, u := range units {
		seen := map[*blueprint.CNode]bool{}
		var walk func(n *blueprint.CNode)
		walk = func(n *blueprint.CNode) {
			if n == nil || seen[n] {
				return
			}
			seen[n] = true
			for _, x := range n.Next {
				walk(x)
			}
		}
		for _, n := range u.Nodes {
			if n.Card.Event {
				walk(n)
			}
		}
		for _, n := range u.Nodes {
			if !n.Card.Pure && !seen[n] {
				rep.Findings = append(rep.Findings, Finding{Rule: "unreached", Level: Warn, Function: u.Name, Node: n.ID,
					Message: fmt.Sprintf("card %s (%s) is run by no event", n.ID, n.Card.Kind)})
			}
		}
	}
}

// outline lists each event's cards in the order they run, saying what each does.
func outline(prog *blueprint.Program) []EventOutline {
	var out []EventOutline
	var starts []*blueprint.CNode
	for _, n := range prog.Main.Nodes {
		if n.Card.Event {
			starts = append(starts, n)
		}
	}
	names := make([]string, 0, len(prog.Functions))
	for name := range prog.Functions {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		starts = append(starts, prog.Functions[name].Entry)
	}
	for _, ev := range starts {
		o := EventOutline{Event: ev.ID, Kind: ev.Card.Kind}
		if ev.Card.Kind == "function.entry" {
			o.Kind = "fonction"
			for name, f := range prog.Functions {
				if f.Entry == ev {
					o.Kind += " " + name
				}
			}
		}
		if s := ev.Cfg.Str("surface"); s != "" {
			o.Kind += " " + s
			if a := ev.Cfg.Str("action"); a != "" {
				o.Kind += "." + a
			}
		}
		seen := map[*blueprint.CNode]bool{}
		var walk func(n *blueprint.CNode, depth int)
		walk = func(n *blueprint.CNode, depth int) {
			if n == nil || seen[n] || len(o.Steps) > 200 {
				return
			}
			seen[n] = true
			if n != ev {
				o.Steps = append(o.Steps, strings.Repeat("  ", depth)+describe(n))
			}
			for i, x := range n.Next {
				d := depth
				if len(n.ExecOuts) > 1 {
					o.Steps = append(o.Steps, strings.Repeat("  ", depth+1)+"→ "+n.ExecOuts[i])
					d = depth + 2
				}
				walk(x, d)
			}
		}
		walk(ev, 0)
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out
}

// describe says what a card does, for a reviewer.
func describe(n *blueprint.CNode) string {
	label := n.Card.Label.Pick("fr")
	switch n.Card.Kind {
	case "http.request":
		r := n.Extra.(*blueprint.HTTPRequest)
		where := r.Host
		if where == "" {
			where = "l'adresse du réglage " + r.Setting
		}
		var path strings.Builder
		for _, p := range r.Parts {
			if p.Placeholder != "" {
				path.WriteString("{" + p.Placeholder + "}")
			} else {
				path.WriteString(p.Literal)
			}
		}
		s := fmt.Sprintf("%s : %s %s%s", label, r.Method, where, path.String())
		if len(r.Headers) > 0 {
			s += " (en-têtes : " + strings.Join(r.Headers, ", ") + ")"
		}
		return s
	case "store.set", "store.delete":
		return fmt.Sprintf("%s (%s)", label, scopeText(n.Cfg.Str("scope")))
	case "var.set":
		return fmt.Sprintf("%s %s (%s)", label, n.Var.Name, scopeText(n.Var.Scope))
	case "log.write":
		return fmt.Sprintf("%s (%s)", label, n.Cfg.Str("level"))
	case "function.call":
		return fmt.Sprintf("%s %s", label, n.Callee.Name)
	case "return.open_surface":
		return fmt.Sprintf("%s %s", label, n.Cfg.Str("surface"))
	case "return.check":
		return fmt.Sprintf("%s : %s", label, n.Cfg.Str("state"))
	}
	return label
}

func scopeText(scope string) string {
	switch scope {
	case blueprint.ScopeSubject:
		return "par personne"
	case blueprint.ScopeModule:
		return "pour tous"
	}
	return "le temps de l'exécution"
}

// offline answers no request: the review contacts nothing.
type offline struct {
	*engine.LocalSealer
	logs []string
}

var errOffline = errors.New("offline review")

func (o *offline) Fetch(context.Context, string, string, map[string][]string, []byte) (engine.Response, error) {
	return engine.Response{}, errOffline
}

func (o *offline) Log(level, message string) { o.logs = append(o.logs, level+": "+message) }

// trial shows a surface offline, with the settings' defaults, and checks the
// answer as the server would.
func trialOf(ctx context.Context, id string, settings map[string]any, prog *blueprint.Program, surface string, add func(rule, level, format string, a ...any)) TrialLine {
	line := TrialLine{Surface: surface}
	dir, err := os.MkdirTemp("", "pfmod-trial-*")
	if err != nil {
		line.Error = err.Error()
		return line
	}
	defer os.RemoveAll(dir)
	h := &offline{LocalSealer: engine.NewLocalSealer()}
	e := engine.New(prog, engine.Options{Host: h, Dir: dir, Trace: func(engine.Step) { line.Steps++ }})
	e.SetSettings(settings)
	out, err := e.Render(ctx, protocol.SurfaceRequest{Surface: surface, Locale: "fr", Audience: "member", Subject: "review-person-0001"})
	if err != nil {
		line.Error = protocol.Text(err.Error())
		switch {
		case strings.Contains(err.Error(), errOffline.Error()) || strings.Contains(err.Error(), "holds no address"):
			line.Offline = true
			add("trial", Info, "surface %s needs the network or its settings to show: try it on a server", surface)
		case strings.Contains(err.Error(), "more than") || strings.Contains(err.Error(), "out of time"):
			add("trial", Block, "surface %s goes over a budget: %s", surface, line.Error)
		default:
			add("trial", Warn, "surface %s fails offline: %s", surface, line.Error)
		}
		return line
	}
	raw, err := jsonMarshal(out)
	if err == nil {
		_, err = surfaces.Preview(id, raw, false, nil, nil)
	}
	if err != nil {
		add("trial", Block, "surface %s gives a page the server would refuse: %v", surface, err)
		line.Error = err.Error()
		return line
	}
	line.Shown = true
	return line
}

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

func jsonString(raw json.RawMessage, s *string) error { return json.Unmarshal(raw, s) }
