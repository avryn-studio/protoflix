package review

import (
	"fmt"
	"sort"
	"strings"

	"protoflix/server/internal/blueprint"
)

// ScreenOutline is a screen drawn in the designer (ADR 0037), for the reviewer.
type ScreenOutline struct {
	Surface string   `json:"surface"`
	Values  []string `json:"values"`
	// Lines are its widgets, indented by two spaces per level.
	Lines []string `json:"lines"`
}

func screensOf(p *blueprint.Program) []ScreenOutline {
	var out []ScreenOutline
	for name, s := range p.Screens {
		o := ScreenOutline{Surface: name}
		for _, v := range s.Values {
			o.Values = append(o.Values, fmt.Sprintf("%s (%s)", v.Name, v.Type))
		}
		var walk func(ws []*blueprint.CWidget, depth int)
		walk = func(ws []*blueprint.CWidget, depth int) {
			for _, w := range ws {
				o.Lines = append(o.Lines, strings.Repeat("  ", depth)+widgetLine(w))
				walk(w.Children, depth+1)
			}
		}
		walk(s.Blocks, 0)
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Surface < out[j].Surface })
	return out
}

// widgetLine says a widget in French: its kind, what it shows, where its values come from.
func widgetLine(w *blueprint.CWidget) string {
	line := w.Spec.Label["fr"]
	var parts []string
	for _, p := range w.Spec.Props {
		cp := w.Props[p.Name]
		if cp == nil {
			continue
		}
		switch {
		case cp.Bind != nil:
			parts = append(parts, fmt.Sprintf("%s ← %s", p.Label["fr"], bindText(cp.Bind)))
		case cp.Action != nil:
			parts = append(parts, fmt.Sprintf("%s : %s", p.Label["fr"], actionText(cp.Action)))
		case cp.Image != nil:
			if cp.Image.Asset != "" {
				parts = append(parts, fmt.Sprintf("image `%s`", cp.Image.Asset))
			} else {
				parts = append(parts, fmt.Sprintf("image de l'œuvre %s", bindText(cp.Image.Item)))
			}
		default:
			parts = append(parts, fmt.Sprintf("%s « %s »", p.Label["fr"], literalText(cp.Literal)))
		}
	}
	if len(parts) > 0 {
		line += " : " + strings.Join(parts, ", ")
	}
	if w.Over != nil {
		line += fmt.Sprintf(" — répété pour chaque élément de %s (%s)", bindText(w.Over), w.As)
	}
	return "- " + line
}

func bindText(b *blueprint.CBind) string {
	if b == nil {
		return "?"
	}
	if b.Field != "" {
		return fmt.Sprintf("`%s.%s`", b.Name, b.Field)
	}
	return fmt.Sprintf("`%s`", b.Name)
}

func actionText(a *blueprint.CAction) string {
	switch a.Type {
	case "invoke":
		s := fmt.Sprintf("action `%s`", a.Name)
		if a.Destructive {
			s += " (risquée)"
		}
		return s
	case "open_surface":
		return fmt.Sprintf("ouvre la page `%s`", a.Name)
	case "open_item":
		return "ouvre l'œuvre " + bindText(a.Item)
	}
	return "lit l'œuvre " + bindText(a.Item)
}

func literalText(v any) string {
	switch x := v.(type) {
	case blueprint.I18n:
		return x.Pick("fr")
	case string:
		if len([]rune(x)) > 60 {
			return string([]rune(x)[:59]) + "…"
		}
		return x
	}
	return fmt.Sprint(v)
}
