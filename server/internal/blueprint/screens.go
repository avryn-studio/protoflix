package blueprint

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The screens of format 2 (ADR 0037): a layout per surface, apart from the
// graph, whose properties are written or bound to the values the logic gives
// (« Donner les valeurs de l'écran »). The engine fills a layout with those
// values and makes the blocks of api/surfaces/schema.json, through the same code
// as the interface cards.

// Limits of a screen.
const (
	MaxScreens       = 16
	MaxWidgets       = 400 // per screen, repeated ones counted once
	MaxWidgetDepth   = 8
	MaxScreenValues  = 32
	maxWidgetIDBytes = 64
)

// Screen is the layout of one surface.
type Screen struct {
	Values []Param         `json:"values,omitempty"`
	Title  json.RawMessage `json:"title,omitempty"`
	Blocks []Widget        `json:"blocks"`
}

// Widget is a block of the layout, or an element of one (a card of a row…).
type Widget struct {
	ID       string                     `json:"id"`
	Kind     string                     `json:"kind"`
	Props    map[string]json.RawMessage `json:"props,omitempty"`
	Children []Widget                   `json:"children,omitempty"`
	// Repeat makes the widget once per element of a list, read under the name As.
	Repeat *Repeat `json:"repeat,omitempty"`
	// Visible shows the widget only when a value is set: yes, a text or a list
	// that is not empty, a number that is not zero (or the contrary, with Not).
	Visible *Visibility `json:"visible,omitempty"`
}

// Visibility binds whether a widget shows.
type Visibility struct {
	Bind string `json:"bind"`
	Not  bool   `json:"not,omitempty"`
}

// Repeat says which list a widget is repeated on.
type Repeat struct {
	Over string `json:"over"`
	As   string `json:"as"`
}

// PropSpec is one property of a widget kind.
type PropSpec struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"` // text, number, bool, enum, name, any, image, action
	Required bool     `json:"required,omitempty"`
	Enum     []string `json:"enum,omitempty"`
	Label    I18n     `json:"label"`
}

// WidgetSpec is a kind of widget, as the designer offers it.
type WidgetSpec struct {
	Kind  string `json:"kind"`
	Label I18n   `json:"label"`
	Help  I18n   `json:"help,omitempty"`
	// Root: it may stand at the top of a screen or in a section.
	Root bool `json:"root,omitempty"`
	// Children are the kinds it holds; none for a leaf.
	Children []string   `json:"children,omitempty"`
	Props    []PropSpec `json:"props"`
	// Card is the interface card that makes the same block.
	Card string `json:"card"`
}

func prop(name, kind string, label I18n) PropSpec {
	return PropSpec{Name: name, Kind: kind, Label: label}
}
func need(p PropSpec) PropSpec { p.Required = true; return p }
func choice(name string, enum []string, label I18n) PropSpec {
	return PropSpec{Name: name, Kind: "enum", Enum: enum, Label: label}
}

var (
	lTitle    = l("Titre", "Title")
	lSubtitle = l("Sous-titre", "Subtitle")
	lText     = l("Texte", "Text")
	lTone     = l("Ton", "Tone")
	lImage    = l("Image", "Image")
	lAction   = l("Action au clic", "Action on click")
	lProgress = l("Progression (0 à 1)", "Progress (0 to 1)")
	lID       = l("Identifiant", "Id")
	lLabel    = l("Libellé", "Label")
	lValue    = l("Valeur", "Value")
)

// blockKinds may stand at the top of a screen, or in a section.
var blockKinds = []string{"section", "text", "notice", "empty", "list", "cards", "stats", "actions", "form"}

var widgetSpecs = []*WidgetSpec{
	{Kind: "section", Card: "ui.section", Root: true, Label: l("Section", "Section"), Help: l("Un titre et des blocs dessous.", "A title and blocks under it."),
		Children: blockKinds, Props: []PropSpec{prop("title", "text", lTitle), prop("subtitle", "text", lSubtitle)}},
	{Kind: "text", Card: "ui.text", Root: true, Label: l("Paragraphe", "Paragraph"), Props: []PropSpec{need(prop("text", "text", lText))}},
	{Kind: "notice", Card: "ui.notice", Root: true, Label: l("Avertissement", "Notice"),
		Props: []PropSpec{need(prop("text", "text", lText)), choice("tone", tones, lTone)}},
	{Kind: "empty", Card: "ui.empty", Root: true, Label: l("État vide", "Empty state"), Help: l("Ce qu'on voit quand il n'y a rien à montrer.", "What shows when there is nothing."),
		Props: []PropSpec{need(prop("title", "text", lTitle)), prop("text", "text", lText)}},
	{Kind: "list", Card: "ui.list", Root: true, Label: l("Liste", "List"), Help: l("Des lignes, l'une sous l'autre.", "Rows, one under the other."), Children: []string{"row"}, Props: []PropSpec{}},
	{Kind: "row", Card: "ui.row", Label: l("Ligne", "Row"), Props: []PropSpec{
		need(prop("title", "text", lTitle)), prop("detail", "text", l("Détail", "Detail")), prop("value", "text", lValue),
		prop("progress", "number", lProgress), choice("tone", tones, lTone), prop("image", "image", lImage), prop("action", "action", lAction), prop("id", "text", lID)}},
	{Kind: "cards", Card: "ui.cards", Root: true, Label: l("Rangée de cartes", "Row of cards"), Children: []string{"card"},
		Props: []PropSpec{need(choice("shape", []string{"poster", "wide", "square"}, l("Forme", "Shape")))}},
	{Kind: "card", Card: "ui.card", Label: l("Carte", "Card"), Props: []PropSpec{
		need(prop("title", "text", lTitle)), prop("subtitle", "text", lSubtitle), prop("badge", "text", l("Pastille", "Badge")),
		prop("progress", "number", lProgress), choice("tone", tones, lTone), prop("image", "image", lImage), prop("action", "action", lAction), prop("id", "text", lID)}},
	{Kind: "stats", Card: "ui.stats", Root: true, Label: l("Chiffres", "Figures"), Children: []string{"stat"}, Props: []PropSpec{}},
	{Kind: "stat", Card: "ui.stat", Label: l("Chiffre", "Figure"),
		Props: []PropSpec{need(prop("label", "text", lLabel)), need(prop("value", "text", lValue)), choice("tone", tones, lTone)}},
	{Kind: "actions", Card: "ui.actions", Root: true, Label: l("Boutons", "Buttons"), Children: []string{"button"}, Props: []PropSpec{}},
	{Kind: "button", Card: "ui.button", Label: l("Bouton", "Button"), Props: []PropSpec{
		need(prop("label", "text", lLabel)), need(prop("action", "action", lAction)), choice("icon", Icons, l("Icône", "Icon")),
		choice("style", []string{"primary", "secondary", "selected"}, l("Style", "Style"))}},
	{Kind: "form", Card: "ui.form", Root: true, Label: l("Formulaire", "Form"), Children: []string{"field"}, Props: []PropSpec{
		need(prop("id", "name", lID)), need(prop("submit_label", "text", l("Texte du bouton", "Button text"))),
		need(prop("submit_action", "action", l("Action à l'envoi", "Action on send")))}},
	{Kind: "field", Card: "ui.field", Label: l("Champ", "Field"), Children: []string{"choice"}, Props: []PropSpec{
		need(prop("key", "name", l("Clé", "Key"))), need(choice("type", []string{"text", "int", "bool", "choice"}, l("Type", "Type"))),
		need(prop("label", "text", lLabel)), prop("help", "text", l("Aide", "Help")), prop("value", "any", l("Valeur de départ", "Starting value")),
		prop("required", "bool", l("Obligatoire", "Required")), prop("min", "number", l("Minimum", "Minimum")), prop("max", "number", l("Maximum", "Maximum")),
		prop("max_length", "number", l("Longueur maximale", "Maximum length"))}},
	{Kind: "choice", Card: "ui.choice", Label: l("Choix", "Choice"), Props: []PropSpec{need(prop("value", "text", lValue)), need(prop("label", "text", lLabel))}},
}

var widgetByKind = func() map[string]*WidgetSpec {
	m := map[string]*WidgetSpec{}
	for _, w := range widgetSpecs {
		m[w.Kind] = w
	}
	return m
}()

// Widgets is the catalogue of widget kinds, for the designer.
func Widgets() []*WidgetSpec { return widgetSpecs }

// ----- Screens once checked -----

// CScreen is a screen once checked.
type CScreen struct {
	Surface string
	Values  []Param2
	Title   *CProp
	Blocks  []*CWidget
}

// CWidget is a widget once checked.
type CWidget struct {
	ID       string
	Spec     *WidgetSpec
	Props    map[string]*CProp
	Children []*CWidget
	Over     *CBind // repeated on this list
	As       string
	Visible  *CBind // shown when this value is set…
	Hide     bool   // …or when it is not
}

// CProp is a property: written (Literal), bound to a value, an image or an action.
type CProp struct {
	Literal any // string, I18n, float64, bool, or a JSON value
	Bind    *CBind
	Image   *CImage
	Action  *CAction
}

// CBind reads a value of the screen, or an element being repeated, and maybe one of its fields.
type CBind struct {
	Name, Field string
}

// CImage is an image of the module or of a work.
type CImage struct {
	Asset string
	Item  *CBind
}

// CAction is what a click does.
type CAction struct {
	Type        string // invoke, open_surface, open_item, play
	Name        string // the action or the surface
	Params      *CBind
	Confirm     *CProp
	Destructive bool
	Item        *CBind
}

var bindPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}(\.[A-Za-z0-9_]{1,64})?$`)

// screenCheck holds what a screen is checked against.
type screenCheck struct {
	c       *checker
	surface string
	count   int
	invokes []string
}

// screens checks the layouts, before the graph: « Donner les valeurs de l'écran »
// takes its pins from them.
func (c *checker) screens() error {
	if len(c.g.Screens) == 0 {
		return nil
	}
	if c.g.Format < 2 {
		return &Error{Code: CodeFormat, Message: "screens need graph format 2"}
	}
	if len(c.g.Screens) > MaxScreens {
		return &Error{Code: CodeTooLarge, Message: fmt.Sprintf("%d screens at most", MaxScreens)}
	}
	c.prog.Screens = map[string]*CScreen{}
	for name, s := range c.g.Screens {
		if _, ok := c.env.Surfaces[name]; !ok {
			return &Error{Code: CodeSurface, Message: fmt.Sprintf("the manifest has no surface %q", name)}
		}
		sc := &screenCheck{c: c, surface: name}
		cs, err := sc.screen(s)
		if err != nil {
			return err
		}
		c.prog.Screens[name] = cs
	}
	return nil
}

func (sc *screenCheck) fail(code, widget, format string, a ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, a...), Screen: sc.surface, Widget: widget}
}

func (sc *screenCheck) screen(s Screen) (*CScreen, error) {
	out := &CScreen{Surface: sc.surface}
	if len(s.Values) > MaxScreenValues {
		return nil, sc.fail(CodeTooLarge, "", "%d values at most", MaxScreenValues)
	}
	scope := map[string]Type{}
	for _, v := range s.Values {
		if !namePattern.MatchString(v.Name) || scope[v.Name] != "" {
			return nil, sc.fail(CodeName, "", "bad or repeated value name %q", v.Name)
		}
		t, err := ParseType(v.Type)
		if err != nil {
			return nil, sc.fail(CodeType, "", "value %s: %v", v.Name, err)
		}
		if t == Secret || t == Blocks {
			return nil, sc.fail(CodeSecret, "", "value %s: a screen shows no %s", v.Name, t)
		}
		scope[v.Name] = t
		out.Values = append(out.Values, Param2{Name: v.Name, Type: t})
	}
	if len(s.Title) > 0 {
		p, err := sc.prop(PropSpec{Name: "title", Kind: "text"}, s.Title, scope, "")
		if err != nil {
			return nil, err
		}
		out.Title = p
	}
	ids := map[string]bool{}
	for i := range s.Blocks {
		w, err := sc.widget(&s.Blocks[i], blockKinds, scope, ids, 1)
		if err != nil {
			return nil, err
		}
		out.Blocks = append(out.Blocks, w)
	}
	return out, nil
}

func (sc *screenCheck) widget(w *Widget, allowed []string, scope map[string]Type, ids map[string]bool, depth int) (*CWidget, error) {
	if sc.count++; sc.count > MaxWidgets {
		return nil, sc.fail(CodeTooLarge, w.ID, "%d widgets at most on a screen", MaxWidgets)
	}
	if depth > MaxWidgetDepth {
		return nil, sc.fail(CodeTooLarge, w.ID, "%d levels at most", MaxWidgetDepth)
	}
	if w.ID == "" || len(w.ID) > maxWidgetIDBytes || ids[w.ID] {
		return nil, sc.fail(CodeName, w.ID, "bad or repeated widget id %q", w.ID)
	}
	ids[w.ID] = true
	spec := widgetByKind[w.Kind]
	if spec == nil {
		return nil, sc.fail(CodeUnknownCard, w.ID, "no widget %q", w.Kind)
	}
	if !slices.Contains(allowed, w.Kind) {
		return nil, sc.fail(CodeFlow, w.ID, "a %s cannot stand here", w.Kind)
	}
	out := &CWidget{ID: w.ID, Spec: spec, Props: map[string]*CProp{}}
	// The element of a repeated list is read under its name, by this widget and those it holds.
	if w.Repeat != nil {
		if spec.Root {
			return nil, sc.fail(CodeFlow, w.ID, "only an element (a card, a row…) is repeated")
		}
		b, t, err := sc.bind(w.Repeat.Over, scope, w.ID)
		if err != nil {
			return nil, err
		}
		elem := t.Elem()
		if elem == "" && t != Any && t != JSON {
			return nil, sc.fail(CodeType, w.ID, "%s is %s, not a list to repeat on", w.Repeat.Over, t)
		}
		if elem == "" {
			elem = Any
		}
		if !namePattern.MatchString(w.Repeat.As) || scope[w.Repeat.As] != "" {
			return nil, sc.fail(CodeName, w.ID, "bad or taken element name %q", w.Repeat.As)
		}
		inner := make(map[string]Type, len(scope)+1)
		for k, v := range scope {
			inner[k] = v
		}
		inner[w.Repeat.As] = elem
		scope = inner
		out.Over, out.As = b, w.Repeat.As
	}
	if v := w.Visible; v != nil {
		b, t, err := sc.bind(v.Bind, scope, w.ID)
		if err != nil {
			return nil, err
		}
		if t == Secret || t == Blocks {
			return nil, sc.fail(CodeType, w.ID, "visible reads a value, not %s", t)
		}
		out.Visible, out.Hide = b, v.Not
	}
	for name := range w.Props {
		if !slices.ContainsFunc(spec.Props, func(p PropSpec) bool { return p.Name == name }) {
			return nil, sc.fail(CodeConfig, w.ID, "a %s has no %q", w.Kind, name)
		}
	}
	for _, p := range spec.Props {
		raw, ok := w.Props[p.Name]
		if !ok || string(raw) == "null" {
			if p.Required {
				return nil, sc.fail(CodeUnlinked, w.ID, "%s %q needs a value", w.Kind, p.Name)
			}
			continue
		}
		cp, err := sc.prop(p, raw, scope, w.ID)
		if err != nil {
			return nil, err
		}
		out.Props[p.Name] = cp
	}
	if len(w.Children) > 0 && len(spec.Children) == 0 {
		return nil, sc.fail(CodeFlow, w.ID, "a %s holds nothing", w.Kind)
	}
	for i := range w.Children {
		ch, err := sc.widget(&w.Children[i], spec.Children, scope, ids, depth+1)
		if err != nil {
			return nil, err
		}
		out.Children = append(out.Children, ch)
	}
	return out, nil
}

// bind reads "name" or "name.field" against what the screen may read.
func (sc *screenCheck) bind(path string, scope map[string]Type, widget string) (*CBind, Type, error) {
	if !bindPattern.MatchString(path) {
		return nil, "", sc.fail(CodeName, widget, "bad binding %q", path)
	}
	name, field, _ := strings.Cut(path, ".")
	t, ok := scope[name]
	if !ok {
		return nil, "", sc.fail(CodeUnlinked, widget, "no value %q on this screen", name)
	}
	if field == "" {
		return &CBind{Name: name}, t, nil
	}
	if t != Record && t != JSON && t != Any {
		return nil, "", sc.fail(CodeType, widget, "%s is %s: it has no field %s", name, t, field)
	}
	// A field's type is not known ahead: it is read as the property needs.
	return &CBind{Name: name, Field: field}, Any, nil
}

// fits says whether a bound value of type t may fill a property of this kind.
func fits(kind string, t Type) bool {
	if t == Any || t == JSON {
		return true
	}
	switch kind {
	case "text":
		return t == Text || t == Number || t == Date || t == Item
	case "number":
		return t == Number
	case "bool":
		return t == Bool
	case "enum":
		return t == Text
	case "any":
		return !t.IsList() && t != Secret && t != Blocks
	}
	return false
}

func (sc *screenCheck) prop(p PropSpec, raw json.RawMessage, scope map[string]Type, widget string) (*CProp, error) {
	var bound struct {
		Bind *string `json:"bind"`
	}
	if json.Unmarshal(raw, &bound) == nil && bound.Bind != nil {
		// A tone may be computed, as the block cards take it: the engine checks it at run.
		if (p.Kind == "enum" && p.Name != "tone") || p.Kind == "name" || p.Kind == "image" || p.Kind == "action" {
			return nil, sc.fail(CodeConfig, widget, "%s is written, not bound", p.Name)
		}
		b, t, err := sc.bind(*bound.Bind, scope, widget)
		if err != nil {
			return nil, err
		}
		if !fits(p.Kind, t) {
			return nil, sc.fail(CodeType, widget, "%s takes %s, not %s", p.Name, p.Kind, t)
		}
		return &CProp{Bind: b}, nil
	}
	switch p.Kind {
	case "text":
		v, err := ParseLiteral(Text, raw)
		if err != nil {
			return nil, sc.fail(CodeConfig, widget, "%s: %v", p.Name, err)
		}
		if s, ok := v.(string); ok && len(s) > MaxLiteral {
			return nil, sc.fail(CodeTooLarge, widget, "%s: %d bytes at most", p.Name, MaxLiteral)
		}
		return &CProp{Literal: v}, nil
	case "number", "bool", "any":
		t := map[string]Type{"number": Number, "bool": Bool, "any": Any}[p.Kind]
		v, err := ParseLiteral(t, raw)
		if err != nil {
			return nil, sc.fail(CodeConfig, widget, "%s: %v", p.Name, err)
		}
		return &CProp{Literal: v}, nil
	case "enum", "name":
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, sc.fail(CodeConfig, widget, "%s: a text is expected", p.Name)
		}
		if p.Kind == "enum" && !slices.Contains(p.Enum, s) {
			return nil, sc.fail(CodeConfig, widget, "%s: one of %s", p.Name, strings.Join(p.Enum, ", "))
		}
		if p.Kind == "name" && !namePattern.MatchString(s) {
			return nil, sc.fail(CodeConfig, widget, "%s: a name in lower case", p.Name)
		}
		return &CProp{Literal: s}, nil
	case "image":
		var img struct {
			Asset *string         `json:"asset"`
			Item  json.RawMessage `json:"item"`
		}
		if err := json.Unmarshal(raw, &img); err != nil {
			return nil, sc.fail(CodeConfig, widget, "%s: an image of the module or of a work", p.Name)
		}
		switch {
		case img.Asset != nil:
			if a := sc.c.env.Assets; a != nil && !slices.Contains(a, *img.Asset) {
				return nil, sc.fail(CodeConfig, widget, "the module has no image %q", *img.Asset)
			}
			return &CProp{Image: &CImage{Asset: *img.Asset}}, nil
		case len(img.Item) > 0:
			b, err := sc.itemBind(img.Item, scope, widget)
			if err != nil {
				return nil, err
			}
			return &CProp{Image: &CImage{Item: b}}, nil
		}
		return nil, sc.fail(CodeConfig, widget, "%s: an image of the module or of a work", p.Name)
	case "action":
		return sc.action(p, raw, scope, widget)
	}
	return nil, sc.fail(CodeConfig, widget, "%s: unknown property", p.Name)
}

// itemBind reads {"bind": …} to a work.
func (sc *screenCheck) itemBind(raw json.RawMessage, scope map[string]Type, widget string) (*CBind, error) {
	var bound struct {
		Bind string `json:"bind"`
	}
	if err := json.Unmarshal(raw, &bound); err != nil || bound.Bind == "" {
		return nil, sc.fail(CodeConfig, widget, "a work is bound: {\"bind\": …}")
	}
	b, t, err := sc.bind(bound.Bind, scope, widget)
	if err != nil {
		return nil, err
	}
	if t != Item && t != Any && t != JSON && t != Text {
		return nil, sc.fail(CodeType, widget, "a work is expected, not %s", t)
	}
	return b, nil
}

func (sc *screenCheck) action(p PropSpec, raw json.RawMessage, scope map[string]Type, widget string) (*CProp, error) {
	var a struct {
		Invoke      *string         `json:"invoke"`
		OpenSurface *string         `json:"open_surface"`
		OpenItem    json.RawMessage `json:"open_item"`
		Play        json.RawMessage `json:"play"`
		Params      json.RawMessage `json:"params"`
		Confirm     json.RawMessage `json:"confirm"`
		Destructive bool            `json:"destructive"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, sc.fail(CodeConfig, widget, "%s: an action", p.Name)
	}
	out := &CAction{Destructive: a.Destructive}
	switch {
	case a.Invoke != nil:
		if !namePattern.MatchString(*a.Invoke) {
			return nil, sc.fail(CodeConfig, widget, "%s: an action name in lower case", p.Name)
		}
		out.Type, out.Name = "invoke", *a.Invoke
		sc.invokes = append(sc.invokes, *a.Invoke)
	case a.OpenSurface != nil:
		if _, ok := sc.c.env.Surfaces[*a.OpenSurface]; !ok {
			return nil, sc.fail(CodeSurface, widget, "the manifest has no surface %q", *a.OpenSurface)
		}
		out.Type, out.Name = "open_surface", *a.OpenSurface
	case len(a.OpenItem) > 0 || len(a.Play) > 0:
		src, typ := a.OpenItem, "open_item"
		if len(a.Play) > 0 {
			src, typ = a.Play, "play"
		}
		b, err := sc.itemBind(src, scope, widget)
		if err != nil {
			return nil, err
		}
		out.Type, out.Item = typ, b
	default:
		return nil, sc.fail(CodeConfig, widget, "%s: invoke, open_surface, open_item or play", p.Name)
	}
	if p.Name == "submit_action" && out.Type != "invoke" {
		return nil, sc.fail(CodeConfig, widget, "a form is sent to an action of the module")
	}
	if len(a.Params) > 0 {
		var bound struct {
			Bind string `json:"bind"`
		}
		if err := json.Unmarshal(a.Params, &bound); err != nil || bound.Bind == "" {
			return nil, sc.fail(CodeConfig, widget, "parameters are bound to a record")
		}
		b, t, err := sc.bind(bound.Bind, scope, widget)
		if err != nil {
			return nil, err
		}
		if t != Record && t != Any && t != JSON {
			return nil, sc.fail(CodeType, widget, "parameters are a record, not %s", t)
		}
		out.Params = b
	}
	if len(a.Confirm) > 0 {
		c, err := sc.prop(PropSpec{Name: "confirm", Kind: "text"}, a.Confirm, scope, widget)
		if err != nil {
			return nil, err
		}
		out.Confirm = c
	}
	return &CProp{Action: out}, nil
}

// screenActions checks, once the events are known, that every action a screen
// invokes is handled by « À une action de surface » on that surface.
func (c *checker) screenActions() error {
	for name, s := range c.g.Screens {
		sc := &screenCheck{c: c, surface: name}
		var walk func([]Widget) error
		walk = func(ws []Widget) error {
			for _, w := range ws {
				for _, raw := range w.Props {
					var a struct {
						Invoke *string `json:"invoke"`
					}
					if json.Unmarshal(raw, &a) == nil && a.Invoke != nil && !slices.Contains(c.prog.Analysis.Actions, name+"."+*a.Invoke) {
						return sc.fail(CodeEvent, w.ID, "action %s is invoked, but no « À une action de surface » handles it", *a.Invoke)
					}
				}
				if err := walk(w.Children); err != nil {
					return err
				}
			}
			return nil
		}
		if err := walk(s.Blocks); err != nil {
			return err
		}
	}
	return nil
}
