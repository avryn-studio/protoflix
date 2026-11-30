// Package build writes graphs from Go, for the examples and the tests: what the
// editor will do from a canvas. Its graphs go through the same checks as any.
package build

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"protoflix/server/internal/blueprint"
)

// M is a configuration or a set of values.
type M = map[string]any

// B builds a graph, or a function of it.
type B struct {
	g     *blueprint.Graph
	nodes *[]blueprint.Node
	links *[]blueprint.Link
	ids   map[string]bool
	x     float64
}

// New starts a graph.
func New() *B {
	// Format 1 until a screen is drawn (Screen): the oldest engine that can run it.
	g := &blueprint.Graph{Format: blueprint.MinFormat, Nodes: []blueprint.Node{}, Links: []blueprint.Link{}}
	return &B{g: g, nodes: &g.Nodes, links: &g.Links, ids: map[string]bool{}}
}

func raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func raws(m M) map[string]json.RawMessage {
	if len(m) == 0 {
		return nil
	}
	out := map[string]json.RawMessage{}
	for k, v := range m {
		out[k] = raw(v)
	}
	return out
}

// N adds a card. Values whose input is "←node.pin" are links instead.
func (b *B) N(id, card string, cfg M, values M) string {
	if b.ids[id] {
		panic("build: card " + id + " twice")
	}
	b.ids[id] = true
	lit := M{}
	names := make([]string, 0, len(values))
	for k := range values {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		v := values[k]
		if s, ok := v.(string); ok && strings.HasPrefix(s, "←") {
			b.L(strings.TrimPrefix(s, "←"), id+"."+k)
			continue
		}
		lit[k] = v
	}
	at := [2]float64{b.x, float64(len(*b.nodes)%12) * 120}
	b.x += 40
	*b.nodes = append(*b.nodes, blueprint.Node{ID: id, Card: card, Config: raws(cfg), Values: raws(lit), At: &at})
	return id
}

// L links an output to an input, both "node.pin".
func (b *B) L(from, to string) {
	*b.links = append(*b.links, blueprint.Link{From: from, To: to})
}

// Then links cards one after the other by execution: "a", "b.true", "c" runs a,
// then b, then c on b's true output. A bare id leaves by "then".
func (b *B) Then(steps ...string) {
	for i := 0; i+1 < len(steps); i++ {
		from := steps[i]
		if !strings.Contains(from, ".") {
			from += ".then"
		}
		to, _, _ := strings.Cut(steps[i+1], ".")
		b.L(from, to+".exec")
	}
}

// Var declares a variable.
func (b *B) Var(name, typ, scope string, def any) {
	v := blueprint.Variable{Name: name, Type: typ, Scope: scope}
	if def != nil {
		v.Default = raw(def)
	}
	b.g.Variables = append(b.g.Variables, v)
}

// Func adds a function, built by body.
func (b *B) Func(name string, in, out []blueprint.Param, body func(f *B)) {
	b.g.Functions = append(b.g.Functions, blueprint.Function{Name: name, Inputs: in, Outputs: out,
		Nodes: []blueprint.Node{}, Links: []blueprint.Link{}})
	f := &b.g.Functions[len(b.g.Functions)-1]
	sub := &B{g: b.g, nodes: &f.Nodes, links: &f.Links, ids: map[string]bool{}}
	body(sub)
	// Appending to b.g.Functions may have moved f: write back what was built.
	b.g.Functions[len(b.g.Functions)-1] = *f
}

// P is a parameter.
func P(name, typ string) blueprint.Param { return blueprint.Param{Name: name, Type: typ} }

// T is a text in French and English.
func T(fr, en string) M { return M{"fr": fr, "en": en} }

// Screen draws the layout of a surface (ADR 0037): the graph becomes format 2.
func (b *B) Screen(surface string, s blueprint.Screen) {
	if b.g.Screens == nil {
		b.g.Screens = map[string]blueprint.Screen{}
	}
	b.g.Screens[surface] = s
	b.g.Format = 2
}

// Graph gives the graph.
func (b *B) Graph() *blueprint.Graph { return b.g }

// JSON gives graph.json, indented.
func (b *B) JSON() []byte {
	out, err := json.MarshalIndent(b.g, "", "  ")
	if err != nil {
		panic(fmt.Sprint("build: ", err))
	}
	return append(out, '\n')
}
