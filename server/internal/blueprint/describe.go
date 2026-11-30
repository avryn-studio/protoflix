package blueprint

import (
	"errors"
	"slices"
)

// What the editor needs of a graph being written: the pins of every card, even
// when the graph as a whole does not pass yet, and the first reason it does not.

// NodeInfo is one card's pins, or why they cannot be known.
type NodeInfo struct {
	Inputs   []Pin    `json:"inputs"`
	Outputs  []Pin    `json:"outputs"`
	ExecOuts []string `json:"exec_outputs"`
	Exec     bool     `json:"exec"` // it has an execution input
	Error    *Error   `json:"error,omitempty"`
}

// lists gives empty lists rather than none: the editor reads them as lists.
func (i NodeInfo) lists() NodeInfo {
	if i.Inputs == nil {
		i.Inputs = []Pin{}
	}
	if i.Outputs == nil {
		i.Outputs = []Pin{}
	}
	if i.ExecOuts == nil {
		i.ExecOuts = []string{}
	}
	return i
}

// Description is a graph seen by the editor.
type Description struct {
	// Nodes by function ("" for the main graph), then by card id.
	Nodes map[string]map[string]NodeInfo `json:"nodes"`
	// Error is the first reason the graph is refused; nil when it passes.
	Error    *Error    `json:"error,omitempty"`
	Analysis *Analysis `json:"analysis,omitempty"`
}

// Describe checks a graph and gives each card's pins. Once the graph passes, the
// pins carry their bound types; before, each card is read on its own.
func Describe(g *Graph, env Env) Description {
	d := Description{Nodes: map[string]map[string]NodeInfo{}}
	prog, err := Check(g, env)
	if err == nil {
		d.Analysis = &prog.Analysis
		units := []*Unit{prog.Main}
		for _, f := range g.Functions {
			units = append(units, prog.Functions[f.Name])
		}
		for _, u := range units {
			m := map[string]NodeInfo{}
			for _, n := range u.Nodes {
				info := NodeInfo{Outputs: n.Outs, ExecOuts: n.ExecOuts, Exec: !n.Card.Pure && !n.Card.Event}
				for _, in := range n.Ins {
					info.Inputs = append(info.Inputs, in.Pin)
				}
				m[n.ID] = info.lists()
			}
			d.Nodes[u.Name] = m
		}
		return d
	}
	var be *Error
	if !errors.As(err, &be) {
		be = &Error{Code: CodeSyntax, Message: err.Error()}
	}
	d.Error = be
	// Card by card: what can be read of each.
	c := &checker{g: g, env: &env, prog: &Program{Variables: map[string]*CVar{}, Functions: map[string]*Unit{}}}
	_ = c.variables()
	_ = c.functions()
	_ = c.screens()
	read := func(unit *Unit, nodes []Node) map[string]NodeInfo {
		m := map[string]NodeInfo{}
		for i := range nodes {
			n := &nodes[i]
			info := NodeInfo{}
			card := cards[n.Card]
			if card == nil {
				info.Error = &Error{Code: CodeUnknownCard, Node: n.ID, Message: "no card " + n.Card}
				m[n.ID] = info.lists()
				continue
			}
			info.Exec = !card.Pure && !card.Event
			cfg, err := parseConfig(card, n.Config)
			if err != nil {
				info.Error = &Error{Code: CodeConfig, Node: n.ID, Message: err.Error()}
				m[n.ID] = info.lists()
				continue
			}
			ins, outs, execOuts := card.Inputs, card.Outputs, card.ExecOuts
			if card.pins != nil {
				if ins, outs, execOuts, err = card.pins(&nodeCheck{node: n, cfg: cfg, env: &env, prog: c.prog, unit: unit}); err != nil {
					info.Error = &Error{Code: pinError(err), Node: n.ID, Message: err.Error()}
				}
			}
			info.Inputs, info.Outputs, info.ExecOuts = slices.Clone(ins), slices.Clone(outs), execOuts
			m[n.ID] = info.lists()
		}
		return m
	}
	d.Nodes[""] = read(&Unit{}, g.Nodes)
	for _, f := range g.Functions {
		u := c.prog.Functions[f.Name]
		if u == nil {
			u = &Unit{Name: f.Name}
		}
		d.Nodes[f.Name] = read(u, f.Nodes)
	}
	if be.Node != "" {
		if m := d.Nodes[be.Function]; m != nil {
			if info, ok := m[be.Node]; ok && info.Error == nil {
				info.Error = be
				m[be.Node] = info
			}
		}
	}
	return d
}
