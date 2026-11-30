package blueprint

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Env is what the manifest says, against which the graph is checked: a graph
// reads only the settings it declares, and fills only its surfaces.
type Env struct {
	// Settings by key: bool, int, text, choice or secret.
	Settings map[string]string
	// Surfaces by name: their placement.
	Surfaces map[string]string
	// Assets are the images of the module; nil leaves them unchecked.
	Assets []string
}

// Analysis is what a graph may do, found from its cards rather than declared: what
// the server compares with the manifest, and shows before an installation.
type Analysis struct {
	// Hosts called, as written in the graph.
	Hosts []string `json:"hosts"`
	// ConfiguredSetting holds the addresses the administrator set, "" if none.
	ConfiguredSetting string `json:"configured_setting,omitempty"`
	// Settings read, and among them the secrets.
	Settings []string `json:"settings"`
	Secrets  []string `json:"secrets"`
	// Surfaces filled, and actions answered ("surface.action").
	Surfaces []string `json:"surfaces"`
	Actions  []string `json:"actions"`
	// Storage: the module keeps data, per person or for itself.
	Storage bool `json:"storage"`
	// TimerMin is the shortest interval of its timers, 0 without any.
	TimerMin int `json:"timer_min,omitempty"`
	// Check: the module answers the check itself.
	Check bool `json:"check"`
	// SecretHosts gives, for each secret read, the hosts it may be sent to
	// ("setting:<key>" for the address the administrator sets).
	SecretHosts map[string][]string `json:"secret_hosts,omitempty"`
	// Viewing lists the hosts that may receive what tells about a person's
	// viewing: the work shown, the position, a screen's parameters and answers,
	// what is kept per person.
	Viewing []string `json:"viewing,omitempty"`
	// Account lists the hosts that may receive the account a role is given.
	Account []string `json:"account,omitempty"`
	// Public: the graph reaches any public address (http.public).
	Public bool `json:"public,omitempty"`
	// Roles are the server's requests the graph answers, as a module in Go
	// would: "search".
	Roles []string `json:"roles,omitempty"`
	Nodes int      `json:"nodes"`
}

// Program is a graph once checked, ready to run.
type Program struct {
	Variables map[string]*CVar
	Functions map[string]*Unit
	Main      *Unit
	Analysis  Analysis
	// Screens are the layouts by surface (format 2).
	Screens map[string]*CScreen
}

// CVar is a variable once checked.
type CVar struct {
	Name    string
	Type    Type
	Scope   string
	Default any
}

// Unit is the main graph or a function.
type Unit struct {
	Name            string // "" for the main graph
	Inputs, Outputs []Param2
	Nodes           []*CNode
	Entry           *CNode // a function's entry
	byID            map[string]*CNode
}

// Param2 is a function's input or output once its type is read.
type Param2 struct {
	Name string
	Type Type
}

// CNode is a card once checked.
type CNode struct {
	ID       string
	Card     *Card
	Cfg      Config
	Ins      []Input
	Outs     []Pin
	ExecOuts []string
	Next     []*CNode // the card each execution output leads to, nil for none
	// Extra holds what the card prepared: a compiled expression, a request…
	Extra  any
	Callee *Unit // a function call's function
	Var    *CVar // a variable card's variable

	events []*CNode // the events (or entry) that reach it
}

// Input is an input pin with what fills it.
type Input struct {
	Pin
	From       *CNode // linked from this card's output FromOut
	FromOut    int
	Literal    any
	HasLiteral bool
}

// Out gives the index of an output pin, -1 if none.
func (n *CNode) Out(name string) int {
	return slices.IndexFunc(n.Outs, func(p Pin) bool { return p.Name == name })
}

// In gives the index of an input pin, -1 if none.
func (n *CNode) In(name string) int {
	return slices.IndexFunc(n.Ins, func(p Input) bool { return p.Name == name })
}

// nodeCheck is what a card's pins depend on.
type nodeCheck struct {
	node  *Node
	cfg   Config
	env   *Env
	prog  *Program
	unit  *Unit
	extra any
}

func (n *nodeCheck) variable() (*CVar, error) {
	v := n.prog.Variables[n.cfg.Str("name")]
	if v == nil {
		return nil, fmt.Errorf("no variable %q", n.cfg.Str("name"))
	}
	return v, nil
}

type checker struct {
	g    *Graph
	env  *Env
	prog *Program
	unit *Unit
}

func (c *checker) fail(code string, node string, format string, a ...any) *Error {
	fn := ""
	if c.unit != nil {
		fn = c.unit.Name
	}
	return &Error{Code: code, Message: fmt.Sprintf(format, a...), Function: fn, Node: node}
}

// Check reads a graph against its manifest, and says what it does.
func Check(g *Graph, env Env) (*Program, error) {
	c := &checker{g: g, env: &env, prog: &Program{Variables: map[string]*CVar{}, Functions: map[string]*Unit{}}}
	if err := c.limits(); err != nil {
		return nil, err
	}
	if err := c.variables(); err != nil {
		return nil, err
	}
	if err := c.functions(); err != nil {
		return nil, err
	}
	if err := c.vias(); err != nil {
		return nil, err
	}
	if err := c.screens(); err != nil {
		return nil, err
	}
	c.prog.Main = &Unit{byID: map[string]*CNode{}}
	if err := c.compileUnit(c.prog.Main, g.Nodes, g.Links); err != nil {
		return nil, err
	}
	for _, f := range g.Functions {
		if err := c.compileUnit(c.prog.Functions[f.Name], f.Nodes, f.Links); err != nil {
			return nil, err
		}
	}
	c.unit = nil
	if err := c.calls(); err != nil {
		return nil, err
	}
	if err := c.flow(); err != nil {
		return nil, err
	}
	if err := c.analyse(); err != nil {
		return nil, err
	}
	c.flows()
	if err := c.screenActions(); err != nil {
		return nil, err
	}
	return c.prog, nil
}

func (c *checker) limits() error {
	nodes, links, comments := len(c.g.Nodes), len(c.g.Links), len(c.g.Comments)
	for _, f := range c.g.Functions {
		nodes += len(f.Nodes)
		links += len(f.Links)
		comments += len(f.Comments)
	}
	all := append([]Comment{}, c.g.Comments...)
	for _, f := range c.g.Functions {
		all = append(all, f.Comments...)
	}
	switch {
	case nodes > MaxNodes:
		return c.fail(CodeTooLarge, "", "%d cards, %d at most", nodes, MaxNodes)
	case links > MaxLinks:
		return c.fail(CodeTooLarge, "", "%d links, %d at most", links, MaxLinks)
	case len(c.g.Functions) > MaxFunctions:
		return c.fail(CodeTooLarge, "", "%d functions at most", MaxFunctions)
	case len(c.g.Variables) > MaxVariables:
		return c.fail(CodeTooLarge, "", "%d variables at most", MaxVariables)
	case comments > MaxComments:
		return c.fail(CodeTooLarge, "", "%d comments at most", MaxComments)
	}
	for _, cm := range all {
		if len(cm.Text) > 2000 {
			return c.fail(CodeTooLarge, "", "a comment of 2000 bytes at most")
		}
	}
	c.prog.Analysis.Nodes = nodes
	return nil
}

func (c *checker) variables() error {
	for _, v := range c.g.Variables {
		if !namePattern.MatchString(v.Name) || c.prog.Variables[v.Name] != nil {
			return c.fail(CodeName, "", "bad or repeated variable name %q", v.Name)
		}
		t, err := ParseType(v.Type)
		if err != nil {
			return c.fail(CodeType, "", "variable %s: %v", v.Name, err)
		}
		if !slices.Contains([]string{ScopeRun, ScopeSession, ScopeSubject, ScopeModule}, v.Scope) {
			return c.fail(CodeConfig, "", "variable %s: scope is run, session, subject or module", v.Name)
		}
		// A session's memory stays in the engine, never on disk: a secret may stay
		// there. The module's may keep one too, sealed by the server, which alone
		// holds the key (a box's app token); never one per person.
		if v.Scope == ScopeSubject && t == Secret {
			return c.fail(CodeSecret, "", "variable %s: a secret is never kept per person", v.Name)
		}
		def := Zero(t)
		if len(v.Default) > 0 {
			if t == Secret {
				return c.fail(CodeSecret, "", "variable %s: a secret has no default", v.Name)
			}
			if def, err = ParseLiteral(t, v.Default); err != nil {
				return c.fail(CodeType, "", "variable %s: default: %v", v.Name, err)
			}
		}
		c.prog.Variables[v.Name] = &CVar{Name: v.Name, Type: t, Scope: v.Scope, Default: def}
	}
	return nil
}

func (c *checker) functions() error {
	for _, f := range c.g.Functions {
		if !namePattern.MatchString(f.Name) || c.prog.Functions[f.Name] != nil {
			return c.fail(CodeName, "", "bad or repeated function name %q", f.Name)
		}
		u := &Unit{Name: f.Name, byID: map[string]*CNode{}}
		read := func(ps []Param) ([]Param2, error) {
			var out []Param2
			seen := map[string]bool{}
			for _, p := range ps {
				if !namePattern.MatchString(p.Name) || seen[p.Name] || p.Name == "exec" {
					return nil, c.fail(CodeName, "", "function %s: bad or repeated parameter %q", f.Name, p.Name)
				}
				seen[p.Name] = true
				t, err := ParseType(p.Type)
				if err != nil {
					return nil, c.fail(CodeType, "", "function %s: %v", f.Name, err)
				}
				out = append(out, Param2{Name: p.Name, Type: t})
			}
			if len(out) > 16 {
				return nil, c.fail(CodeTooLarge, "", "function %s: 16 parameters at most", f.Name)
			}
			return out, nil
		}
		var err error
		if u.Inputs, err = read(f.Inputs); err != nil {
			return err
		}
		if u.Outputs, err = read(f.Outputs); err != nil {
			return err
		}
		c.prog.Functions[f.Name] = u
	}
	return nil
}

func pinError(err error) string {
	var h hostError
	var s secretError
	var st settingError
	switch {
	case errors.As(err, &h):
		return CodeHost
	case errors.As(err, &s):
		return CodeSecret
	case errors.As(err, &st):
		return CodeSetting
	}
	return CodeConfig
}

func (c *checker) compileUnit(u *Unit, nodes []Node, links []Link) error {
	c.unit = u
	// Cards and their pins.
	for i := range nodes {
		n := &nodes[i]
		if !idPattern.MatchString(n.ID) || u.byID[n.ID] != nil {
			return c.fail(CodeName, n.ID, "bad or repeated card id %q", n.ID)
		}
		card := cards[n.Card]
		if card == nil {
			return c.fail(CodeUnknownCard, n.ID, "no card %q in format %d", n.Card, Format)
		}
		inFunction := u.Name != ""
		if (card.Only == "main" && inFunction) || (card.Only == "function" && !inFunction) {
			return c.fail(CodeFlow, n.ID, "card %s cannot stand here", n.Card)
		}
		if len(n.Comment) > 500 {
			return c.fail(CodeTooLarge, n.ID, "a comment of 500 bytes at most")
		}
		cfg, err := parseConfig(card, n.Config)
		if err != nil {
			return c.fail(CodeConfig, n.ID, "%v", err)
		}
		nc := &nodeCheck{node: n, cfg: cfg, env: c.env, prog: c.prog, unit: u}
		ins, outs, execOuts := card.Inputs, card.Outputs, card.ExecOuts
		if card.pins != nil {
			if ins, outs, execOuts, err = card.pins(nc); err != nil {
				return c.fail(pinError(err), n.ID, "%v", err)
			}
		}
		cn := &CNode{ID: n.ID, Card: card, Cfg: cfg, Outs: slices.Clone(outs), ExecOuts: execOuts, Next: make([]*CNode, len(execOuts)), Extra: nc.extra}
		for _, p := range ins {
			cn.Ins = append(cn.Ins, Input{Pin: p, FromOut: -1})
		}
		switch card.Kind {
		case "function.call":
			cn.Callee = c.prog.Functions[cfg.Str("function")]
		case "var.get", "var.set":
			cn.Var, _ = nc.variable()
		case "function.entry":
			if u.Entry != nil {
				return c.fail(CodeFlow, n.ID, "a function has one entry")
			}
			u.Entry = cn
		}
		u.Nodes = append(u.Nodes, cn)
		u.byID[n.ID] = cn
	}
	if u.Name != "" && u.Entry == nil {
		return c.fail(CodeFlow, "", "the function has no entry card")
	}
	// Links.
	for _, lk := range links {
		fromID, fromPin, ok1 := splitPin(lk.From)
		toID, toPin, ok2 := splitPin(lk.To)
		if !ok1 || !ok2 {
			return c.fail(CodePin, "", "link %q → %q: write node.pin", lk.From, lk.To)
		}
		from, to := u.byID[fromID], u.byID[toID]
		if from == nil || to == nil {
			return c.fail(CodePin, "", "link %s → %s: no such card", lk.From, lk.To)
		}
		if toPin == "exec" {
			k := slices.Index(from.ExecOuts, fromPin)
			if k < 0 {
				return c.fail(CodePin, fromID, "no execution output %q", fromPin)
			}
			if to.Card.Pure || to.Card.Event {
				return c.fail(CodePin, toID, "this card has no execution input")
			}
			if from.Next[k] != nil {
				return c.fail(CodePin, fromID, "execution output %q leads to one card only: use a sequence", fromPin)
			}
			from.Next[k] = to
			continue
		}
		k := from.Out(fromPin)
		if k < 0 {
			if slices.Contains(from.ExecOuts, fromPin) {
				return c.fail(CodeType, fromID, "execution output %q goes to an exec input", fromPin)
			}
			return c.fail(CodePin, fromID, "no output %q", fromPin)
		}
		j := to.In(toPin)
		if j < 0 {
			return c.fail(CodePin, toID, "no input %q", toPin)
		}
		if to.Ins[j].From != nil {
			return c.fail(CodePin, toID, "input %q has two links", toPin)
		}
		to.Ins[j].From, to.Ins[j].FromOut = from, k
	}
	order, err := c.dataOrder(u)
	if err != nil {
		return err
	}
	byNode := map[*CNode]*Node{}
	for i := range nodes {
		byNode[u.byID[nodes[i].ID]] = &nodes[i]
	}
	for _, n := range order {
		if err := c.types(n, byNode[n]); err != nil {
			return err
		}
	}
	return c.execCycles(u)
}

// dataOrder sorts the cards so that each comes after those it reads, and refuses a
// loop of data links.
func (c *checker) dataOrder(u *Unit) ([]*CNode, error) {
	state := map[*CNode]int{} // 1 visiting, 2 done
	var order []*CNode
	var visit func(n *CNode) error
	visit = func(n *CNode) error {
		switch state[n] {
		case 1:
			return c.fail(CodeCycle, n.ID, "a loop of data links: a value cannot depend on itself")
		case 2:
			return nil
		}
		state[n] = 1
		for _, in := range n.Ins {
			if in.From != nil {
				if err := visit(in.From); err != nil {
					return err
				}
			}
		}
		state[n] = 2
		order = append(order, n)
		return nil
	}
	for _, n := range u.Nodes {
		if err := visit(n); err != nil {
			return nil, err
		}
	}
	return order, nil
}

// literalType guesses the type of a literal for a pin of type T.
func literalType(raw json.RawMessage) Type {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return ""
	}
	switch v.(type) {
	case bool:
		return Bool
	case float64:
		return Number
	case string:
		return Text
	case map[string]any:
		return Record
	}
	return ""
}

// types binds T, checks each link's types and reads the literals.
func (c *checker) types(n *CNode, node *Node) error {
	bound := Type(n.Cfg.Str("type"))
	if n.Card.Kind == "convert.to" || n.Card.Kind == "record.get" || n.Card.Kind == "store.get" {
		bound = "" // their type is their output's, already set
	}
	generic := false
	for _, in := range n.Ins {
		generic = generic || in.Type.generic()
	}
	for _, o := range n.Outs {
		generic = generic || o.Type.generic()
	}
	if generic {
		for _, in := range n.Ins {
			if in.From == nil || !in.Type.generic() {
				continue
			}
			src := in.From.Outs[in.FromOut].Type
			t := unify(in.Type, src)
			if t == "" {
				if src == Secret {
					return c.fail(CodeSecret, n.ID, "a secret cannot go into %q", in.Name)
				}
				return c.fail(CodeType, n.ID, "input %q takes %s, not %s", in.Name, in.Type, src)
			}
			if bound != "" && t != bound {
				return c.fail(CodeType, n.ID, "input %q is %s where %s is expected", in.Name, t, bound)
			}
			bound = t
		}
		if bound == "" {
			for _, in := range n.Ins {
				if raw, ok := node.Values[in.Name]; ok && in.Type == Var {
					bound = literalType(raw)
					break
				}
			}
		}
		if bound == "" {
			return c.fail(CodeType, n.ID, "the type of this card is unknown: link an input, or set its type")
		}
		for i := range n.Ins {
			n.Ins[i].Type = n.Ins[i].Type.bind(bound)
		}
		for i := range n.Outs {
			n.Outs[i].Type = n.Outs[i].Type.bind(bound)
		}
	}
	for k := range node.Values {
		j := n.In(k)
		if j < 0 {
			return c.fail(CodePin, n.ID, "a value for input %q, which this card does not have", k)
		}
		if n.Ins[j].From != nil {
			return c.fail(CodePin, n.ID, "input %q is linked and has a value", k)
		}
	}
	for i := range n.Ins {
		in := &n.Ins[i]
		if in.From != nil {
			src := in.From.Outs[in.FromOut].Type
			if !Assignable(src, in.Type) {
				if src.holdsSecret() {
					return c.fail(CodeSecret, n.ID, "a secret cannot go into %q: only into a request's header or body", in.Name)
				}
				return c.fail(CodeType, n.ID, "input %q takes %s, not %s", in.Name, in.Type, src)
			}
			continue
		}
		raw, ok := node.Values[in.Name]
		if !ok {
			if !in.Optional {
				return c.fail(CodeUnlinked, n.ID, "input %q needs a link or a value", in.Name)
			}
			continue
		}
		v, err := ParseLiteral(in.Type, raw)
		if err != nil {
			return c.fail(CodeType, n.ID, "value of %q: %v", in.Name, err)
		}
		in.Literal, in.HasLiteral = v, true
	}
	return nil
}

func (c *checker) execCycles(u *Unit) error {
	state := map[*CNode]int{}
	var visit func(n *CNode) error
	visit = func(n *CNode) error {
		switch state[n] {
		case 1:
			return c.fail(CodeCycle, n.ID, "a loop of execution links: only “for each” repeats, over a bounded list")
		case 2:
			return nil
		}
		state[n] = 1
		for _, next := range n.Next {
			if next != nil {
				if err := visit(next); err != nil {
					return err
				}
			}
		}
		state[n] = 2
		return nil
	}
	for _, n := range u.Nodes {
		if err := visit(n); err != nil {
			return err
		}
	}
	return nil
}

// calls refuses a function that calls itself, through others or not, and calls
// nested deeper than MaxCallDepth.
func (c *checker) calls() error {
	depth := map[*Unit]int{}
	state := map[*Unit]int{}
	var visit func(u *Unit) (int, error)
	visit = func(u *Unit) (int, error) {
		switch state[u] {
		case 1:
			return 0, &Error{Code: CodeRecursion, Function: u.Name, Message: "a function calls itself: it could never end"}
		case 2:
			return depth[u], nil
		}
		state[u] = 1
		d := 0
		for _, n := range u.Nodes {
			if n.Callee != nil {
				sub, err := visit(n.Callee)
				if err != nil {
					return 0, err
				}
				d = max(d, sub+1)
			}
		}
		state[u], depth[u] = 2, d
		return d, nil
	}
	units := []*Unit{c.prog.Main}
	for _, f := range c.g.Functions {
		units = append(units, c.prog.Functions[f.Name])
	}
	for _, u := range units {
		d, err := visit(u)
		if err != nil {
			return err
		}
		if d > MaxCallDepth {
			return &Error{Code: CodeRecursion, Function: u.Name, Message: fmt.Sprintf("functions nested %d deep, %d at most", d, MaxCallDepth)}
		}
	}
	return nil
}

// returns says which event each answer belongs to.
var returns = map[string]string{
	"return.page": "event.surface_render", "return.screen": "event.surface_render", "return.toast": "event.surface_action", "return.refresh": "event.surface_action",
	"return.open_surface": "event.surface_action", "return.open_item": "event.surface_action", "return.form": "event.surface_action",
	"return.check": "event.check", "return.results": "event.search",
	"return.transfer":       "event.transfer_add event.transfer_status",
	"return.debrid_account": "event.debrid_connect", "return.debrid_link": "event.debrid_unlock",
	"return.debrid_torrent": "event.debrid_submit event.debrid_torrent",
	"return.subtitles":      "event.subtitles_search", "return.subtitle_file": "event.subtitles_fetch",
	"return.metadata_candidates": "event.metadata_search", "return.metadata_details": "event.metadata_details",
	"return.metadata_season": "event.metadata_season", "return.metadata_found": "event.metadata_find",
	"return.metadata_images": "event.metadata_images", "return.metadata_image": "event.metadata_image",
	"return.metadata_videos": "event.metadata_videos", "return.downloads_route": "event.downloads_route",
	"return.music_releases": "event.music_search", "return.music_cover": "event.music_cover",
	"return.tv_channels": "event.tv_channels", "return.tv_recordings": "event.tv_recordings", "return.tv_recording": "event.tv_recording",
}

// flow marks what each event reaches, and checks that every answer and every value
// is where it can be.
func (c *checker) flow() error {
	units := []*Unit{c.prog.Main}
	for _, f := range c.g.Functions {
		units = append(units, c.prog.Functions[f.Name])
	}
	for _, u := range units {
		c.unit = u
		for _, start := range u.Nodes {
			if !start.Card.Event {
				continue
			}
			seen := map[*CNode]bool{}
			var walk func(n *CNode)
			walk = func(n *CNode) {
				if seen[n] {
					return
				}
				seen[n] = true
				n.events = append(n.events, start)
				for _, next := range n.Next {
					if next != nil {
						walk(next)
					}
				}
			}
			walk(start)
		}
		for _, n := range u.Nodes {
			if want, ok := returns[n.Card.Kind]; ok {
				for _, e := range n.events {
					if !slices.Contains(strings.Fields(want), e.Card.Kind) {
						return c.fail(CodeFlow, n.ID, "%s answers %s, not %s", n.Card.Kind, want, e.Card.Kind)
					}
				}
			}
			// A refusal answers a request of the server, and says it as its role does.
			if n.Card.Kind == "return.refusal" {
				for _, e := range n.events {
					role := RoleOfEvent(e.Card.Kind)
					if role == "" {
						return c.fail(CodeFlow, n.ID, "a refusal answers a request of the server (a role's event), not %s", e.Card.Kind)
					}
					if k := n.Cfg.Str("kind"); k != "" && RefusalCodes[role] != nil && RefusalCodes[role][k] == "" {
						return c.fail(CodeFlow, n.ID, "the %s role has no refusal %q", role, n.Cfg.Str("kind"))
					}
				}
			}
		}
		// A value from a card with effects exists only once that card has run: the
		// events that reach the reader must all reach it.
		sources := map[*CNode][]*CNode{}
		var feed func(n *CNode) []*CNode
		feed = func(n *CNode) []*CNode {
			if s, ok := sources[n]; ok {
				return s
			}
			var out []*CNode
			for _, in := range n.Ins {
				if in.From == nil {
					continue
				}
				if !in.From.Card.Pure {
					out = append(out, in.From)
				} else {
					out = append(out, feed(in.From)...)
				}
			}
			sources[n] = out
			return out
		}
		for _, n := range u.Nodes {
			if n.Card.Pure {
				continue
			}
			for _, s := range feed(n) {
				for _, e := range n.events {
					if !slices.Contains(s.events, e) {
						return c.fail(CodeFlow, n.ID, "it reads a value of %s, which has not run when %s starts it", s.ID, e.ID)
					}
				}
			}
		}
	}
	c.unit = nil
	return nil
}

func (c *checker) analyse() error {
	a := &c.prog.Analysis
	hosts, settings, secrets := map[string]bool{}, map[string]bool{}, map[string]bool{}
	renders, actions := map[string]bool{}, map[string]bool{}
	singles := map[string]bool{}
	timers := 0
	units := []*Unit{c.prog.Main}
	for _, f := range c.g.Functions {
		units = append(units, c.prog.Functions[f.Name])
	}
	surface := func(n *CNode, name string) error {
		if _, ok := c.env.Surfaces[name]; !ok {
			return c.fail(CodeSurface, n.ID, "the manifest has no surface %q", name)
		}
		return nil
	}
	for _, u := range units {
		c.unit = u
		for _, n := range u.Nodes {
			switch n.Card.Kind {
			case "event.surface_render":
				name := n.Cfg.Str("surface")
				if err := surface(n, name); err != nil {
					return err
				}
				if renders[name] {
					return c.fail(CodeEvent, n.ID, "surface %s is shown by two events", name)
				}
				renders[name] = true
			case "event.surface_action":
				name := n.Cfg.Str("surface") + "." + n.Cfg.Str("action")
				if err := surface(n, n.Cfg.Str("surface")); err != nil {
					return err
				}
				if actions[name] {
					return c.fail(CodeEvent, n.ID, "action %s is handled by two events", name)
				}
				actions[name] = true
			case "event.settings_changed", "event.check":
				if singles[n.Card.Kind] {
					return c.fail(CodeEvent, n.ID, "%s once at most", n.Card.Kind)
				}
				singles[n.Card.Kind] = true
				a.Check = a.Check || n.Card.Kind == "event.check"
			case "event.search", "event.transfer_add", "event.transfer_status", "event.debrid_connect", "event.debrid_unlock",
				"event.debrid_submit", "event.debrid_torrent", "event.subtitles_search", "event.subtitles_fetch",
				"event.metadata_search", "event.metadata_details", "event.metadata_season", "event.metadata_find", "event.metadata_images",
				"event.metadata_image", "event.metadata_videos", "event.downloads_route", "event.music_search", "event.music_cover", "event.tv_channels", "event.tv_recordings", "event.tv_recording":
				if singles[n.Card.Kind] {
					return c.fail(CodeEvent, n.ID, "%s once at most", n.Card.Kind)
				}
				singles[n.Card.Kind] = true
				if role := RoleOfEvent(n.Card.Kind); !slices.Contains(a.Roles, role) {
					a.Roles = append(a.Roles, role)
				}
			case "event.timer":
				if timers++; timers > 4 {
					return c.fail(CodeEvent, n.ID, "4 timers at most")
				}
				if m := n.Cfg.Int("every_min"); a.TimerMin == 0 || m < a.TimerMin {
					a.TimerMin = m
				}
			case "return.screen":
				// The values go to the screen of the surface shown.
				name := n.Cfg.Str("surface")
				for _, e := range n.events {
					if s := e.Cfg.Str("surface"); s != name {
						return c.fail(CodeFlow, n.ID, "it gives the values of screen %s, but surface %s is shown", name, s)
					}
				}
			case "return.open_surface", "ui.action_open_surface":
				if err := surface(n, n.Cfg.Str("surface")); err != nil {
					return err
				}
			case "settings.get":
				key := n.Cfg.Str("key")
				settings[key] = true
				if c.env.Settings[key] == "secret" {
					secrets[key] = true
				}
			case "ui.image_asset":
				if c.env.Assets != nil && !slices.Contains(c.env.Assets, n.Cfg.Str("name")) {
					return c.fail(CodeConfig, n.ID, "the module has no image %q", n.Cfg.Str("name"))
				}
			case "store.get", "store.set", "store.delete", "store.keys":
				a.Storage = true
			case "http.public":
				a.Public = true
			case "http.request":
				r := n.Extra.(*HTTPRequest)
				if r.Host != "" {
					hosts[r.Host] = true
					continue
				}
				if c.env.Settings[r.Setting] != "text" {
					return c.fail(CodeSetting, n.ID, "the addresses come from a text setting; the manifest has no text setting %q", r.Setting)
				}
				if a.ConfiguredSetting != "" && a.ConfiguredSetting != r.Setting {
					return c.fail(CodeHost, n.ID, "the addresses come from one setting only, here %s", a.ConfiguredSetting)
				}
				a.ConfiguredSetting = r.Setting
				settings[r.Setting] = true
			}
		}
	}
	c.unit = nil
	for _, v := range c.prog.Variables {
		// A session's memory is lost with the engine: nothing is kept.
		if v.Scope != ScopeRun && v.Scope != ScopeSession {
			a.Storage = true
		}
	}
	// A role is taken whole: the server makes every request it brings.
	for _, role := range a.Roles {
		for _, ev := range roleEventsOf(role) {
			if !singles[ev] {
				return &Error{Code: CodeEvent, Message: fmt.Sprintf("the %s role also needs the event %s: the server makes that request too", role, ev)}
			}
		}
	}
	if slices.Contains(a.Roles, RoleRecordings) && !slices.Contains(a.Roles, RoleTV) {
		return &Error{Code: CodeEvent, Message: "the recordings role goes with the tv role: they are a source's"}
	}
	sort.Strings(a.Roles)
	for name := range c.env.Surfaces {
		if !renders[name] {
			return &Error{Code: CodeSurface, Message: fmt.Sprintf("surface %s has no event to show it", name)}
		}
	}
	a.Hosts, a.Settings, a.Secrets, a.Surfaces, a.Actions = keys(hosts), keys(settings), keys(secrets), keys(renders), keys(actions)
	return nil
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Events gives the main graph's event cards of a kind.
func (p *Program) Events(kind string) []*CNode {
	var out []*CNode
	for _, n := range p.Main.Nodes {
		if n.Card.Kind == kind {
			out = append(out, n)
		}
	}
	return out
}

// vias checks the points wires pass through: format 2 only (an engine of format
// 1 would refuse the field), and a few per wire.
func (c *checker) vias() error {
	units := [][]Link{c.g.Links}
	for _, f := range c.g.Functions {
		units = append(units, f.Links)
	}
	for _, links := range units {
		for _, l := range links {
			if len(l.Via) == 0 {
				continue
			}
			if c.g.Format < 2 {
				return &Error{Code: CodeFormat, Message: "points on a wire need graph format 2"}
			}
			if len(l.Via) > MaxVia {
				return &Error{Code: CodeTooLarge, Message: fmt.Sprintf("%d points at most on a wire", MaxVia)}
			}
		}
	}
	return nil
}
