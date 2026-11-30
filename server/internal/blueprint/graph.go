// Package blueprint is the format of described modules (ADR 0038): a module made
// of cards linked on a canvas, without code, that the official engine runs
// (server/modules/blueprint). It reads graph.json, checks it against the cards of
// its version, and says what the graph may do: the hosts it calls, the settings
// it reads, the surfaces it fills. The server and the engine use the same checks.
//
// Standard library only: the engine is a confined program, and this package is in
// every server.
package blueprint

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Format is the latest version of graph.json this package reads; it reads every
// version from MinFormat. Format 2 adds the screens (ADR 0037). A graph of a later
// version is refused, as a module of another protocol is.
const (
	Format    = 2
	MinFormat = 1
)

// EngineID is the official engine's id, which a described module's manifest names.
const EngineID = "engine.blueprint"

// GraphFile sits beside a described module's manifest.
const GraphFile = "graph.json"

// Static limits of a graph: what a reviewer can read, and what the checks can go
// through quickly.
const (
	MaxGraphBytes = 1 << 20
	MaxNodes      = 2000 // in the whole graph, functions included
	MaxLinks      = 6000
	MaxFunctions  = 64
	MaxVariables  = 128
	MaxComments   = 200
	MaxLiteral    = 16 << 10 // bytes of a literal text
	MaxCallDepth  = 8        // functions calling functions
)

// Graph is graph.json.
type Graph struct {
	Format    int        `json:"format"`
	Variables []Variable `json:"variables,omitempty"`
	Functions []Function `json:"functions,omitempty"`
	Nodes     []Node     `json:"nodes"`
	Links     []Link     `json:"links"`
	// Comments are for the editor and the reviewer; the engine ignores them.
	Comments []Comment `json:"comments,omitempty"`
	// Screens are the layouts of the surfaces, by surface name (format 2).
	Screens map[string]Screen `json:"screens,omitempty"`
}

// Variable is a named, typed value. Its scope says how long it lives: one run
// ("run"), or kept for one person ("subject") or for the whole module ("module"),
// in the module's own folder.
type Variable struct {
	Name    string          `json:"name"`
	Type    string          `json:"type"`
	Scope   string          `json:"scope"`
	Default json.RawMessage `json:"default,omitempty"`
}

// Scopes of a variable or a stored value.
const (
	ScopeRun     = "run"
	ScopeSubject = "subject"
	ScopeModule  = "module"
	// ScopeSession is kept in the engine's memory between runs, lost when it
	// stops: a session number or a cookie a service gave.
	ScopeSession = "session"
)

// Function is a graph of its own, called by a "function.call" card. It starts at
// its "function.entry" card and ends at a "function.return" card.
type Function struct {
	Name     string    `json:"name"`
	Inputs   []Param   `json:"inputs,omitempty"`
	Outputs  []Param   `json:"outputs,omitempty"`
	Nodes    []Node    `json:"nodes"`
	Links    []Link    `json:"links"`
	Comments []Comment `json:"comments,omitempty"`
}

// Param is one input or output of a function.
type Param struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Node is one card on the canvas.
type Node struct {
	ID   string `json:"id"`
	Card string `json:"card"`
	// Config is what is fixed when the graph is written: a surface's name, a
	// host… It may change the card's pins.
	Config map[string]json.RawMessage `json:"config,omitempty"`
	// Values are literals for the input pins nothing is linked to.
	Values map[string]json.RawMessage `json:"values,omitempty"`
	// At is the card's place on the canvas, for the editor.
	At      *[2]float64 `json:"at,omitempty"`
	Comment string      `json:"comment,omitempty"`
}

// Link goes from an output pin to an input pin, each written "node.pin". An
// execution link goes from an "exec" output (then, true…) to the "exec" input of
// the next card.
type Link struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Via are the points the wire passes through on the canvas (format 2), for
	// the reader: the engine ignores them.
	Via [][2]float64 `json:"via,omitempty"`
}

// MaxVia is the most points a wire passes through.
const MaxVia = 16

// Comment is a note on the canvas, for the editor.
type Comment struct {
	Text string      `json:"text"`
	At   [2]float64  `json:"at"`
	Size *[2]float64 `json:"size,omitempty"`
}

// Parse reads graph.json strictly: an unknown field, a value after the graph or a
// graph over its size is refused. It does not check what the cards mean: that is
// Check's work.
func Parse(r io.Reader) (*Graph, []byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxGraphBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if len(b) > MaxGraphBytes {
		return nil, nil, &Error{Code: CodeTooLarge, Message: fmt.Sprintf("graph.json over %d bytes", MaxGraphBytes)}
	}
	g, err := ParseBytes(b)
	return g, b, err
}

// ParseBytes is Parse on bytes already read.
func ParseBytes(b []byte) (*Graph, error) {
	if len(b) > MaxGraphBytes {
		return nil, &Error{Code: CodeTooLarge, Message: fmt.Sprintf("graph.json over %d bytes", MaxGraphBytes)}
	}
	// The format first: a graph of a later version may have fields this one
	// refuses, and must be refused for its version.
	var head struct {
		Format *int `json:"format"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return nil, &Error{Code: CodeSyntax, Message: "graph.json is not a JSON object: " + err.Error()}
	}
	if head.Format == nil {
		return nil, &Error{Code: CodeFormat, Message: "graph.json has no format"}
	}
	if *head.Format < MinFormat || *head.Format > Format {
		return nil, &Error{Code: CodeFormat, Message: fmt.Sprintf("graph format %d, this engine reads %d", *head.Format, Format)}
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var g Graph
	if err := dec.Decode(&g); err != nil {
		return nil, &Error{Code: CodeSyntax, Message: "graph.json: " + err.Error()}
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, &Error{Code: CodeSyntax, Message: "graph.json: something follows the graph"}
	}
	return &g, nil
}

// splitPin reads "node.pin".
func splitPin(s string) (node, pin string, ok bool) {
	node, pin, ok = strings.Cut(s, ".")
	return node, pin, ok && node != "" && pin != ""
}

// Error is a refused graph, with a code the editor and the tests can rely on, and
// where: the function ("" for the main graph) and the card.
type Error struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Function string `json:"function,omitempty"`
	Node     string `json:"node,omitempty"`
	// Screen and Widget point into a layout (format 2).
	Screen string `json:"screen,omitempty"`
	Widget string `json:"widget,omitempty"`
}

func (e *Error) Error() string {
	where := ""
	if e.Function != "" {
		where = "function " + e.Function + ": "
	}
	if e.Node != "" {
		where += "card " + e.Node + ": "
	}
	if e.Screen != "" {
		where += "screen " + e.Screen + ": "
	}
	if e.Widget != "" {
		where += "widget " + e.Widget + ": "
	}
	return where + e.Message
}

// Codes of a refused graph.
const (
	CodeSyntax      = "syntax"       // not the shape of graph.json
	CodeFormat      = "format"       // a version this engine does not read
	CodeTooLarge    = "too_large"    // over a static limit
	CodeName        = "name"         // a bad or repeated id or name
	CodeUnknownCard = "unknown_card" // no such card in this version
	CodeConfig      = "config"       // a card's configuration
	CodePin         = "pin"          // a link or value to a pin the card does not have
	CodeType        = "type"         // a link between types that do not fit
	CodeUnlinked    = "unlinked"     // a required input with nothing in it
	CodeCycle       = "cycle"        // a loop of links: only "for each" repeats
	CodeRecursion   = "recursion"    // a function that calls itself, or too deep
	CodeSecret      = "secret_leak"  // a secret going elsewhere than a request
	CodeHost        = "host"         // an address the server could not check
	CodeEvent       = "event"        // an event twice, or of something undeclared
	CodeFlow        = "flow"         // a card out of its place: a page returned by an action…
	CodeSetting     = "setting"      // a setting the manifest does not have
	CodeSurface     = "surface"      // a surface the manifest does not have
	CodeManifest    = "manifest"     // the manifest does not say what the graph does
)
