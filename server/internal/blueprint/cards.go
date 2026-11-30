package blueprint

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Card is one kind of card of version 1: its family, its configuration and its
// pins. What a card does is the engine's; what it is, is here, for the checks, the
// engine and the editor (api/blueprints/cards.json is made from this).
type Card struct {
	Kind   string `json:"kind"`
	Family string `json:"family"`
	Label  I18n   `json:"label"`
	Help   I18n   `json:"help,omitempty"`
	// Pure cards have no execution pins: they are computed when a value is needed,
	// and have no effect.
	Pure bool `json:"pure,omitempty"`
	// Event cards start a thread: they have no execution input.
	Event  bool          `json:"event,omitempty"`
	Config []ConfigField `json:"config,omitempty"`
	// Inputs, Outputs and ExecOuts when they do not depend on the configuration;
	// otherwise Pins gives them.
	Inputs   []Pin    `json:"inputs,omitempty"`
	Outputs  []Pin    `json:"outputs,omitempty"`
	ExecOuts []string `json:"exec_outputs,omitempty"`
	// Dynamic says the pins follow the configuration (Pins gives them).
	Dynamic bool `json:"dynamic,omitempty"`
	// Only says where the card may stand: "main" (not in a function), "function".
	Only string `json:"only,omitempty"`

	pins    func(n *nodeCheck) ([]Pin, []Pin, []string, error)
	prepare func(n *nodeCheck) error
}

// Pin is one input or output of a card.
type Pin struct {
	Name     string `json:"name"`
	Type     Type   `json:"type"`
	Optional bool   `json:"optional,omitempty"`
}

// ConfigField is one setting of a card, fixed when the graph is written.
type ConfigField struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"` // name, text, i18n, int, enum, bool, type, names, texts, pattern, asset
	Required bool     `json:"required,omitempty"`
	Enum     []string `json:"enum,omitempty"`
	Min      int      `json:"min,omitempty"`
	Max      int      `json:"max,omitempty"`
}

// The families of version 1.
const (
	FamilyEvent    = "event"
	FamilyFlow     = "flow"
	FamilyData     = "data"
	FamilyNetwork  = "network"
	FamilyStorage  = "storage"
	FamilySettings = "settings"
	FamilyUI       = "interface"
	FamilyLog      = "log"
	FamilyFunction = "function"
)

func pin(name string, t Type) Pin    { return Pin{Name: name, Type: t} }
func opt(name string, t Type) Pin    { return Pin{Name: name, Type: t, Optional: true} }
func l(fr, en string) I18n           { return I18n{"fr": fr, "en": en} }
func pins(p ...Pin) []Pin            { return p }
func execs(names ...string) []string { return names }

var (
	namePattern  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	idPattern    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)
	assetPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}\.(png|jpg|jpeg|webp)$`)
	tones        = []string{"neutral", "ok", "progress", "warning", "error"}
)

// Cards are those of version 1, by kind.
var cards = map[string]*Card{}

// Cards lists the cards of version 1, sorted by family then kind.
func Cards() []*Card {
	out := make([]*Card, 0, len(cards))
	for _, c := range cards {
		out = append(out, c)
	}
	order := []string{FamilyEvent, FamilyFlow, FamilyData, FamilyNetwork, FamilyStorage, FamilySettings, FamilyUI, FamilyLog, FamilyFunction}
	sort.Slice(out, func(i, j int) bool {
		fi, fj := slices.Index(order, out[i].Family), slices.Index(order, out[j].Family)
		if fi != fj {
			return fi < fj
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

// CardOf gives a card by kind, nil if version 1 has none.
func CardOf(kind string) *Card { return cards[kind] }

func add(c *Card) {
	if _, dup := cards[c.Kind]; dup {
		panic("blueprint: card " + c.Kind + " twice")
	}
	if c.pins != nil {
		c.Dynamic = true
	}
	if !c.Pure && !c.Event && c.ExecOuts == nil && c.pins == nil {
		c.ExecOuts = []string{}
	}
	cards[c.Kind] = c
}

// numbered gives prefix_1 … prefix_n.
func numbered(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = prefix + "_" + strconv.Itoa(i+1)
	}
	return out
}

// placeholders finds {name} in a template, in order, once each.
// A hole is {name}; any other brace is written as it is, as in a JSON body,
// unless it looks like a hole badly written ({Name}, {name).
var (
	placeholderPattern = regexp.MustCompile(`\{([A-Za-z][A-Za-z0-9_]*)\}`)
	unclosedPattern    = regexp.MustCompile(`\{[a-z][a-z0-9_]*($|[^a-z0-9_}])`)
)

func placeholders(template string) ([]string, error) {
	var out []string
	for _, m := range placeholderPattern.FindAllStringSubmatch(template, -1) {
		if !namePattern.MatchString(m[1]) {
			return nil, fmt.Errorf("placeholder {%s}: a name in lower case", m[1])
		}
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	if len(out) > 16 {
		return nil, fmt.Errorf("16 placeholders at most")
	}
	rest := placeholderPattern.ReplaceAllString(template, "")
	if unclosedPattern.MatchString(rest) {
		return nil, fmt.Errorf("a brace without its pair")
	}
	return out, nil
}

// Config is a node's configuration once checked.
type Config map[string]any

// Str gives a text or a name ("" when absent).
func (c Config) Str(k string) string { s, _ := c[k].(string); return s }

// Int gives a number (0 when absent).
func (c Config) Int(k string) int { n, _ := c[k].(int); return n }

// Bool gives a yes or no.
func (c Config) Bool(k string) bool { b, _ := c[k].(bool); return b }

// List gives a list of texts or names.
func (c Config) List(k string) []string { s, _ := c[k].([]string); return s }

// Texts gives a text that may be in several languages.
func (c Config) Texts(k string) I18n {
	switch v := c[k].(type) {
	case I18n:
		return v
	case string:
		return I18n{"": v}
	}
	return nil
}

// parseConfig checks a node's configuration against its card's fields.
func parseConfig(card *Card, raw map[string]json.RawMessage) (Config, error) {
	out := Config{}
	for k := range raw {
		if !slices.ContainsFunc(card.Config, func(f ConfigField) bool { return f.Name == k }) {
			return nil, fmt.Errorf("no setting %q on this card", k)
		}
	}
	for _, f := range card.Config {
		r, ok := raw[f.Name]
		if !ok {
			if f.Required {
				return nil, fmt.Errorf("setting %q is required", f.Name)
			}
			continue
		}
		v, err := f.parse(r)
		if err != nil {
			return nil, fmt.Errorf("setting %q: %w", f.Name, err)
		}
		out[f.Name] = v
	}
	return out, nil
}

func (f ConfigField) parse(r json.RawMessage) (any, error) {
	var s string
	str := func() error {
		if err := json.Unmarshal(r, &s); err != nil {
			return fmt.Errorf("a text is expected")
		}
		if len(s) > 2000 {
			return fmt.Errorf("2000 bytes at most")
		}
		return nil
	}
	switch f.Kind {
	case "name":
		if err := str(); err != nil || !namePattern.MatchString(s) {
			return nil, fmt.Errorf("a name: lower-case letters, digits and _, 32 at most")
		}
		return s, nil
	case "asset":
		if err := str(); err != nil || !assetPattern.MatchString(s) {
			return nil, fmt.Errorf("an image of the module's assets: name.png, .jpg or .webp")
		}
		return s, nil
	case "text":
		if err := str(); err != nil {
			return nil, err
		}
		return s, nil
	case "i18n":
		if err := json.Unmarshal(r, &s); err == nil {
			if len(s) > 2000 {
				return nil, fmt.Errorf("2000 bytes at most")
			}
			return s, nil
		}
		t, err := parseI18n(r)
		if err != nil {
			return nil, err
		}
		for _, v := range t {
			if len(v) > 2000 {
				return nil, fmt.Errorf("2000 bytes at most")
			}
		}
		return t, nil
	case "pattern":
		if err := str(); err != nil {
			return nil, err
		}
		if len(s) > 512 {
			return nil, fmt.Errorf("512 bytes at most")
		}
		if _, err := regexp.Compile(s); err != nil {
			return nil, fmt.Errorf("not a regular expression: %v", err)
		}
		return s, nil
	case "enum":
		if err := str(); err != nil || !slices.Contains(f.Enum, s) {
			return nil, fmt.Errorf("one of %s", strings.Join(f.Enum, ", "))
		}
		return s, nil
	case "type":
		if err := str(); err != nil {
			return nil, err
		}
		t, err := ParseType(s)
		if err != nil {
			return nil, err
		}
		return string(t), nil
	case "int":
		var n float64
		if err := json.Unmarshal(r, &n); err != nil || n != float64(int(n)) || int(n) < f.Min || int(n) > f.Max {
			return nil, fmt.Errorf("a whole number from %d to %d", f.Min, f.Max)
		}
		return int(n), nil
	case "bool":
		var b bool
		if err := json.Unmarshal(r, &b); err != nil {
			return nil, fmt.Errorf("true or false")
		}
		return b, nil
	case "names", "texts":
		var list []string
		if err := json.Unmarshal(r, &list); err != nil {
			return nil, fmt.Errorf("a list of texts is expected")
		}
		if len(list) < f.Min || len(list) > f.Max {
			return nil, fmt.Errorf("from %d to %d elements", f.Min, f.Max)
		}
		seen := map[string]bool{}
		for _, e := range list {
			if f.Kind == "names" && !namePattern.MatchString(e) {
				return nil, fmt.Errorf("%q: a name in lower case", e)
			}
			if len(e) > 200 || seen[e] {
				return nil, fmt.Errorf("%q: 200 bytes at most, once", e)
			}
			seen[e] = true
		}
		return list, nil
	}
	return nil, fmt.Errorf("unknown kind of setting %s", f.Kind)
}
