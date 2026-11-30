package blueprint

import (
	"fmt"
	"strings"
)

// Type is a pin's type, written as in graph.json: "text", "list<record>"…
//
//   - bool, number, text, date: plain values;
//   - list<T>: a list of T;
//   - record: an object of named fields;
//   - json: an opaque value read from a document;
//   - item: a work of the ProtoFlix catalogue, by its id;
//   - blocks: content of a surface (api/surfaces/schema.json);
//   - secret: a setting's secret, or what is built from one. It can be sent in a
//     request's header or body, and nowhere else: never shown, logged, stored,
//     compared or put in an address.
//
// Card definitions also use "any" (any type but secret), "T" (a type bound by
// what is linked, the same for every T of a card) and "exec" (an execution pin).
type Type string

// The types of version 1.
const (
	Bool   Type = "bool"
	Number Type = "number"
	Text   Type = "text"
	Date   Type = "date"
	Record Type = "record"
	JSON   Type = "json"
	Item   Type = "item"
	Blocks Type = "blocks"
	Secret Type = "secret"
	// Only in card definitions.
	Any  Type = "any"
	Var  Type = "T"
	Exec Type = "exec"
)

// ListOf is list<t>.
func ListOf(t Type) Type { return "list<" + t + ">" }

// Elem is the type of a list's elements, "" if t is not a list.
func (t Type) Elem() Type {
	s := string(t)
	if strings.HasPrefix(s, "list<") && strings.HasSuffix(s, ">") {
		return Type(s[5 : len(s)-1])
	}
	return ""
}

// IsList says whether t is a list.
func (t Type) IsList() bool { return t.Elem() != "" }

var plainTypes = []Type{Bool, Number, Text, Date, Record, JSON, Item, Blocks, Secret}

// ParseType reads a type a graph may write (no "any", "T" or "exec").
func ParseType(s string) (Type, error) {
	return parseType(s, 0)
}

func parseType(s string, depth int) (Type, error) {
	if depth > 3 {
		return "", fmt.Errorf("type %q: lists nested too deep", s)
	}
	if e := Type(s).Elem(); e != "" {
		inner, err := parseType(string(e), depth+1)
		if err != nil {
			return "", err
		}
		if inner == Secret {
			return "", fmt.Errorf("type %q: no list of secrets", s)
		}
		return ListOf(inner), nil
	}
	for _, t := range plainTypes {
		if string(t) == s {
			return t, nil
		}
	}
	return "", fmt.Errorf("unknown type %q", s)
}

// holdsSecret says whether a value of this type is or contains a secret.
func (t Type) holdsSecret() bool { return t == Secret }

// Assignable says whether a value of type from can go into a pin of type to. Only
// two conversions happen on their own: anything but a secret into "any", and a
// text into a secret, which only makes it harder to see. Everything else goes
// through a card that says so.
func Assignable(from, to Type) bool {
	switch {
	case from == to:
		return true
	case from == Secret || from == Exec || to == Exec:
		return false
	case to == Any:
		return true
	case to == Secret:
		return from == Text
	case to.IsList() && from.IsList():
		return Assignable(from.Elem(), to.Elem()) && to.Elem() == Any
	}
	return false
}

// generic says whether a definition's type uses T.
func (t Type) generic() bool {
	return t == Var || t.Elem() == Var || (t.IsList() && t.Elem().generic())
}

// bind replaces T in a definition's type.
func (t Type) bind(v Type) Type {
	if t == Var {
		return v
	}
	if e := t.Elem(); e != "" {
		return ListOf(e.bind(v))
	}
	return t
}

// unify finds T in def such that actual fits it, "" if there is none.
func unify(def, actual Type) Type {
	if def == Var {
		if actual == Secret || actual == Exec {
			return ""
		}
		return actual
	}
	if de, ae := def.Elem(), actual.Elem(); de != "" && ae != "" {
		return unify(de, ae)
	}
	return ""
}
