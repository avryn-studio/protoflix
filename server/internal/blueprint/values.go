package blueprint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Values as the engine holds them. A type of the graph has one Go form:
//
//	bool → bool, number → float64, text → string, date → time.Time,
//	list<T> → List, record → Rec, json → JSONValue, item → ItemID,
//	blocks → BlockList, secret → SecretValue.
type (
	List      []any
	Rec       map[string]any
	ItemID    string
	BlockList []map[string]any
	// JSONValue is a value read from a document, as encoding/json decodes it.
	JSONValue struct{ V any }
	// I18n is a literal text in several languages; the engine picks the one of the
	// person the page is for.
	I18n map[string]string
)

// SecretValue holds a secret. It cannot be printed, encoded or compared: the only
// way out is Reveal, which the engine calls when it builds a request.
type SecretValue struct{ s string }

// NewSecret wraps a text.
func NewSecret(s string) SecretValue { return SecretValue{s: s} }

// Reveal gives the text, to send it.
func (s SecretValue) Reveal() string { return s.s }

func (SecretValue) String() string   { return "••••" }
func (SecretValue) GoString() string { return "••••" }

// MarshalJSON refuses: a secret never goes into a page, a log or a file.
func (SecretValue) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("a secret cannot be written out")
}

// Pick chooses the text for a locale: its language, else English, else French,
// else the first language in order.
func (t I18n) Pick(locale string) string {
	lang, _, _ := strings.Cut(strings.ToLower(locale), "-")
	lang, _, _ = strings.Cut(lang, "_")
	for _, l := range []string{lang, "en", "fr"} {
		if s, ok := t[l]; ok {
			return s
		}
	}
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if len(keys) == 0 {
		return ""
	}
	return t[keys[0]]
}

var (
	langPattern = regexp.MustCompile(`^[a-z]{2}$`)
	// ItemPattern is a catalogue id (ADR 0008).
	ItemPattern = regexp.MustCompile(`^itm_[0-9A-HJKMNP-TV-Z]{26}$`)
)

// ParseLiteral reads a value written in graph.json for a pin of type t.
func ParseLiteral(t Type, raw json.RawMessage) (any, error) {
	if len(raw) > MaxLiteral {
		return nil, fmt.Errorf("literal over %d bytes", MaxLiteral)
	}
	raw = bytes.TrimSpace(raw)
	switch t {
	case Bool:
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, fmt.Errorf("a true or false is expected")
		}
		return b, nil
	case Number:
		var f float64
		if err := json.Unmarshal(raw, &f); err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return nil, fmt.Errorf("a number is expected")
		}
		return f, nil
	case Text, Secret:
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return s, nil
		}
		if t == Secret {
			return nil, fmt.Errorf("a text is expected")
		}
		return parseI18n(raw)
	case Date:
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("a date is expected, as 2026-11-08T12:00:00Z")
		}
		d, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return nil, fmt.Errorf("a date is expected, as 2026-11-08T12:00:00Z")
		}
		return d.UTC(), nil
	case Item:
		var s string
		if err := json.Unmarshal(raw, &s); err != nil || !ItemPattern.MatchString(s) {
			return nil, fmt.Errorf("a catalogue id is expected (itm_…)")
		}
		return ItemID(s), nil
	case JSON:
		v, err := decodeJSON(raw)
		if err != nil {
			return nil, err
		}
		return JSONValue{V: v}, nil
	case Record, Any:
		v, err := decodeJSON(raw)
		if err != nil {
			return nil, err
		}
		out := FromJSON(v)
		if t == Record {
			if _, ok := out.(Rec); !ok {
				return nil, fmt.Errorf("an object is expected")
			}
		}
		return out, nil
	case Blocks:
		return nil, fmt.Errorf("blocks are built by the interface cards, not written")
	}
	if e := t.Elem(); e != "" {
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, fmt.Errorf("a list is expected")
		}
		out := make(List, 0, len(items))
		for i, it := range items {
			v, err := ParseLiteral(e, it)
			if err != nil {
				return nil, fmt.Errorf("element %d: %w", i, err)
			}
			out = append(out, v)
		}
		return out, nil
	}
	return nil, fmt.Errorf("no literal for type %s", t)
}

func parseI18n(raw json.RawMessage) (I18n, error) {
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil || len(m) == 0 || len(m) > 16 {
		return nil, fmt.Errorf(`a text is expected, or one per language: {"fr": "…", "en": "…"}`)
	}
	for k := range m {
		if !langPattern.MatchString(k) {
			return nil, fmt.Errorf("language %q: two lower-case letters", k)
		}
	}
	return I18n(m), nil
}

func decodeJSON(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("not JSON")
	}
	return normalizeJSON(v), nil
}

// normalizeJSON turns json.Number into float64.
func normalizeJSON(v any) any {
	switch x := v.(type) {
	case json.Number:
		f, _ := x.Float64()
		return f
	case map[string]any:
		for k, e := range x {
			x[k] = normalizeJSON(e)
		}
	case []any:
		for i, e := range x {
			x[i] = normalizeJSON(e)
		}
	}
	return v
}

// FromJSON turns a decoded JSON value into the graph's values: an object becomes a
// record, an array a list, null nothing.
func FromJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		r := make(Rec, len(x))
		for k, e := range x {
			r[k] = FromJSON(e)
		}
		return r
	case []any:
		l := make(List, len(x))
		for i, e := range x {
			l[i] = FromJSON(e)
		}
		return l
	}
	return v
}

// ToJSON is the reverse, for what is stored or turned into a document. A secret
// cannot be turned into JSON.
func ToJSON(v any) (any, error) {
	switch x := v.(type) {
	case nil, bool, float64, string:
		return x, nil
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano), nil
	case ItemID:
		return string(x), nil
	case JSONValue:
		return x.V, nil
	case I18n:
		return map[string]string(x), nil
	case List:
		out := make([]any, len(x))
		for i, e := range x {
			j, err := ToJSON(e)
			if err != nil {
				return nil, err
			}
			out[i] = j
		}
		return out, nil
	case Rec:
		out := make(map[string]any, len(x))
		for k, e := range x {
			j, err := ToJSON(e)
			if err != nil {
				return nil, err
			}
			out[k] = j
		}
		return out, nil
	case BlockList:
		out := make([]any, len(x))
		for i, b := range x {
			out[i] = b
		}
		return out, nil
	case SecretValue:
		return nil, fmt.Errorf("a secret cannot be written out")
	}
	return nil, fmt.Errorf("value of kind %T", v)
}

// Zero is the value of a type when nothing gives one.
func Zero(t Type) any {
	switch t {
	case Bool:
		return false
	case Number:
		return float64(0)
	case Text:
		return ""
	case Date:
		return time.Time{}
	case Record:
		return Rec{}
	case JSON:
		return JSONValue{}
	case Item:
		return ItemID("")
	case Blocks:
		return BlockList{}
	case Secret:
		return SecretValue{}
	}
	if t.IsList() {
		return List{}
	}
	return nil
}
