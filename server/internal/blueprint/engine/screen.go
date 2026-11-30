package engine

import (
	"fmt"

	"protoflix/server/internal/blueprint"
)

// A screen drawn in the designer (ADR 0037), filled with the values « Donner les
// valeurs de l'écran » received. Each kind of widget is written as its interface
// card writes its block: the same specs (write, rows, formField, image, action),
// limits and tones. The server checks the page again.

// screenAnswer is the page of « Donner les valeurs de l'écran ».
func (r *run) screenAnswer(fr *frame, n *blueprint.CNode) (map[string]any, error) {
	s := r.e.prog.Screens[n.Cfg.Str("surface")]
	if s == nil {
		return nil, fail(n, "no screen %q", n.Cfg.Str("surface"))
	}
	scope := map[string]any{}
	for i, in := range n.Ins {
		v, err := r.input(fr, n, i)
		if err != nil {
			return nil, err
		}
		scope[in.Name] = v
	}
	blocks, err := r.widgets(s.Blocks, scope)
	if err != nil {
		return nil, fail(n, "%v", err)
	}
	page := obj{"blocks": jsonBlocks(blocks)}
	if s.Title != nil {
		if t := textOf(r.value(s.Title, scope)); t != "" {
			page["title"] = cut(t, limTitle)
		}
	}
	return page, nil
}

// tick counts a widget against the run's budget, as a card is.
func (r *run) tick() error {
	r.steps++
	if r.steps > r.lim.Steps {
		return budget("more than %d steps: the screen repeats too much", r.lim.Steps)
	}
	if r.steps%32 == 0 {
		if err := r.ctx.Err(); err != nil {
			return budget("out of time")
		}
	}
	return nil
}

// read gives a bound value: a value of the screen or an element, and maybe one of its fields.
func read(b *blueprint.CBind, scope map[string]any) any {
	v := scope[b.Name]
	if b.Field == "" {
		return v
	}
	switch x := v.(type) {
	case blueprint.Rec:
		return x[b.Field]
	case blueprint.JSONValue:
		if m, ok := x.V.(map[string]any); ok {
			return blueprint.FromJSON(m[b.Field])
		}
	}
	return nil
}

// value gives a property's value: written (in the person's language) or bound.
func (r *run) value(p *blueprint.CProp, scope map[string]any) any {
	if p.Bind != nil {
		return read(p.Bind, scope)
	}
	if t, ok := p.Literal.(blueprint.I18n); ok {
		return t.Pick(r.locale)
	}
	return p.Literal
}

// each gives the scopes a widget is made in: one, or one per element of its list.
func (r *run) each(w *blueprint.CWidget, scope map[string]any) ([]map[string]any, error) {
	if w.Over == nil {
		return []map[string]any{scope}, nil
	}
	var l blueprint.List
	switch x := read(w.Over, scope).(type) {
	case blueprint.List:
		l = x
	case blueprint.JSONValue:
		l, _ = blueprint.FromJSON(x.V).(blueprint.List)
	case nil:
	default:
		return nil, fmt.Errorf("%s: %s is not a list", w.ID, w.Over.Name)
	}
	if len(l) > limItems {
		l = l[:limItems]
	}
	out := make([]map[string]any, 0, len(l))
	for _, e := range l {
		inner := make(map[string]any, len(scope)+1)
		for k, v := range scope {
			inner[k] = v
		}
		inner[w.As] = e
		out = append(out, inner)
	}
	return out, nil
}

// widgetRecord writes a widget's properties as its card's record: what write, image and action read.
func (r *run) widgetRecord(w *blueprint.CWidget, scope map[string]any) blueprint.Rec {
	rec := blueprint.Rec{}
	for _, p := range w.Spec.Props {
		cp := w.Props[p.Name]
		if cp == nil {
			continue
		}
		switch {
		case cp.Image != nil:
			if cp.Image.Asset != "" {
				rec[p.Name] = blueprint.Rec{"asset": cp.Image.Asset}
			} else if id := textOf(read(cp.Image.Item, scope)); id != "" {
				rec[p.Name] = blueprint.Rec{"item_id": blueprint.ItemID(id)}
			}
		case cp.Action != nil:
			a := cp.Action
			act := blueprint.Rec{"type": a.Type}
			switch a.Type {
			case "invoke":
				act["action"] = a.Name
				if a.Destructive {
					act["destructive"] = true
				}
				if a.Confirm != nil {
					act["confirm"] = textOf(r.value(a.Confirm, scope))
				}
			case "open_surface":
				act["surface"] = a.Name
			default:
				act["item_id"] = blueprint.ItemID(textOf(read(a.Item, scope)))
			}
			if a.Params != nil {
				if m, ok := read(a.Params, scope).(blueprint.Rec); ok {
					act["params"] = m
				}
			}
			rec[p.Name] = act
		default:
			v := r.value(cp, scope)
			if v == nil {
				continue
			}
			switch p.Kind {
			case "text":
				v = textOf(v)
			case "number":
				f, ok := v.(float64)
				if !ok {
					continue
				}
				v = f
			case "bool":
				b, ok := v.(bool)
				if !ok {
					continue
				}
				v = b
			}
			rec[p.Name] = v
		}
	}
	return rec
}

// shown says whether a widget shows: its visibility's value is set (yes, a text
// or a list not empty, a number not zero), or not set when it is reversed.
func shown(w *blueprint.CWidget, scope map[string]any) bool {
	if w.Visible == nil {
		return true
	}
	return set(read(w.Visible, scope)) != w.Hide
}

func set(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case int64:
		return x != 0
	case int:
		return x != 0
	case blueprint.List:
		return len(x) > 0
	case blueprint.Rec:
		return len(x) > 0
	case blueprint.ItemID:
		return x != ""
	case blueprint.JSONValue:
		return set(blueprint.FromJSON(x.V))
	}
	return true
}

// elements makes the records of a container's children, each repeated as asked.
func (r *run) elements(ws []*blueprint.CWidget, scope map[string]any) (blueprint.List, error) {
	var out blueprint.List
	for _, w := range ws {
		scopes, err := r.each(w, scope)
		if err != nil {
			return nil, err
		}
		for _, s := range scopes {
			if err := r.tick(); err != nil {
				return nil, err
			}
			if !shown(w, s) {
				continue
			}
			rec := r.widgetRecord(w, s)
			if w.Spec.Kind == "field" && len(w.Children) > 0 {
				ch, err := r.elements(w.Children, s)
				if err != nil {
					return nil, err
				}
				rec["choices"] = ch
			}
			out = append(out, rec)
		}
	}
	return out, nil
}

// widgets makes the blocks of a screen, or of a section.
func (r *run) widgets(ws []*blueprint.CWidget, scope map[string]any) (blueprint.BlockList, error) {
	out := blueprint.BlockList{}
	for _, w := range ws {
		if err := r.tick(); err != nil {
			return nil, err
		}
		if !shown(w, scope) {
			continue
		}
		b, err := r.widget(w, scope)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", w.ID, err)
		}
		out = append(out, b)
	}
	return out, nil
}

func (r *run) widget(w *blueprint.CWidget, scope map[string]any) (obj, error) {
	f := r.widgetRecord(w, scope)
	text := func(k string, limit int) (string, bool) {
		s, ok := f[k].(string)
		return cut(s, limit), ok && s != ""
	}
	switch w.Spec.Kind {
	case "section":
		inner, err := r.widgets(w.Children, scope)
		if err != nil {
			return nil, err
		}
		b := obj{"type": "section", "blocks": jsonBlocks(inner)}
		if t, ok := text("title", limTitle); ok {
			b["title"] = t
		}
		if t, ok := text("subtitle", limShort); ok {
			b["subtitle"] = t
		}
		return b, nil
	case "text":
		t, _ := text("text", limText)
		return obj{"type": "text", "text": t}, nil
	case "notice":
		t, _ := text("text", limText)
		b := obj{"type": "notice", "text": t}
		if v, ok := f["tone"]; ok {
			tn, err := tone(v)
			if err != nil {
				return nil, err
			}
			b["tone"] = tn
		}
		return b, nil
	case "empty":
		t, _ := text("title", limTitle)
		b := obj{"type": "empty", "title": t}
		if s, ok := text("text", limText); ok {
			b["text"] = s
		}
		return b, nil
	}
	els, err := r.elements(w.Children, scope)
	if err != nil {
		return nil, err
	}
	switch w.Spec.Kind {
	case "list":
		items, err := rows(els, rowSpec, "row", limItems, true)
		if err != nil {
			return nil, err
		}
		return obj{"type": "list", "items": items}, nil
	case "cards":
		items, err := rows(els, cardSpec, "card", limItems, true)
		if err != nil {
			return nil, err
		}
		return obj{"type": "cards", "shape": f["shape"], "items": items}, nil
	case "stats":
		items, err := rows(els, statSpec, "figure", limSmall, false)
		if err != nil {
			return nil, err
		}
		return obj{"type": "stats", "items": items}, nil
	case "actions":
		items, err := rows(els, buttonSpec, "button", limSmall, false)
		if err != nil {
			return nil, err
		}
		return obj{"type": "actions", "items": items}, nil
	case "form":
		if len(els) == 0 || len(els) > 20 {
			return nil, fmt.Errorf("a form has from 1 to 20 fields")
		}
		fields := make([]any, 0, len(els))
		for i, e := range els {
			rec := e.(blueprint.Rec)
			for _, k := range []string{"min", "max", "max_length"} {
				if v, ok := rec[k].(float64); ok {
					rec[k] = v
				}
			}
			ff, err := formField(rec)
			if err != nil {
				return nil, fmt.Errorf("field %d: %v", i+1, err)
			}
			fields = append(fields, ff)
		}
		label, _ := text("submit_label", limLabel)
		a, err := action(f["submit_action"])
		if err != nil {
			return nil, err
		}
		return obj{"type": "form", "id": f["id"], "fields": fields, "submit": obj{"label": label, "action": a}}, nil
	}
	return nil, fmt.Errorf("no widget %q", w.Spec.Kind)
}
